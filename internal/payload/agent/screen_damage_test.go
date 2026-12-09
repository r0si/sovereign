//go:build linux || windows || darwin
// +build linux windows darwin

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

// paintFrame builds a w x h RGBA image with one rectangle painted a different
// colour, so the damage math has something deterministic to compare.
func paintFrame(w, h int, box image.Rectangle) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{16, 24, 32, 255})
		}
	}
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			img.SetRGBA(x, y, color.RGBA{200, 60, 40, 255})
		}
	}
	return img
}

func TestFrameSizeHandlesSubImage(t *testing.T) {
	full := paintFrame(128, 128, image.Rect(0, 0, 0, 0))
	crop := full.SubImage(image.Rect(32, 32, 96, 96)).(*image.RGBA)
	if w, h := frameSize(crop); w != 64 || h != 64 {
		t.Fatalf("frameSize(crop) = %dx%d, want 64x64", w, h)
	}
	if w, h := frameSize(nil); w != 0 || h != 0 {
		t.Fatalf("frameSize(nil) = %dx%d, want 0x0", w, h)
	}
}

func TestCoalesceTileRectsMergesHorizontally(t *testing.T) {
	rects := []tileRect{
		{X: 0, Y: 0, W: 64, H: 64},
		{X: 64, Y: 0, W: 64, H: 64},
		{X: 128, Y: 0, W: 64, H: 64},
		{X: 0, Y: 64, W: 64, H: 64},
	}
	runs := coalesceTileRects(rects)
	if len(runs) != 2 {
		t.Fatalf("runs = %+v, want 2", runs)
	}
	if runs[0].W != 192 || runs[0].X != 0 || runs[0].Y != 0 {
		t.Fatalf("first run = %+v, want one 192px row at (0,0)", runs[0])
	}
	if runs[1].Y != 64 {
		t.Fatalf("second run = %+v, want the next row", runs[1])
	}
	if coalesceTileRects(nil) != nil {
		t.Fatal("no rects must produce no runs")
	}
	// A vertical gap must not merge.
	gapped := coalesceTileRects([]tileRect{
		{X: 0, Y: 0, W: 64, H: 64},
		{X: 64, Y: 64, W: 64, H: 64},
	})
	if len(gapped) != 2 {
		t.Fatalf("diagonal rects merged: %+v", gapped)
	}
}

func TestAdaptStreamQuality(t *testing.T) {
	// The operator's setting is a ceiling that is never exceeded.
	for score := 0; score <= 100; score++ {
		if got := adaptStreamQuality(65, 65, score); got > 65 {
			t.Fatalf("score %d raised quality above the ceiling: %d", score, got)
		}
	}
	low := adaptStreamQuality(65, 65, 20)
	if low >= 65 {
		t.Fatalf("bad link did not lower quality: %d", low)
	}
	if up := adaptStreamQuality(low, 65, 95); up <= low {
		t.Fatalf("good link did not raise quality: %d -> %d", low, up)
	}
	// It never drops below the floor, however long the link stays bad.
	q := 65
	for i := 0; i < 50; i++ {
		q = adaptStreamQuality(q, 65, 0)
	}
	if q < screenQualityFloor {
		t.Fatalf("quality fell to %d, below the %d floor", q, screenQualityFloor)
	}
	// A zero/invalid ceiling still yields something usable.
	if got := adaptStreamQuality(0, 0, 95); got <= 0 {
		t.Fatalf("invalid ceiling produced %d", got)
	}
	// A quality above the ceiling is pulled back to it.
	if got := adaptStreamQuality(90, 60, 50); got != 60 {
		t.Fatalf("quality above ceiling = %d, want 60", got)
	}
}

