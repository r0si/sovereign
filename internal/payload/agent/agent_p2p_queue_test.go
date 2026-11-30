//go:build linux || windows || darwin

package main

import (
	"bytes"
	"testing"
	"time"

	"github.com/r0si/sovereign/pkg/protocol"
)

func TestP2PRequeueRestoresDrainedChildFrames(t *testing.T) {
	p2pRelayMu.Lock()
	oldFrames := p2pChildFrames
	oldUUIDs := p2pChildUUIDs
	oldSeen := p2pChildLastSeen
	p2pChildFrames = make(map[string][][]byte)
	p2pChildUUIDs = nil
	p2pChildLastSeen = make(map[string]time.Time)
	p2pRelayMu.Unlock()
	t.Cleanup(func() {
		p2pRelayMu.Lock()
		p2pChildFrames = oldFrames
		p2pChildUUIDs = oldUUIDs
		p2pChildLastSeen = oldSeen
		p2pRelayMu.Unlock()
	})

	first := []byte("first-child-frame")
	second := []byte("second-child-frame")
	if !p2pQueueChildFrame("child-a", first) || !p2pQueueChildFrame("child-a", second) {
		t.Fatal("failed to queue child frames")
	}
	drained := p2pDrainChildFrames()
	if len(drained) != 2 {
		t.Fatalf("drained %d frames, want 2", len(drained))
	}
	p2pRequeueChildFrames([]protocol.RelayedFrame{
		{AgentID: "child-a", Envelope: drained[0].Envelope},
		{AgentID: "child-a", Envelope: drained[1].Envelope},
	})

	p2pRelayMu.Lock()
	got := p2pChildFrames["child-a"]
	p2pRelayMu.Unlock()
	if len(got) != 2 || !bytes.Equal(got[0], first) || !bytes.Equal(got[1], second) {
		t.Fatalf("requeued frames changed order or content: %q", got)
	}
}
