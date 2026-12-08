//go:build linux || windows || darwin

package main

import (
	"bytes"
	"testing"
)

// TestXorKeystreamRoundTripsOddLength pins the defect a shared keystream cursor
// had: 100 bytes is not a multiple of the 32-byte key, so a cursor carried over
// from the encrypt pass would leave the decrypt pass starting mid-keystream and
// corrupt the buffer. Every length in the table must round-trip exactly.
func TestXorKeystreamRoundTripsOddLength(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i*7 + 3)
	}
	for _, n := range []int{0, 1, 31, 32, 33, 100, 4095, 4096, 4097} {
		plain := make([]byte, n)
		for i := range plain {
			plain[i] = byte(i * 11)
		}
		buf := append([]byte(nil), plain...)
		xorKeystream(buf, key)
		if n > 0 && bytes.Equal(buf, plain) {
			t.Fatalf("len %d: the pass must actually scramble the buffer", n)
		}
		xorKeystream(buf, key)
		if !bytes.Equal(buf, plain) {
			t.Fatalf("len %d: round trip mismatch, got %x want %x", n, buf, plain)
		}
	}
}

// TestXorKeystreamRestartsPerCall is the direct statement of the property: two
// calls over the same input produce the same output, regardless of what ran
// between them.
func TestXorKeystreamRestartsPerCall(t *testing.T) {
	key := []byte{0x01, 0x02, 0x03}
	first := []byte("hello world")
	xorKeystream(first, key)
	second := []byte("hello world")
	xorKeystream(second, key)
	if !bytes.Equal(first, second) {
		t.Fatalf("keystream did not restart: %x vs %x", first, second)
	}
}

func TestXorKeystreamEmptyKeyLeavesBuffer(t *testing.T) {
	buf := []byte("unchanged")
	xorKeystream(buf, nil)
	if string(buf) != "unchanged" {
		t.Fatalf("an empty key must not modify the buffer, got %q", buf)
	}
}
