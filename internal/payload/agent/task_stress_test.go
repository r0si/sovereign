package main

// Tests for the P5 bounded stress-test parsers and ICMP checksum (pure
// functions; any host). No sockets are opened against a real target here.

import (
	"strings"
	"testing"
	"time"
)

func TestStressParseStartDefaults(t *testing.T) {
	opts, err := parseStressStart("tcp|10.0.0.9|8080", "")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if opts.Mode != "tcp" || opts.Host != "10.0.0.9" || opts.Port != 8080 || opts.Duration != 30*time.Second || opts.Workers != 8 || opts.Rate != 0 {
		t.Fatalf("unexpected defaults: %+v", opts)
	}
}

func TestStressParseStartOptionsAndBounds(t *testing.T) {
	opts, err := parseStressStart("UDP|example.com|53", "duration=300,workers=256,rate=65536")
	if err != nil || opts.Mode != "udp" || opts.Duration != 300*time.Second || opts.Workers != 256 || opts.Rate != 65536 {
		t.Fatalf("max options = %+v, %v", opts, err)
	}
	for _, c := range []struct{ cmd, data string }{
		{"", ""},
		{"tcp|host", ""},
		{"tcp|host|0", ""},
		{"tcp|host|65536", ""},
		{"bogus|host|80", ""},
		{"tcp|http://host|80", ""},
		{"tcp|host/path|80", ""},
		{"tcp|ho st|80", ""},
		{"tcp|host|80", "duration=0"},
		{"tcp|host|80", "duration=301"},
		{"tcp|host|80", "workers=0"},
		{"tcp|host|80", "workers=257"},
		{"tcp|host|80", "rate=65537"},
		{"tcp|host|80", "rate=-1"},
		{"tcp|host|80", "bogus=1"},
		{"tcp|host|80", "duration"},
	} {
		if _, err := parseStressStart(c.cmd, c.data); err == nil {
			t.Errorf("stress start(%q, %q) must be rejected", c.cmd, c.data)
		}
	}
}

func TestStressHostOK(t *testing.T) {
	for _, ok := range []string{"10.0.0.9", "127.0.0.1", "::1", "[::1]", "example.com", "a-b.example.org"} {
		if !stressHostOK(ok) {
			t.Errorf("host %q should be accepted", ok)
		}
	}
	for _, bad := range []string{"", "http://x", "x/y", "a b", "a|b", "a_b", "..", ".x", "x.", "-x", "x-", strings.Repeat("a", 300)} {
		if stressHostOK(bad) {
			t.Errorf("host %q should be rejected", bad)
		}
	}
}

func TestStressICMPChecksum(t *testing.T) {
	frame := buildICMPEchoFrame(3)
	if len(frame) != 24 || frame[0] != 8 {
		t.Fatalf("frame shape = %d %v", len(frame), frame[:8])
	}
	// The checksum field makes the one's-complement sum over the packet zero.
	if got := icmpChecksum(frame); got != 0 {
		t.Fatalf("checksum over a checksummed frame = %#x, want 0", got)
	}
}

func TestStressRunAndStop(t *testing.T) {
	// A short self-contained run: rate-limited to 50 pps for 1 second; it must
	// finish on its own (no external traffic required because tcp connects to
	// a closed loopback port and counts the error).
	opts := stressOptions{Mode: "tcp", Host: "127.0.0.1", Port: 1, Duration: 1 * time.Second, Workers: 1, Rate: 50}
	tst := runStress(opts)
	select {
	case <-tst.done:
	case <-time.After(5 * time.Second):
		t.Fatal("stress test did not finish within its duration")
	}
	if tst.active.Load() {
		t.Fatal("finished stress test must not be active")
	}
	snap := stressSnapshot(tst)
	if snap.State != "stopped" || snap.Mode != "tcp" || snap.Host != "127.0.0.1" {
		t.Fatalf("snapshot = %+v", snap)
	}
	// Error counters may be non-zero (port 1 is closed); counters must be
	// consistent non-negative numbers.
	if snap.Sent < 0 || snap.Bytes < 0 || snap.Errors < 0 {
		t.Fatalf("negative counters: %+v", snap)
	}

	// Start a second, longer test and verify stop cancels it before its deadline.
	opts2 := stressOptions{Mode: "tcp", Host: "127.0.0.1", Port: 1, Duration: 60 * time.Second, Workers: 1, Rate: 20}
	tst2 := runStress(opts2)
	stressMu.Lock()
	stressTests[tst2.ID] = tst2
	stressMu.Unlock()
	stopped := stopStressTest(tst2.ID)
	if len(stopped) != 1 || stopped[0].TestID != tst2.ID {
		t.Fatalf("stop returned %+v", stopped)
	}
	if tst2.active.Load() {
		t.Fatal("stopped test must not be active")
	}
	if got := stopStressTest("st-nonexistent"); len(got) != 0 {
		t.Fatalf("stop of unknown id returned %+v", got)
	}
}
