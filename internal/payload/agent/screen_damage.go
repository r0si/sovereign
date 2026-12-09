//go:build linux || windows || darwin
// +build linux windows darwin

package main

// Damage-driven pacing for the JPEG screen stream.
//
// The stream used to send a full frame on a fixed timer and only skip a frame
// when it was byte-identical to the previous one. That is the worst of both
// worlds: a static desktop still paid a full capture + encode every tick, and a
// single blinking cursor or clock digit made every frame "different", so the
// stream cost a full frame at the full rate.
//
// Open-source remote desktop projects solve this by sending only what changed
// (Guacamole's tile stream, VNC's damage rectangles, voxl's H.264 delta frames)
// and by letting the rate follow the link. The change-detection math already
// exists here for the WebRTC region mode (tileDiffRects / flattenRGBA in
// task_screen_webrtc_region.go); this file reuses it and adds only what the
// stream loop needs: a keyframe cadence, coalescing damage into few encodes, and
// quality that follows the measured link.
//
// Everything here is a pure function of its inputs so it is testable without a
// screen: capture and encode stay in agent_screenshot.go.

import (
	"bytes"
	"image"
	"image/jpeg"
)

const (
	// screenDeltaTile is the damage granularity for the JPEG stream. It reuses
	// the region mode's 64 px cells so both paths agree on what "changed" means.
	screenDeltaTile = regionTileSize
	// screenKeyframeEvery forces a full frame regularly even on a mostly-static
	// desktop: a client that missed one delta must recover on its own instead
	// of showing a corrupted picture forever.
	screenKeyframeEvery = 20
	// screenQualityFloor is the lowest JPEG quality the stream adapts down to,
	// and screenAdaptStep is how far one adjustment moves it.
	screenQualityFloor = 25
	screenAdaptStep    = 8
	// screenMaxPatches bounds how many rectangles one tick may carry. Every
	// patch is its own beacon message, so a full-screen change (a video, a
	// maximised app, a resolution switch) used to become ~480 messages per
	// tick at 1080p -- one per 64 px cell. Past this many patches a single
	// full frame is both cheaper on the wire and faster for the console.
	screenMaxPatches = 24
	// screenMaxDamageFrac is the damaged-area share above which a keyframe is
	// cheaper than the equivalent patches: 24 x 64x64 JPEGs already cost more
	// bytes than one frame, and each one is a separate round trip.
	screenMaxDamageFrac = 0.55
)

// frameSize is the logical size of a capture. A cropped capture is a SubImage
// with a non-zero origin, so every comparison works on sizes and pixel access
// goes through PixOffset.
func frameSize(img *image.RGBA) (int, int) {
	if img == nil {
		return 0, 0
	}
	b := img.Bounds()
	return b.Dx(), b.Dy()
}

// coalesceTileRects merges horizontally adjacent rects of the same row band into
// one rectangle, so a scrolling window becomes a handful of JPEG encodes
// instead of one per 64 px cell.
func coalesceTileRects(rects []tileRect) []tileRect {
	if len(rects) == 0 {
		return nil
	}
	runs := make([]tileRect, 0, len(rects))
	for _, r := range rects {
		if n := len(runs); n > 0 {
			last := &runs[n-1]
			if last.Y == r.Y && last.H == r.H && last.X+last.W == r.X {
				last.W += r.W
				continue
			}
		}
		runs = append(runs, r)
	}
	return runs
}

// encodeTileRect JPEG-encodes one damage rectangle. It is a separate image so
// the client can patch it in place, and a separate encode so a static desktop
// pays for a few hundred bytes instead of a whole frame.
func encodeTileRect(img *image.RGBA, r tileRect, quality int) ([]byte, error) {
	bounds := img.Bounds()
	sub := image.Rect(r.X, r.Y, r.X+r.W, r.Y+r.H).Intersect(bounds)
	if sub.Empty() {
		return nil, nil
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img.SubImage(sub), &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// adaptStreamQuality lowers the JPEG quality when the link is struggling and
// raises it (never above the operator's ceiling) when there is headroom. It
// reuses the link-quality score the sleep cadence already computes instead of
// inventing a second notion of "good link".
func adaptStreamQuality(current, ceiling, score int) int {
	if ceiling <= 0 {
		ceiling = 65
	}
	if ceiling > 100 {
		ceiling = 100
	}
	if current <= 0 || current > ceiling {
		current = ceiling
	}
	switch {
	case score < 40:
		current -= screenAdaptStep
	case score < 70:
		// Degraded but usable: hold.
	case score < 90:
		current += screenAdaptStep / 2
	default:
		current += screenAdaptStep
	}
	if current > ceiling {
		current = ceiling
	}
	if current < screenQualityFloor {
		current = screenQualityFloor
	}
	return current
}

// screenFramePlan is what the stream loop decides to send for one capture.
type screenFramePlan struct {
	// Keyframe means "send the whole image"; otherwise only Rects are sent.
	Keyframe bool
	Rects    []tileRect
	// Changed is false when nothing moved: the capture is skipped entirely.
	Changed bool
}

// damageCoverage is the share of the frame covered by the given rectangles.
// Overlapping rects are counted twice, which suits the caller's purpose: it only
// asks "is this damage so widespread that one frame is cheaper".
func damageCoverage(rects []tileRect, width, height int) float64 {
	if width <= 0 || height <= 0 || len(rects) == 0 {
		return 0
	}
	area := 0
	for _, r := range rects {
		if r.W > 0 && r.H > 0 {
			area += r.W * r.H
		}
	}
	frac := float64(area) / float64(width*height)
	if frac > 1 {
		frac = 1
	}
	return frac
}

// planScreenFrame decides what to send for a capture. Both images must be
// flattened (flattenRGBA) so the pixel buffers are packed and zero-based.
//
// forceKeyframe covers the first frame after a start or a display switch.
// refreshDue is the periodic repair, and the caller decides it: it must be true
// only when something was actually sent since the last keyframe. A keyframe on a
// desktop where nothing was sent repairs nothing (the console's picture already
// equals the baseline) and costs a full frame every screenKeyframeEvery ticks
// forever.
func planScreenFrame(prev, cur *image.RGBA, forceKeyframe, refreshDue bool) screenFramePlan {
	w, h := frameSize(cur)
	if w == 0 || h == 0 {
		return screenFramePlan{}
	}
	pw, ph := frameSize(prev)
	if forceKeyframe || prev == nil || pw != w || ph != h || refreshDue {
		return screenFramePlan{Keyframe: true, Changed: true}
	}
	rects := tileDiffRects(prev.Pix, cur.Pix, w, h, screenDeltaTile, regionTileThreshold)
	if len(rects) == 0 {
		return screenFramePlan{}
	}
	rects = coalesceTileRects(rects)
	// A fragmented or widespread change is one frame, not hundreds of
	// messages: see screenMaxPatches / screenMaxDamageFrac.
	if len(rects) > screenMaxPatches || damageCoverage(rects, w, h) > screenMaxDamageFrac {
		return screenFramePlan{Keyframe: true, Changed: true}
	}
	return screenFramePlan{Rects: rects, Changed: true}
}
