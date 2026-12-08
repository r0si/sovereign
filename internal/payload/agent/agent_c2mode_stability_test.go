//go:build linux || windows || darwin

package main

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// TestParallelModeSettlesEveryAttempt pins the split-brain: parallel mode used
// to return on the first success, leaving the other goroutines to record their
// outcome after the winner's reset. A slow, failing second endpoint then marked
// the working C2 as failed and could trip dead mode.
func TestParallelModeSettlesEveryAttempt(t *testing.T) {
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer good.Close()
	// Answers late with a failure, so it finishes after the winner.
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(120 * time.Millisecond)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer slow.Close()

	prevMode, prevClient := c2Mode, client
	prevStats := c2Stats
	prevDead := atomic.LoadInt32(&deadMode)
	prevRetries := maxRetries
	c2Mode = C2ModeParallel
	client = good.Client()
	c2Stats = make(map[int]*c2FailStats)
	atomic.StoreInt32(&deadMode, 0)
	maxRetries = 1
	withC2URLs(t, good.URL, slow.URL)
	t.Cleanup(func() {
		c2Mode = prevMode
		client = prevClient
		c2Stats = prevStats
		maxRetries = prevRetries
		atomic.StoreInt32(&deadMode, prevDead)
	})

	resp := sendWithMode([]byte(`{}`))
	if resp == nil {
		t.Fatal("parallel mode lost the working endpoint's answer")
	}
	// Give the slower attempt time to land. With the old fire-and-forget
	// return, its recordFailure would arrive here -- after the winner was
	// already marked healthy -- so this wait makes the defect deterministic
	// instead of a race the test might miss.
	time.Sleep(250 * time.Millisecond)
	// Both attempts must already be accounted for when we return.
	c2StatsMu.Lock()
	goodStats, slowStats := c2Stats[0], c2Stats[1]
	c2StatsMu.Unlock()
	if goodStats == nil || goodStats.consecutive != 0 {
		t.Fatalf("working C2 left with a failure streak: %+v", goodStats)
	}
	if slowStats == nil || slowStats.consecutive != 1 {
		t.Fatalf("failing C2 not recorded: %+v", slowStats)
	}
}

// TestTransportRotationClearsStreakWhenNoCandidate pins that a requested
// rotation with nowhere to go resets the streak instead of re-running the
// sweep on every subsequent beacon.
func TestTransportRotationClearsStreakWhenNoCandidate(t *testing.T) {
	prevCands := transportCandidates
	prevStreak := atomic.LoadInt32(&transportFailStreak)
	prevP, prevB, prevD, prevS := Protocol, BeaconTransport, DNSDomain, DNSServer
	Protocol, BeaconTransport = "http", "http"
	DNSDomain, DNSServer = "", ""
	transportCandidates = []string{"http"}
	atomic.StoreInt32(&transportFailStreak, 0)
	t.Cleanup(func() {
		transportCandidates = prevCands
		atomic.StoreInt32(&transportFailStreak, prevStreak)
		Protocol, BeaconTransport, DNSDomain, DNSServer = prevP, prevB, prevD, prevS
	})

	for i := 0; i < dnsFallbackThreshold; i++ {
		maybeRotateTransport()
	}
	if got := atomic.LoadInt32(&transportFailStreak); got != 0 {
		t.Fatalf("streak = %d after a no-op rotation, want 0", got)
	}
}

// TestApplyTransportMovesEndpointCursor: rotating transports must also move the
// endpoint index, otherwise the next beacon starts at the dead primary again.
func TestApplyTransportMovesEndpointCursor(t *testing.T) {
	prevIdx := currentC2Idx.Load()
	prevP, prevB := Protocol, BeaconTransport
	t.Cleanup(func() {
		currentC2Idx.Store(prevIdx)
		Protocol, BeaconTransport = prevP, prevB
	})
	withC2URLs(t, "http://10.0.0.1:8443", "tcp://10.0.0.2:4444")
	currentC2Idx.Store(0)

	applyTransport("tcp")

	if got := currentC2Idx.Load(); got != 1 {
		t.Fatalf("endpoint cursor = %d, want 1 (the tcp entry)", got)
	}
}
