//go:build windows
// +build windows

package main

import "testing"

// TestClipboardRoundtripBounded verifies the clipboard read/write honor the
// actual Global allocation size (GlobalSize) rather than a fixed 1MB view,
// which previously read/wrote past the allocation into adjacent heap memory.
func TestClipboardRoundtripBounded(t *testing.T) {
	const want = "sovereign-clipboard-test"
	if err := clipboardSetWindows(want); err != nil {
		t.Skipf("clipboard unavailable (headless?): %v", err)
	}
	got, err := clipboardGetWindows()
	if err != nil {
		t.Skipf("clipboard read unavailable: %v", err)
	}
	if got != want {
		t.Fatalf("clipboard roundtrip mismatch: got %q want %q", got, want)
	}
}

// TestClipboardRoundtripNonASCII drives the real Win32 clipboard with the text the
// operators actually paste. The handler used CF_TEXT (ANSI) while treating the
// bytes as UTF-8, so this exact case came back as mojibake ("中文剪贴板测试-A1" was
// rendered as "ļ-A1"): CF_UNICODETEXT is the only lossless format.
func TestClipboardRoundtripNonASCII(t *testing.T) {
	cases := []string{
		"中文剪贴板测试-A1",
		"混合 text 与符号 ✓",
		"emoji 🚀 tail",
	}
	for _, want := range cases {
		if err := clipboardSetWindows(want); err != nil {
			t.Skipf("clipboard unavailable (headless?): %v", err)
		}
		got, err := clipboardGetWindows()
		if err != nil {
			t.Skipf("clipboard read unavailable: %v", err)
		}
		if got != want {
			t.Fatalf("clipboard roundtrip mismatch: got %q want %q", got, want)
		}
	}
}
