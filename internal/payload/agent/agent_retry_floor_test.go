//go:build linux || windows || darwin

package main

import (
	"testing"
	"time"
)

func drainBeaconWakeChForTest() {
	for {
		select {
		case <-beaconWakeCh:
		default:
			return
		}
	}
}

// TestSleepInterruptibleReportsCompletion pins the return value the retry floor
// depends on: a wake request must report false, a full sleep true.
func TestSleepInterruptibleReportsCompletion(t *testing.T) {
	drainBeaconWakeChForTest()
	t.Cleanup(drainBeaconWakeChForTest)

	if !sleepInterruptible(1 * time.Millisecond) {
		t.Fatal("a sleep that elapsed must report true")
	}
	if !sleepInterruptible(0) {
		t.Fatal("a zero sleep is complete by definition")
	}

	requestBeaconWake()
	if sleepInterruptible(10 * time.Second) {
		t.Fatal("a wake-interrupted sleep must report false")
	}
}

// TestRetryAfterIsOnlyConsumedWhenHonoured pins the defect: taking the floor up
// front lost it whenever the backoff sleep was interrupted, so the next attempt
// could fire before Retry-After expired.
func TestRetryAfterIsOnlyConsumedWhenHonoured(t *testing.T) {
	prev := lastHTTPRetryDeadline.Load()
	t.Cleanup(func() { lastHTTPRetryDeadline.Store(prev) })
	lastHTTPRetryDeadline.Store(time.Now().Add(30 * time.Second).UnixNano())

	// Peeking must not consume.
	if d := peekHTTPRetryAfter(); d < 20*time.Second {
		t.Fatalf("peek = %v, want ~30s", d)
	}
	if d := peekHTTPRetryAfter(); d < 20*time.Second {
		t.Fatalf("second peek = %v, want the floor still present", d)
	}
	// Only an explicit clear drops it.
	clearHTTPRetryAfter()
	if d := peekHTTPRetryAfter(); d != 0 {
		t.Fatalf("peek after clear = %v, want 0", d)
	}

	// take still consumes, for callers that honoured it.
	lastHTTPRetryDeadline.Store(time.Now().Add(30 * time.Second).UnixNano())
	if d := takeHTTPRetryAfter(); d < 20*time.Second {
		t.Fatalf("take = %v, want ~30s", d)
	}
	if d := takeHTTPRetryAfter(); d != 0 {
		t.Fatalf("second take = %v, want 0", d)
	}
}