// TestPlanScreenFrame: an unchanged desktop sends nothing, a change sends only
// the damaged run, and the periodic refresh restores a keyframe.
func TestPlanScreenFrame(t *testing.T) {
	base := paintFrame(256, 128, image.Rect(0, 0, 0, 0))

	if plan := planScreenFrame(base, base, false, false); plan.Changed {
		t.Fatalf("identical frames planned a send: %+v", plan)
	}

	changed := paintFrame(256, 128, image.Rect(0, 0, 64, 64))
	plan := planScreenFrame(base, changed, false, false)
	if !plan.Changed || plan.Keyframe || len(plan.Rects) != 1 {
		t.Fatalf("delta plan = %+v, want one rect", plan)
	}
	if r := plan.Rects[0]; r.X != 0 || r.Y != 0 || r.W != 64 {
		t.Fatalf("rect = %+v, want the top-left tile", r)
	}

	// The periodic repair is a keyframe even when nothing changed, because the
	// caller only asks for it after a send that the console may have missed.
	if plan := planScreenFrame(base, base, false, true); !plan.Keyframe {
		t.Fatalf("a due refresh must be a keyframe: %+v", plan)
	}
	if plan := planScreenFrame(nil, changed, false, false); !plan.Keyframe {
		t.Fatal("the first frame must be a keyframe")
	}
	if plan := planScreenFrame(base, changed, true, false); !plan.Keyframe {
		t.Fatal("forceKeyframe must produce a keyframe")
	}
	if plan := planScreenFrame(base, nil, false, false); plan.Changed {
		t.Fatal("a failed capture must not be sent")
	}
	// A size change invalidates the comparison and must resend everything.
	other := paintFrame(128, 128, image.Rect(0, 0, 0, 0))
	if plan := planScreenFrame(base, other, false, false); !plan.Keyframe {
		t.Fatalf("resized frame must be a keyframe: %+v", plan)
	}
}

// TestPlanScreenFrameCollapsesFragmentedDamage: every patch is its own message,
// so a full-screen change must collapse into one keyframe instead of hundreds of
// patch messages. The previous version sent one message per 64 px cell.
func TestPlanScreenFrameCollapsesFragmentedDamage(t *testing.T) {
	base := paintFrame(640, 384, image.Rect(0, 0, 0, 0))
	// 10x6 tiles at 64 px: 60 cells, above screenMaxPatches.
	full := paintFrame(640, 384, image.Rect(0, 0, 640, 384))
	if plan := planScreenFrame(base, full, false, false); !plan.Keyframe {
		t.Fatalf("full-screen damage must be a keyframe, got %d rects", len(plan.Rects))
	}

	// Damaged area alone (few large rects) is enough to prefer one frame: five
	// coalesced 640x64 bands are 83% of the frame.
	wide := paintFrame(640, 384, image.Rect(0, 0, 640, 320))
	if plan := planScreenFrame(base, wide, false, false); !plan.Keyframe {
		t.Fatalf("83%% damaged area must be a keyframe, got %d rects", len(plan.Rects))
	}

	// A small change stays a patch: the cap must not disable delta streaming.
	small := paintFrame(640, 384, image.Rect(0, 0, 64, 64))
	if plan := planScreenFrame(base, small, false, false); plan.Keyframe || len(plan.Rects) != 1 {
		t.Fatalf("a small change must stay a patch: %+v", plan)
	}
}

// TestScreenFrameDedupeResets pins the restart behaviour: a new stream must not
// be deduped against the previous stream's last frame, or the console stays
// blank until the screen changes.
func TestScreenFrameDedupeResets(t *testing.T) {
	resetScreenFrameDedupe()
	t.Cleanup(resetScreenFrameDedupe)

	if !shouldSendScreenFrame("frame-a") {
		t.Fatal("the first frame of a stream must be sent")
	}
	if shouldSendScreenFrame("frame-a") {
		t.Fatal("an identical frame must be deduped")
	}
	if !shouldSendScreenFrame("frame-b") {
		t.Fatal("a different frame must be sent")
	}
	resetScreenFrameDedupe()
	if !shouldSendScreenFrame("frame-b") {
		t.Fatal("after a reset the same frame must be sent again")
	}
}

// TestSendScreenPatchesEmptyIsNotDelivered: with no rects there is nothing to
// patch, so the caller must not advance its baseline.
func TestSendScreenPatchesEmptyIsNotDelivered(t *testing.T) {
	if sendScreenPatches(paintFrame(64, 64, image.Rect(0, 0, 0, 0)), nil, 70) {
		t.Fatal("an empty patch set reported delivery")
	}
}

func TestEncodeTileRectIsAValidJPEGOfTheRect(t *testing.T) {
	img := paintFrame(128, 128, image.Rect(64, 64, 128, 128))
	data, err := encodeTileRect(img, tileRect{X: 64, Y: 64, W: 64, H: 64}, 80)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if b := decoded.Bounds(); b.Dx() != 64 || b.Dy() != 64 {
		t.Fatalf("decoded patch = %v, want 64x64", b)
	}
	r, _, _, _ := decoded.At(32, 32).RGBA()
	if r < 0x8000 {
		t.Fatalf("patch lost the painted region: r=%#x", r)
	}
	// A rect outside the image encodes nothing instead of panicking.
	if data, err := encodeTileRect(img, tileRect{X: 500, Y: 500, W: 64, H: 64}, 80); err != nil || data != nil {
		t.Fatalf("out-of-bounds rect = %q, %v; want nil, nil", data, err)
	}
}
