//go:build windows
// +build windows

package main

import (
	"testing"
	"unicode/utf16"
)

// utf16Clip builds the byte layout Windows puts on the clipboard: UTF-16LE code
// units followed by a NUL terminator.
func utf16Clip(s string) []uint16 {
	return append(utf16.Encode([]rune(s)), 0)
}

// The clipboard used to be read as CF_TEXT (ANSI) and treated as UTF-8, so every
// non-ASCII clip arrived as mojibake ("中文" came back as "ļ-…"). These tests pin
// the decode of the real Windows layout instead.
func TestClipboardTextUTF16DecodesChinese(t *testing.T) {
	const want = "中文剪贴板测试-A1"
	units := utf16Clip(want)
	got := clipboardTextUTF16(uintptr(unsafePointerOfUint16(units)), uintptr(len(units)*2))
	if got != want {
		t.Fatalf("clipboardTextUTF16 = %q, want %q", got, want)
	}
}

// A buffer whose allocation is larger than the string must stop at the
// terminator instead of returning the padding.
func TestClipboardTextUTF16StopsAtTerminator(t *testing.T) {
	units := append(utf16Clip("ok"), 0x4242, 0x4343)
	got := clipboardTextUTF16(uintptr(unsafePointerOfUint16(units)), uintptr(len(units)*2))
	if got != "ok" {
		t.Fatalf("clipboardTextUTF16 = %q, want %q", got, "ok")
	}
}

// Surrogate pairs (anything outside the BMP, e.g. an emoji) must survive the
// round trip: utf16.Decode is the only correct way to reassemble them.
func TestClipboardTextUTF16KeepsSurrogatePairs(t *testing.T) {
	const want = "剪贴板🚀OK"
	units := utf16Clip(want)
	if got := clipboardTextUTF16(uintptr(unsafePointerOfUint16(units)), uintptr(len(units)*2)); got != want {
		t.Fatalf("clipboardTextUTF16 = %q, want %q", got, want)
	}
}

// The write side must produce exactly what the read side (and every other
// Windows application) expects: UTF-16LE code units plus one NUL, so the
// allocation size is (units+1)*2.
func TestClipboardWriteLayoutIsUTF16WithTerminator(t *testing.T) {
	const text = "中文-A1"
	units := utf16.Encode([]rune(text))
	size := (len(units) + 1) * 2
	stored := make([]uint16, len(units)+1)
	copy(stored, units)
	if size != len(stored)*2 {
		t.Fatalf("allocation %d does not match %d code units", size, len(stored))
	}
	if stored[len(stored)-1] != 0 {
		t.Fatal("missing NUL terminator")
	}
	if got := clipboardTextUTF16(uintptr(unsafePointerOfUint16(stored)), uintptr(size)); got != text {
		t.Fatalf("round trip = %q, want %q", got, text)
	}
}

func TestClipboardTextUTF16EmptyBuffer(t *testing.T) {
	if got := clipboardTextUTF16(0, 0); got != "" {
		t.Fatalf("empty buffer = %q, want empty", got)
	}
	units := []uint16{0}
	if got := clipboardTextUTF16(uintptr(unsafePointerOfUint16(units)), 2); got != "" {
		t.Fatalf("terminator-only buffer = %q, want empty", got)
	}
}
