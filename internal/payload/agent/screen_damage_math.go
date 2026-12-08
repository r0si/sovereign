//go:build linux || windows || darwin
// +build linux windows darwin

package main

// Shared screen-damage math.
//
// This lived in task_screen_webrtc_region.go, which belongs to the optional
// "webrtc" module: a build that excludes it (the Win7 shim, a slim agent) had
// no tileRect/tileDiffRects/flattenRGBA at all, and the JPEG screen stream --
// which is core -- failed to compile with "undefined: tileDiffRects". The math
// is transport-agnostic, so it belongs here, where every build has it; the
// WebRTC region pipeline keeps only its signaling and encoding.

import "image"

// regionTileSize is the refresh granularity. 64 px keeps a single tile's JPEG
// small (~1-2 KiB) while still covering typical UI deltas (a caret, a text
// field, a button hover) with one or two tiles.
const regionTileSize = 64

// regionTileThreshold is the per-pixel difference (sum of |ΔR|+|ΔG|+|ΔB|,
// 0-765) at which a pixel counts as changed. It sits above capture noise.
const regionTileThreshold = 24

// regionMinChangedFrac is the fraction of a tile that must change before the
// tile is re-sent. A caret or a one-pixel border is ~0.5% of a 64x64 tile, so
// 0.2% keeps small UI edits visible; noise never reaches the per-pixel
// threshold at all.
const regionMinChangedFrac = 0.002

// flattenRGBA returns a packed, zero-based copy of img's pixels.
//
// A cropped capture is a SubImage: it keeps the PARENT stride and a non-zero
// Rect origin. Diffing and encoding such an image with width-based indexing
// reads the wrong rows, and tile rectangles in 0..width do not intersect its
// bounds at all. Normalising once per frame keeps both operations honest.
func flattenRGBA(img *image.RGBA) *image.RGBA {
	if img == nil {
		return nil
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	if bounds.Min == (image.Point{}) && img.Stride == w*4 {
		return img
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		src := img.PixOffset(bounds.Min.X, bounds.Min.Y+y)
		copy(dst.Pix[y*dst.Stride:y*dst.Stride+w*4], img.Pix[src:src+w*4])
	}
	return dst
}

// tileRect is one changed tile, clipped to the image.
type tileRect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// tileDiffRects compares two RGBA buffers of the same size and returns the
// tiles whose changed-pixel fraction reaches regionMinChangedFrac.
//
// This is the change-detection math both screen paths rest on: unchanged tiles
// are not encoded at all, so bandwidth tracks the changed AREA instead of the
// frame size.
func tileDiffRects(prev, cur []byte, width, height, tile, threshold int) []tileRect {
	if tile <= 0 || width <= 0 || height <= 0 || threshold < 0 {
		return nil
	}
	if len(prev) < width*height*4 || len(cur) < width*height*4 {
		return nil
	}
	var rects []tileRect
	for ty := 0; ty < height; ty += tile {
		th := tile
		if ty+th > height {
			th = height - ty
		}
		for tx := 0; tx < width; tx += tile {
			tw := tile
			if tx+tw > width {
				tw = width - tx
			}
			if tileChanged(prev, cur, width, tx, ty, tw, th, threshold) {
				rects = append(rects, tileRect{X: tx, Y: ty, W: tw, H: th})
			}
		}
	}
	return rects
}

// tileChanged reports whether the fraction of changed pixels inside one tile
// reaches regionMinChangedFrac. Counting CHANGED PIXELS (not a tile-wide mean)
// is what keeps a caret, a one-pixel border or a small icon visible: a mean
// over 4096 pixels would drown a 20-pixel edit.
func tileChanged(prev, cur []byte, stride, x0, y0, w, h, threshold int) bool {
	if threshold <= 0 {
		return !bytesEqualRange(prev, cur, tileIndex(stride, x0, y0), tileIndex(stride, x0+w-1, y0+h-1)+4)
	}
	changed := 0
	samples := 0
	for y := y0; y < y0+h; y++ {
		row := tileIndex(stride, x0, y)
		for x := x0; x < x0+w; x++ {
			i := row + (x-x0)*4
			if absInt(int(prev[i])-int(cur[i]))+
				absInt(int(prev[i+1])-int(cur[i+1]))+
				absInt(int(prev[i+2])-int(cur[i+2])) >= threshold {
				changed++
			}
			samples++
		}
	}
	if samples == 0 {
		return false
	}
	return float64(changed)/float64(samples) >= regionMinChangedFrac
}

// bytesEqualRange compares two slices of a packed buffer over [from,to).
func bytesEqualRange(a, b []byte, from, to int) bool {
	if from < 0 || to > len(a) || to > len(b) || from >= to {
		return false
	}
	for i := from; i < to; i++ {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func tileIndex(stride, x, y int) int { return (y*stride + x) * 4 }

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
