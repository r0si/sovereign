package server

import (
	"bytes"
	"container/heap"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/r0si/sovereign/pkg/protocol"
)

func assertTunnelFramesEqual(t *testing.T, got, want []socksFrame) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d frames, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].ConnID != want[i].ConnID || got[i].ID != want[i].ID || got[i].Action != want[i].Action || !bytes.Equal(got[i].Data, want[i].Data) {
			t.Fatalf("frame %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func tunnelFrameIDs(frames []socksFrame) []string {
	ids := make([]string, len(frames))
	for i := range frames {
		ids[i] = frames[i].ID
	}
	return ids
}

func requireUniqueTunnelFrameIDs(t *testing.T, frames ...[]socksFrame) {
	t.Helper()
	seen := make(map[string]struct{})
	for _, batch := range frames {
		for _, f := range batch {
			if f.ID == "" {
				t.Fatal("reliable frame has no ID")
			}
			if _, ok := seen[f.ID]; ok {
				t.Fatalf("frame ID %q was assigned more than once", f.ID)
			}
			seen[f.ID] = struct{}{}
		}
	}
}

// TestTunnelReliableCollectionRetryAckAndLegacyDrain pins the lost-response
// contract: reliable frames keep their identity and payload until acknowledged,
// while a legacy peer still drains its queues without creating retained state.
func TestTunnelReliableCollectionRetryAckAndLegacyDrain(t *testing.T) {
	s := &Server{socksEngine: newSocksRelayEngine()}
	const agentID = "reliable-agent"
	payloads := [][]byte{[]byte("aa"), []byte("bbb"), []byte("cccc")}
	for i, payload := range payloads {
		if !s.socksEngine.enqueueRPortFwdFrame(agentID, socksFrame{ConnID: uint64(i + 1), Action: "rportfwd_data", Data: payload}) {
			t.Fatalf("enqueue frame %d", i)
		}
	}

	var firstResp beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, true, &firstResp, 16, 5)
	first := firstResp.SocksFrames
	if len(first) != 2 {
		t.Fatalf("first budgeted collection returned %d frames, want 2", len(first))
	}
	requireUniqueTunnelFrameIDs(t, first)

	// Discard firstResp to simulate a lost response. No ack reaches the server.
	var retryResp beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, true, &retryResp, 16, 5)
	assertTunnelFramesEqual(t, retryResp.SocksFrames, first)

	var partialAck beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, []string{first[0].ID}, true, &partialAck, 16, 5)
	assertTunnelFramesEqual(t, partialAck.SocksFrames, first[1:])

	var next beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, []string{first[1].ID}, true, &next, 16, 5)
	if len(next.SocksFrames) != 1 || !bytes.Equal(next.SocksFrames[0].Data, payloads[2]) {
		t.Fatalf("frame after partial acks = %+v, want final payload", next.SocksFrames)
	}
	requireUniqueTunnelFrameIDs(t, first, next.SocksFrames)

	var empty beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, tunnelFrameIDs(next.SocksFrames), true, &empty, 16, 5)
	if len(empty.SocksFrames) != 0 || len(s.socksEngine.tunnelOutboundSnapshot(agentID)) != 0 {
		t.Fatal("acknowledged reliable frames were retained")
	}

	const legacyAgent = "legacy-agent"
	if !s.socksEngine.enqueueRPortFwdFrame(legacyAgent, socksFrame{ConnID: 9, Action: "rportfwd_data", Data: []byte("legacy")}) {
		t.Fatal("enqueue legacy frame")
	}
	var legacy beaconResponse
	s.processSOCKSRelayWithBudget(legacyAgent, nil, nil, false, &legacy, 16, 16)
	if len(legacy.SocksFrames) != 1 || legacy.SocksFrames[0].ID != "" || !bytes.Equal(legacy.SocksFrames[0].Data, []byte("legacy")) {
		t.Fatalf("legacy collection = %+v", legacy.SocksFrames)
	}
	if retained := s.socksEngine.tunnelOutboundSnapshot(legacyAgent); len(retained) != 0 {
		t.Fatalf("legacy collection retained %d frames", len(retained))
	}
	var legacyAgain beaconResponse
	s.processSOCKSRelayWithBudget(legacyAgent, nil, nil, false, &legacyAgain, 16, 5)
	if len(legacyAgain.SocksFrames) != 0 {
		t.Fatal("legacy frame was drained more than once")
	}
}

type tunnelCountingConn struct {
	net.Conn
	writes int
	closes int
}

func (c *tunnelCountingConn) Write(p []byte) (int, error) {
	c.writes++
	return c.Conn.Write(p)
}

func (c *tunnelCountingConn) Close() error {
	c.closes++
	return c.Conn.Close()
}

// TestTunnelInboundDuplicateDataAndCloseExecuteOnce uses a real net.Pipe and a
// counting wrapper: duplicate data must reach the operator once, and duplicate
// close must close the socket once. Empty IDs preserve legacy no-dedupe behavior.
func TestTunnelInboundDuplicateDataAndCloseExecuteOnce(t *testing.T) {
	s := &Server{socksEngine: newSocksRelayEngine()}
	client, server := net.Pipe()
	defer client.Close()
	conn := &tunnelCountingConn{Conn: server}
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		_, _ = io.Copy(io.Discard, client)
	}()
	defer func() {
		conn.Conn.Close()
		client.Close()
		select {
		case <-readerDone:
		case <-time.After(socksTestIOTimeout):
			t.Error("net.Pipe reader did not stop")
		}
	}()

	s.socksEngine.connections[1] = &socksRelayConn{connID: 1, tcpConn: conn, agentID: "agent", lastActive: time.Now()}
	data := socksFrame{ConnID: 1, ID: "data-1", Action: "data", Data: []byte("once")}
	s.processTunnelFrame("agent", data)
	s.processTunnelFrame("agent", data)
	if conn.writes != 1 {
		t.Fatalf("duplicate reliable data caused %d writes, want 1", conn.writes)
	}

	// A second live connection proves an empty ID is deliberately not deduped.
	s.socksEngine.connections[2] = &socksRelayConn{connID: 2, tcpConn: conn, agentID: "agent", lastActive: time.Now()}
	legacy := socksFrame{ConnID: 2, Action: "data", Data: []byte("legacy")}
	s.processTunnelFrame("agent", legacy)
	s.processTunnelFrame("agent", legacy)
	if conn.writes != 3 {
		t.Fatalf("empty-ID data writes = %d, want 3 (one reliable plus two legacy)", conn.writes)
	}

	closeFrame := socksFrame{ConnID: 1, ID: "close-1", Action: "close"}
	s.processTunnelFrame("agent", closeFrame)
	s.processTunnelFrame("agent", closeFrame)
	if conn.closes != 1 {
		t.Fatalf("duplicate reliable close caused %d closes, want 1", conn.closes)
	}
}

// TestTunnelFrameClaimLifecycle covers processing/done suppression, failed
// processing rollback, agent scoping, empty legacy IDs, and the ID length cap.
func TestTunnelFrameClaimLifecycle(t *testing.T) {
	e := newSocksRelayEngine()
	now := time.Unix(1000, 0)

	for range 2 {
		if claim, ok := e.claimTunnelFrame("agent", "", now); claim != "" || !ok {
			t.Fatalf("empty ID claim = %q, %v; want legacy pass-through", claim, ok)
		}
	}
	if len(e.tunnelFrames) != 0 {
		t.Fatal("empty IDs were retained in the claim map")
	}

	maxID := string(bytes.Repeat([]byte{'x'}, tunnelFrameIDMaxLen))
	claim, ok := e.claimTunnelFrame("agent", maxID, now)
	if !ok || claim == "" {
		t.Fatal("maximum-length ID was rejected")
	}
	if _, ok := e.claimTunnelFrame("agent", maxID, now.Add(time.Second)); ok {
		t.Fatal("ID still processing was accepted twice")
	}
	e.finishTunnelFrame(claim, true)
	if _, ok := e.claimTunnelFrame("agent", maxID, now.Add(2*time.Second)); ok {
		t.Fatal("successfully completed ID was accepted twice")
	}
	if _, ok := e.claimTunnelFrame("other-agent", maxID, now); !ok {
		t.Fatal("an ID for one agent suppressed the same ID for another agent")
	}

	retryID := "retry-me"
	retryClaim, ok := e.claimTunnelFrame("agent", retryID, now)
	if !ok {
		t.Fatal("first retry-me claim failed")
	}
	e.finishTunnelFrame(retryClaim, false)
	retryClaim, ok = e.claimTunnelFrame("agent", retryID, now)
	if !ok {
		t.Fatal("failed processing did not roll back its claim")
	}
	e.finishTunnelFrame(retryClaim, false)

	before := len(e.tunnelFrames)
	if claim, ok := e.claimTunnelFrame("agent", maxID+"x", now); ok || claim != "" {
		t.Fatal("overlong ID was accepted")
	}
	if len(e.tunnelFrames) != before {
		t.Fatal("rejected overlong ID changed the claim map")
	}
}

// TestTunnelFrameClaimTTLCleanup proves cleanup forgets expired completed IDs,
// retains fresh and still-processing claims, and permits an expired ID to retry.
func TestTunnelFrameClaimTTLCleanup(t *testing.T) {
	e := newSocksRelayEngine()
	now := time.Now()
	oldKey := "agent\x00expired-done"
	freshKey := "agent\x00fresh-done"
	processingKey := "agent\x00still-processing"
	seedTunnelFrameDone(e, oldKey, now.Add(-tunnelFrameIDTTL-time.Second))
	seedTunnelFrameDone(e, freshKey, now)
	e.tunnelFrameMu.Lock()
	e.tunnelFrames[processingKey] = tunnelFrameClaim{processing: true, seenAt: now.Add(-2 * tunnelFrameIDTTL), version: 1}
	e.tunnelFrameMu.Unlock()

	e.cleanup()
	if _, ok := e.tunnelFrames[oldKey]; ok {
		t.Fatal("expired completed ID survived cleanup")
	}
	if _, ok := e.tunnelFrames[freshKey]; !ok {
		t.Fatal("cleanup removed a fresh completed ID")
	}
	if _, ok := e.tunnelFrames[processingKey]; !ok {
		t.Fatal("cleanup removed a still-processing ID")
	}
	claim, ok := e.claimTunnelFrame("agent", "expired-done", now)
	if !ok {
		t.Fatal("expired completed ID could not be reclaimed")
	}
	e.finishTunnelFrame(claim, false)
}

func seedTunnelFrameDone(e *socksRelayEngine, key string, seenAt time.Time) {
	e.tunnelFrameMu.Lock()
	e.tunnelFrames[key] = tunnelFrameClaim{seenAt: seenAt, version: 1}
	heap.Push(&e.tunnelFrameDone, tunnelFrameDoneEntry{key: key, seenAt: seenAt, version: 1})
	e.tunnelFrameMu.Unlock()
}

// TestTunnelFrameClaimCapEvictionAndProcessingFull pins deterministic oldest-done
// eviction, stale heap validation, and fail-closed behavior when every slot is
// still processing.
func TestTunnelFrameClaimCapEvictionAndProcessingFull(t *testing.T) {
	e := newSocksRelayEngine()
	base := time.Unix(2000, 0)
	oldestKey := "agent\x000"
	e.tunnelFrames = make(map[string]tunnelFrameClaim, tunnelFrameIDCap)
	e.tunnelFrameDone = make(tunnelFrameDoneHeap, 0, tunnelFrameIDCap+2)
	for i := range tunnelFrameIDCap {
		key := "agent\x00" + strconv.Itoa(i)
		seenAt := base.Add(time.Duration(i))
		e.tunnelFrames[key] = tunnelFrameClaim{seenAt: seenAt, version: 1}
		e.tunnelFrameDone = append(e.tunnelFrameDone, tunnelFrameDoneEntry{key: key, seenAt: seenAt, version: 1})
	}
	// Stale entries must be discarded without evicting the live claims they
	// reference. One references a deleted key; one has an outdated version.
	e.tunnelFrameDone = append(e.tunnelFrameDone,
		tunnelFrameDoneEntry{key: "agent\x00missing", seenAt: base.Add(-time.Hour), version: 1},
		tunnelFrameDoneEntry{key: "agent\x001", seenAt: base.Add(-time.Hour), version: 99},
	)
	heap.Init(&e.tunnelFrameDone)

	claim, ok := e.claimTunnelFrame("agent", "new", base.Add(tunnelFrameIDTTL/2))
	if !ok || claim == "" {
		t.Fatal("full done cache rejected a new ID instead of evicting the oldest")
	}
	if len(e.tunnelFrames) != tunnelFrameIDCap {
		t.Fatalf("claim map size = %d, want cap %d", len(e.tunnelFrames), tunnelFrameIDCap)
	}
	if _, ok := e.tunnelFrames[oldestKey]; ok {
		t.Fatal("oldest done claim was not evicted")
	}
	if _, ok := e.tunnelFrames["agent\x001"]; !ok {
		t.Fatal("stale heap entry evicted a live claim")
	}
	if _, ok := e.tunnelFrames[claim]; !ok {
		t.Fatal("new claim was not retained")
	}

	e.tunnelFrameMu.Lock()
	for key, current := range e.tunnelFrames {
		current.processing = true
		e.tunnelFrames[key] = current
	}
	e.tunnelFrameDone = nil
	e.tunnelFrameMu.Unlock()
	if got, ok := e.claimTunnelFrame("agent", "blocked", base.Add(2*time.Hour)); ok || got != "" {
		t.Fatal("all-processing full cache accepted a new ID")
	}
	if len(e.tunnelFrames) != tunnelFrameIDCap {
		t.Fatal("rejected claim changed the all-processing cache")
	}
}

// TestTunnelOutboundStreamByteBound verifies that even an oversized transport
// budget cannot emit or retain more than 4 MiB. The stream tail must wait for the
// first batch's acks and then continue with newly assigned IDs.
func TestTunnelOutboundStreamByteBound(t *testing.T) {
	s := &Server{socksEngine: newSocksRelayEngine()}
	const agentID = "byte-bound-agent"
	const frameSize = 64 << 10
	tailBytes := 2 * frameSize
	total := tunnelOutboundMaxBytesPerAgent + tailBytes
	stream := bytes.Repeat([]byte("0123456789abcdef"), total/16)
	s.socksEngine.connections[7] = &socksRelayConn{
		connID: 7, agentID: agentID, outbound: [][]byte{stream}, outboundBytes: len(stream), lastActive: time.Now(),
	}

	var firstResp beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, true, &firstResp, frameSize, tunnelOutboundMaxBytesPerAgent+frameSize)
	first := firstResp.SocksFrames
	emitted := 0
	for _, f := range first {
		if len(f.Data) > frameSize {
			t.Fatalf("frame has %d bytes, cap is %d", len(f.Data), frameSize)
		}
		emitted += len(f.Data)
	}
	if emitted != tunnelOutboundMaxBytesPerAgent {
		t.Fatalf("emitted %d bytes, want %d", emitted, tunnelOutboundMaxBytesPerAgent)
	}
	if retained := s.socksEngine.tunnelOutboundSnapshot(agentID); len(retained) != len(first) {
		t.Fatalf("retained %d frames, emitted %d", len(retained), len(first))
	}
	requireUniqueTunnelFrameIDs(t, first)

	var retry beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, true, &retry, frameSize, tunnelOutboundMaxBytesPerAgent+frameSize)
	assertTunnelFramesEqual(t, retry.SocksFrames, first)

	var tailResp beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, tunnelFrameIDs(first), true, &tailResp, frameSize, tunnelOutboundMaxBytesPerAgent+frameSize)
	tail := tailResp.SocksFrames
	emitted = 0
	var gotTail []byte
	for _, f := range tail {
		emitted += len(f.Data)
		gotTail = append(gotTail, f.Data...)
	}
	if emitted != tailBytes || !bytes.Equal(gotTail, stream[tunnelOutboundMaxBytesPerAgent:]) {
		t.Fatalf("stream tail emitted %d bytes, want %d with identical content", emitted, tailBytes)
	}
	requireUniqueTunnelFrameIDs(t, first, tail)
}

// TestTunnelOutboundFrameBoundRetainsUndrainedPrefix queues more frames than a
// reliable response may retain. Only the bounded prefix is assigned an ID; the
// remainder must stay queued and follow after the prefix is acknowledged.
func TestTunnelOutboundFrameBoundRetainsUndrainedPrefix(t *testing.T) {
	s := &Server{socksEngine: newSocksRelayEngine()}
	const agentID = "frame-bound-agent"
	const controlCount = 200
	const rportCount = 500
	const lportCount = 400
	for i := range controlCount {
		s.socksEngine.enqueueFrame(agentID, socksFrame{ConnID: uint64(i + 1), Action: "connected"})
	}
	for i := range rportCount {
		if !s.socksEngine.enqueueRPortFwdFrame(agentID, socksFrame{ConnID: uint64(i + 1), Action: "rportfwd_data", Data: []byte{byte(i)}}) {
			t.Fatalf("enqueue rportfwd frame %d", i)
		}
	}
	for i := range lportCount {
		if !s.socksEngine.enqueueLPortFwdFrame(agentID, socksFrame{ConnID: uint64(i + 1), Action: "lportfwd_data", Data: []byte{byte(i)}}) {
			t.Fatalf("enqueue lportfwd frame %d", i)
		}
	}

	var firstResp beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, true, &firstResp, 1, 0)
	first := firstResp.SocksFrames
	if len(first) != tunnelOutboundMaxFramesPerAgent {
		t.Fatalf("emitted %d frames, want cap %d", len(first), tunnelOutboundMaxFramesPerAgent)
	}
	requireUniqueTunnelFrameIDs(t, first)
	retained := s.socksEngine.tunnelOutboundSnapshot(agentID)
	if len(retained) != tunnelOutboundMaxFramesPerAgent {
		t.Fatalf("retained %d frames, want cap %d", len(retained), tunnelOutboundMaxFramesPerAgent)
	}
	assertTunnelFramesEqual(t, retained, first)

	var tailResp beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, tunnelFrameIDs(first), true, &tailResp, 1, 0)
	tail := tailResp.SocksFrames
	wantTail := lportCount - (tunnelOutboundMaxFramesPerAgent - controlCount - rportCount)
	if len(tail) != wantTail {
		t.Fatalf("next collection emitted %d frames, want %d", len(tail), wantTail)
	}
	for i, f := range tail {
		want := lportCount - wantTail + i
		if f.Action != "lportfwd_data" || len(f.Data) != 1 || f.Data[0] != byte(want) {
			t.Fatalf("tail frame %d = %+v, want lportfwd payload %d", i, f, want)
		}
	}
	requireUniqueTunnelFrameIDs(t, first, tail)
}

// TestTunnelOutboundDatagramBudgetPrefix pins prefix selection across a lost
// response: retries do not consume the next frame's budget, and the unselected
// suffix is collected only after the retained prefix is acknowledged.
func TestTunnelOutboundDatagramBudgetPrefix(t *testing.T) {
	s := &Server{socksEngine: newSocksRelayEngine()}
	const agentID = "datagram-agent"
	payloads := [][]byte{[]byte("abc"), []byte("defg"), []byte("hijkl")}
	for i, payload := range payloads {
		if !s.socksEngine.enqueueRPortFwdFrame(agentID, socksFrame{ConnID: uint64(i + 1), Action: "rportfwd_data", Data: payload}) {
			t.Fatalf("enqueue frame %d", i)
		}
	}

	var firstResp beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, true, &firstResp, 8, 7)
	first := firstResp.SocksFrames
	if len(first) != 2 {
		t.Fatalf("prefix contains %d frames, want 2", len(first))
	}
	var retry beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, true, &retry, 8, 7)
	assertTunnelFramesEqual(t, retry.SocksFrames, first)

	var tail beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, tunnelFrameIDs(first), true, &tail, 8, 7)
	if len(tail.SocksFrames) != 1 || !bytes.Equal(tail.SocksFrames[0].Data, payloads[2]) {
		t.Fatalf("unselected suffix = %+v, want final payload", tail.SocksFrames)
	}
	requireUniqueTunnelFrameIDs(t, first, tail.SocksFrames)
}

// TestTunnelConcurrentCollectionBoundAndOrder races reliable collectors for one
// agent. Every response and snapshot must stay within the retained caps, and
// the single SOCKS stream must keep its exact byte order across both batches.
func TestTunnelConcurrentCollectionBoundAndOrder(t *testing.T) {
	s := &Server{socksEngine: newSocksRelayEngine()}
	const agentID = "concurrent-collection-agent"
	const frameSize = 4096
	const firstCount = tunnelOutboundMaxFramesPerAgent
	const tailCount = 76
	stream := make([]byte, (firstCount+tailCount)*frameSize)
	for i := range stream {
		stream[i] = byte(i*31 + 7)
	}
	s.socksEngine.connections[7] = &socksRelayConn{
		connID: 7, agentID: agentID, outbound: [][]byte{stream}, outboundBytes: len(stream), lastActive: time.Now(),
	}

	checkBatch := func(frames []socksFrame, count, offset int) {
		t.Helper()
		if len(frames) != count {
			t.Errorf("collection returned %d frames, want %d", len(frames), count)
			return
		}
		for i, f := range frames {
			start := offset + i*frameSize
			if f.Action != "data" || f.ConnID != 7 || f.ID == "" || len(f.Data) != frameSize {
				t.Errorf("frame %d metadata = %+v", i, f)
				continue
			}
			if !bytes.Equal(f.Data, stream[start:start+frameSize]) {
				t.Errorf("frame %d is out of byte order", i)
			}
		}
	}
	collectPhase := func(ackIDs []string, count, offset int) {
		t.Helper()
		start := make(chan struct{})
		var wg sync.WaitGroup
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				var resp beaconResponse
				s.processSOCKSRelayWithBudget(agentID, nil, ackIDs, true, &resp, frameSize, tunnelOutboundMaxBytesPerAgent+frameSize)
				checkBatch(resp.SocksFrames, count, offset)
				retained := s.socksEngine.tunnelOutboundSnapshot(agentID)
				bytes := 0
				for _, f := range retained {
					bytes += len(f.Data)
				}
				if len(retained) > tunnelOutboundMaxFramesPerAgent || bytes > tunnelOutboundMaxBytesPerAgent {
					t.Errorf("retained bounds exceeded: %d frames, %d bytes", len(retained), bytes)
				}
			}()
		}
		close(start)
		wg.Wait()
	}

	collectPhase(nil, firstCount, 0)
	first := s.socksEngine.tunnelOutboundSnapshot(agentID)
	checkBatch(first, firstCount, 0)
	collectPhase(tunnelFrameIDs(first), tailCount, firstCount*frameSize)
	tail := s.socksEngine.tunnelOutboundSnapshot(agentID)
	checkBatch(tail, tailCount, firstCount*frameSize)
	requireUniqueTunnelFrameIDs(t, first, tail)
}

// TestTunnelOversizeRetainedThenValid frames a stream-era retained frame at a
// smaller datagram frame size. The poison frame is removed and its SOCKS leg is
// closed, while the following valid retained and fresh frames still proceed.
func TestTunnelOversizeRetainedThenValid(t *testing.T) {
	drops := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "test_tunnel_drops_total"}, []string{"reason"})
	s := &Server{socksEngine: newSocksRelayEngine()}
	s.socksEngine.SetDropCounter(drops)
	const agentID = "oversize-retained-agent"
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	s.socksEngine.connections[1] = &socksRelayConn{connID: 1, agentID: agentID, tcpConn: server, lastActive: time.Now()}
	s.socksEngine.trackTunnelOutbound(agentID, []socksFrame{
		{ConnID: 1, Action: "data", Data: []byte("stream-era-oversize")},
		{ConnID: 2, Action: "data", Data: []byte("valid")},
	})
	if !s.socksEngine.enqueueRPortFwdFrame(agentID, socksFrame{ConnID: 3, Action: "rportfwd_data", Data: []byte("fresh")}) {
		t.Fatal("enqueue fresh frame")
	}

	var resp beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, true, &resp, 8, 64)
	if len(resp.SocksFrames) != 2 {
		t.Fatalf("oversize selection returned %+v, want two valid frames", resp.SocksFrames)
	}
	if string(resp.SocksFrames[0].Data) != "valid" || string(resp.SocksFrames[1].Data) != "fresh" {
		t.Fatalf("valid frames did not proceed in order: %+v", resp.SocksFrames)
	}
	for _, f := range resp.SocksFrames {
		if len(f.Data) > 8 || f.ID == "" {
			t.Fatalf("invalid reliable frame survived: %+v", f)
		}
	}
	if _, ok := s.socksEngine.connections[1]; ok {
		t.Fatal("oversized SOCKS connection was not terminated")
	}
	if got := testutil.ToFloat64(drops.WithLabelValues("tunnel_frame_oversize")); got != 1 {
		t.Fatalf("oversize drops = %v, want 1", got)
	}
}

func TestTunnelOversizeFreshForwardingFrameDoesNotBlockSuffix(t *testing.T) {
	s := &Server{socksEngine: newSocksRelayEngine()}
	const agentID = "oversize-fresh-agent"
	if !s.socksEngine.enqueueRPortFwdFrame(agentID, socksFrame{ConnID: 7, Action: "rportfwd_data", Data: []byte("too-large")}) {
		t.Fatal("enqueue oversized frame")
	}
	if !s.socksEngine.enqueueRPortFwdFrame(agentID, socksFrame{ConnID: 8, Action: "rportfwd_data", Data: []byte("ok")}) {
		t.Fatal("enqueue valid frame")
	}
	var resp beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, true, &resp, 4, 64)
	if len(resp.SocksFrames) != 1 || string(resp.SocksFrames[0].Data) != "ok" || resp.SocksFrames[0].ConnID != 8 {
		t.Fatalf("fresh oversize blocked or corrupted suffix: %+v", resp.SocksFrames)
	}
}

func TestTunnelOversizeTUNGatesAndQueuesDown(t *testing.T) {
	s := &Server{socksEngine: newSocksRelayEngine(), tunEngine: newTunEngine()}
	const agentID = "oversize-tun-agent"
	sess := &tunSession{agentID: agentID, status: "up", pending: [][]byte{[]byte("too-large"), []byte("valid")}, pendingBytes: 14}
	s.tunEngine.sessions[agentID] = sess
	var first beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, true, &first, 8, 64)
	if len(first.SocksFrames) != 0 {
		t.Fatalf("oversized TUN traffic was emitted: %+v", first.SocksFrames)
	}
	if s.tunEngine.get(agentID) != nil {
		t.Fatal("oversized TUN frame did not stop the helper")
	}
	sess.mu.Lock()
	pending, pendingBytes := len(sess.pending), sess.pendingBytes
	sess.mu.Unlock()
	if pending != 0 || pendingBytes != 0 {
		t.Fatalf("TUN retained queue was not cleared: %d packets, %d bytes", pending, pendingBytes)
	}
	var down beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, true, &down, 8, 64)
	if len(down.SocksFrames) != 1 || down.SocksFrames[0].Action != "tun_down" {
		t.Fatalf("tun_down was not queued after gating: %+v", down.SocksFrames)
	}
}

func TestTunnelReliableToLegacyDropsRetainedOutbound(t *testing.T) {
	drops := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "test_tunnel_downgrade_total"}, []string{"reason"})
	s := &Server{socksEngine: newSocksRelayEngine()}
	s.socksEngine.SetDropCounter(drops)
	const agentID = "downgrade-agent"
	if !s.socksEngine.enqueueRPortFwdFrame(agentID, socksFrame{ConnID: 1, Action: "rportfwd_data", Data: []byte("one")}) {
		t.Fatal("enqueue first frame")
	}
	if !s.socksEngine.enqueueRPortFwdFrame(agentID, socksFrame{ConnID: 2, Action: "rportfwd_data", Data: []byte("two")}) {
		t.Fatal("enqueue second frame")
	}
	var reliable beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, true, &reliable, 8, 3)
	if len(reliable.SocksFrames) != 1 || string(reliable.SocksFrames[0].Data) != "one" {
		t.Fatalf("reliable prefix = %+v", reliable.SocksFrames)
	}
	var legacy beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, false, &legacy, 8, 3)
	if len(legacy.SocksFrames) != 1 || string(legacy.SocksFrames[0].Data) != "two" || legacy.SocksFrames[0].ID != "" {
		t.Fatalf("legacy transition retransmitted stale data: %+v", legacy.SocksFrames)
	}
	if retained := s.socksEngine.tunnelOutboundSnapshot(agentID); len(retained) != 0 {
		t.Fatalf("downgrade retained %d frames", len(retained))
	}
	if got := testutil.ToFloat64(drops.WithLabelValues("tunnel_reliability_downgrade")); got != 1 {
		t.Fatalf("downgrade drops = %v, want 1", got)
	}
	var retry beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, true, &retry, 8, 3)
	if len(retry.SocksFrames) != 0 {
		t.Fatalf("stale reliable frame reappeared after downgrade: %+v", retry.SocksFrames)
	}
}

// TestTunnelOutboundAckFilteringPreservesOrder proves unknown and duplicate ack
// IDs are harmless and that filtering changes neither survivor order nor data.
func TestTunnelOutboundAckFilteringPreservesOrder(t *testing.T) {
	e := newSocksRelayEngine()
	frames := []socksFrame{
		{ID: "c", Action: "data", Data: []byte("third")},
		{ID: "a", Action: "data", Data: []byte("first")},
		{ID: "b", Action: "data", Data: []byte("second")},
		{ID: "d", Action: "data", Data: []byte("fourth")},
	}
	e.trackTunnelOutbound("agent", frames)
	e.ackTunnelOutbound("agent", nil)
	assertTunnelFramesEqual(t, e.tunnelOutboundSnapshot("agent"), frames)

	e.ackTunnelOutbound("agent", []string{"b", "unknown", "b"})
	want := []socksFrame{frames[0], frames[1], frames[3]}
	assertTunnelFramesEqual(t, e.tunnelOutboundSnapshot("agent"), want)
	e.ackTunnelOutbound("agent", []string{"a", "d", "c"})
	if got := e.tunnelOutboundSnapshot("agent"); len(got) != 0 {
		t.Fatalf("fully acknowledged queue still has %d frames", len(got))
	}
}

func TestTunnelOutboundControlPayloadHonorsBudget(t *testing.T) {
	s := &Server{socksEngine: newSocksRelayEngine()}
	const agentID = "control-budget-agent"
	s.socksEngine.enqueueFrame(agentID, socksFrame{ConnID: 1, Action: "connect", Data: []byte("0123456789")})
	if !s.socksEngine.enqueueRPortFwdFrame(agentID, socksFrame{ConnID: 2, Action: "rportfwd_data", Data: []byte("x")}) {
		t.Fatal("enqueue rportfwd frame")
	}

	var blocked beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, true, &blocked, 16, 5)
	if len(blocked.SocksFrames) != 0 || len(s.socksEngine.tunnelOutboundSnapshot(agentID)) != 0 {
		t.Fatalf("oversized control frame was emitted or retained: %+v", blocked.SocksFrames)
	}

	var emitted beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, true, &emitted, 16, 10)
	if len(emitted.SocksFrames) != 1 || emitted.SocksFrames[0].Action != "connect" || emitted.SocksFrames[0].ID == "" {
		t.Fatalf("budgeted control prefix = %+v", emitted.SocksFrames)
	}
	if len(s.socksEngine.tunnelOutboundSnapshot(agentID)) != 1 {
		t.Fatal("emitted control frame was not retained")
	}
}

func TestTunnelOutboundFrameBoundIncludesTUN(t *testing.T) {
	s := &Server{socksEngine: newSocksRelayEngine(), tunEngine: newTunEngine()}
	const agentID = "tun-frame-bound-agent"
	for i := range 200 {
		s.socksEngine.enqueueFrame(agentID, socksFrame{ConnID: uint64(i + 1), Action: "connected"})
	}
	for i := range 500 {
		if !s.socksEngine.enqueueRPortFwdFrame(agentID, socksFrame{ConnID: uint64(i + 1), Action: "rportfwd_data"}) {
			t.Fatalf("enqueue rportfwd frame %d", i)
		}
	}
	for i := range 300 {
		if !s.socksEngine.enqueueLPortFwdFrame(agentID, socksFrame{ConnID: uint64(i + 1), Action: "lportfwd_data"}) {
			t.Fatalf("enqueue lportfwd frame %d", i)
		}
	}
	sess := &tunSession{agentID: agentID}
	for i := range tunMaxPendingPackets {
		sess.pending = append(sess.pending, []byte{byte(i)})
		sess.pendingBytes++
	}
	s.tunEngine.sessions[agentID] = sess

	var first beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, true, &first, 64, 0)
	if len(first.SocksFrames) != tunnelOutboundMaxFramesPerAgent {
		t.Fatalf("combined frame count = %d, want cap %d", len(first.SocksFrames), tunnelOutboundMaxFramesPerAgent)
	}
	if got := len(s.socksEngine.tunnelOutboundSnapshot(agentID)); got != tunnelOutboundMaxFramesPerAgent {
		t.Fatalf("retained combined frame count = %d, want cap %d", got, tunnelOutboundMaxFramesPerAgent)
	}
	sess.mu.Lock()
	remainingTUN := len(sess.pending)
	sess.mu.Unlock()
	if remainingTUN != tunMaxPendingPackets-(tunnelOutboundMaxFramesPerAgent-1000) {
		t.Fatalf("requeued TUN packets = %d", remainingTUN)
	}

	var tail beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, tunnelFrameIDs(first.SocksFrames), true, &tail, 64, 0)
	if len(tail.SocksFrames) != remainingTUN {
		t.Fatalf("TUN tail frames = %d, want %d", len(tail.SocksFrames), remainingTUN)
	}
	requireUniqueTunnelFrameIDs(t, first.SocksFrames, tail.SocksFrames)
}

// TestTunnelReliabilityCapabilityResponses checks encrypted responses rely on
// AEAD, while plaintext registration/handshake/re-register responses bind the
// advertised capability to the registration key.
func TestTunnelReliabilityCapabilityResponses(t *testing.T) {
	s, _ := v2TestServer(t)
	const agentID = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	agent := v3TestAgent(t, s, agentID)
	assertAuthMAC := func(t *testing.T, resp beaconResponse) {
		t.Helper()
		if resp.TunnelReliabilityMAC == "" {
			t.Fatal("plaintext auth response has no tunnel reliability MAC")
		}
		if !protocol.VerifyTunnelReliabilityMAC(agent.regKey, agentID, resp.TunnelReliability, resp.TunnelReliabilityMAC) {
			t.Fatal("tunnel reliability MAC does not verify")
		}
		if protocol.VerifyTunnelReliabilityMAC(agent.regKey, agentID, resp.TunnelReliability+"-tampered", resp.TunnelReliabilityMAC) {
			t.Fatal("tampered capability verified")
		}
		if protocol.VerifyTunnelReliabilityMAC(agent.regKey, "other-agent", resp.TunnelReliability, resp.TunnelReliabilityMAC) {
			t.Fatal("capability MAC verified for another agent")
		}
		if protocol.VerifyTunnelReliabilityMAC([]byte("wrong-key"), agentID, resp.TunnelReliability, resp.TunnelReliabilityMAC) {
			t.Fatal("capability MAC verified with the wrong registration key")
		}
		oldServer := resp
		oldServer.TunnelReliabilityMAC = ""
		if protocol.VerifyTunnelReliabilityMAC(agent.regKey, agentID, oldServer.TunnelReliability, oldServer.TunnelReliabilityMAC) {
			t.Fatal("old-server response without a MAC verified")
		}
	}

	for _, tc := range []struct {
		name  string
		frame string
	}{
		{name: "registration", frame: agent.registerFrame()},
		{name: "handshake", frame: agent.handshakeFrame()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := v2Post(t, s, tc.frame)
			if w.Code != 200 {
				t.Fatalf("auth status = %d; body=%s", w.Code, w.Body.String())
			}
			var resp beaconResponse
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode auth response: %v", err)
			}
			if resp.TunnelReliability != protocol.TunnelReliabilityFrameIDV1 {
				t.Fatalf("auth capability = %q, want %q", resp.TunnelReliability, protocol.TunnelReliabilityFrameIDV1)
			}
			assertAuthMAC(t, resp)
		})
	}

	t.Run("reregister", func(t *testing.T) {
		const reregisterAgentID = "bbbbbbbb-cccc-4ddd-8eee-ffffffffffff"
		reregisterAgent := v3TestAgent(t, s, reregisterAgentID)
		w := v2Post(t, s, reregisterAgent.handshakeFrame())
		if w.Code != 200 {
			t.Fatalf("reregister status = %d; body=%s", w.Code, w.Body.String())
		}
		var resp beaconResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode reregister response: %v", err)
		}
		if !resp.Reregister || resp.TunnelReliability != protocol.TunnelReliabilityFrameIDV1 {
			t.Fatalf("reregister response = %+v", resp)
		}
		if !protocol.VerifyTunnelReliabilityMAC(reregisterAgent.regKey, reregisterAgentID, resp.TunnelReliability, resp.TunnelReliabilityMAC) {
			t.Fatal("reregister tunnel reliability MAC does not verify")
		}
	})

	if got := s.processBeaconWithBudget(beaconRequest{UUID: agentID, ProtocolVersion: protocol.CurrentProtocolVersion, Seq: agent.nextSeq()}, "", 0, 0).TunnelReliability; got != protocol.TunnelReliabilityFrameIDV1 {
		t.Fatalf("beacon capability = %q, want %q", got, protocol.TunnelReliabilityFrameIDV1)
	}

	const seq = 99
	raw, ok := s.buildBeaconResponse(agentID, seq, beaconResponse{TunnelReliability: "stale-value"})
	if !ok {
		t.Fatal("buildBeaconResponse failed")
	}
	var env beaconEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("decode encrypted envelope: %v", err)
	}
	aad := []byte(agentID + "\x00" + strconv.FormatUint(seq, 10))
	plain, err := s.sessionManager.DecryptWithAADB64(agentID, env.CipherB64, aad)
	if err != nil {
		t.Fatalf("decrypt response: %v", err)
	}
	if _, err := s.sessionManager.DecryptWithAADB64(agentID, env.CipherB64, []byte("wrong-aad")); err == nil {
		t.Fatal("encrypted response accepted wrong AAD")
	}
	var resp beaconResponse
	if err := json.Unmarshal(plain, &resp); err != nil {
		t.Fatalf("decode response plaintext: %v", err)
	}
	if resp.TunnelReliability != protocol.TunnelReliabilityFrameIDV1 {
		t.Fatalf("encrypted response capability = %q, want %q", resp.TunnelReliability, protocol.TunnelReliabilityFrameIDV1)
	}
	if resp.TunnelReliabilityMAC != "" {
		t.Fatal("encrypted response unexpectedly relies on a plaintext capability MAC")
	}
	empty, err := json.Marshal(beaconResponse{})
	if err != nil {
		t.Fatalf("marshal empty response: %v", err)
	}
	if bytes.Contains(empty, []byte("tunnel_reliability_mac")) {
		t.Fatal("empty tunnel reliability MAC was not omitted")
	}
}

// TestTunnelFirstSOCKSStartPreservesRetainedOutbound pins that starting the
// first SOCKS listener is not a teardown epoch: reliable rportfwd, lportfwd,
// and TUN frames retain their IDs and payloads across the start.
func TestTunnelFirstSOCKSStartPreservesRetainedOutbound(t *testing.T) {
	s := newSocksTestServer(t)
	s.tunEngine = newTunEngine()
	engine := s.socksEngine
	const agentID = "first-start-retained"
	if !engine.enqueueRPortFwdFrame(agentID, socksFrame{ConnID: 1, Action: "rportfwd_data", Data: []byte("rport")}) {
		t.Fatal("enqueue rportfwd frame")
	}
	if !engine.enqueueLPortFwdFrame(agentID, socksFrame{ConnID: 2, Action: "lportfwd_data", Data: []byte("lport")}) {
		t.Fatal("enqueue lportfwd frame")
	}
	s.tunEngine.sessions[agentID] = &tunSession{agentID: agentID, pending: [][]byte{[]byte("tun")}, pendingBytes: 3}

	var first beaconResponse
	s.processSOCKSRelayWithBudget(agentID, nil, nil, true, &first, 64, 64)
	if len(first.SocksFrames) != 3 {
		t.Fatalf("initial retained collection = %+v, want three frames", first.SocksFrames)
	}
	before := engine.tunnelOutboundSnapshot(agentID)
	beforeGeneration := engine.tunnelGenerationLocked(agentID)

	if _, err := engine.startSession(s, agentID, 0); err != nil {
		t.Fatalf("startSession: %v", err)
	}
	t.Cleanup(engine.stopAll)
	after := engine.tunnelOutboundSnapshot(agentID)
	assertTunnelFramesEqual(t, after, before)
	if got := engine.tunnelGenerationLocked(agentID); got != beforeGeneration {
		t.Fatalf("first SOCKS start changed generation from %d to %d", beforeGeneration, got)
	}
}

// TestTunnelAgentRegistryDoesNotGrowForStatelessBeacons proves static stripes
// stopSession removes its epoch; stopAll clears every remaining epoch.
func TestTunnelAgentRegistryDoesNotGrowForStatelessBeacons(t *testing.T) {
	s := newSocksTestServer(t)
	engine := s.socksEngine
	t.Cleanup(engine.stopAll)
	for i := range 512 {
		agentID := fmt.Sprintf("stateless-%d", i)
		for _, reliable := range []bool{false, true} {
			var resp beaconResponse
			s.processSOCKSRelayWithBudget(agentID, nil, nil, reliable, &resp, 64, 64)
		}
	}
	engine.tunnelAgentMu.Lock()
	epochs := len(engine.tunnelGeneration)
	engine.tunnelAgentMu.Unlock()
	if epochs != 0 {
		t.Fatalf("stateless beacons created %d generation registry entries", epochs)
	}

	const liveAgent = "live-session"
	if _, err := engine.startSession(s, liveAgent, 0); err != nil {
		t.Fatalf("startSession: %v", err)
	}
	engine.tunnelAgentMu.Lock()
	epochs = len(engine.tunnelGeneration)
	engine.tunnelAgentMu.Unlock()
	if epochs != 0 {
		t.Fatalf("first session start created %d generation registry entries", epochs)
	}
	if err := engine.stopSession(s, liveAgent); err != nil {
		t.Fatalf("stopSession: %v", err)
	}
	if s.hasActiveSocks(liveAgent) {
		t.Fatal("teardown left live session state")
	}
	engine.tunnelAgentMu.Lock()
	epochs = len(engine.tunnelGeneration)
	engine.tunnelAgentMu.Unlock()
	if epochs != 0 {
		t.Fatalf("teardown left %d epochs, want 0", epochs)
	}
	engine.stopAll()
	engine.tunnelAgentMu.Lock()
	epochs = len(engine.tunnelGeneration)
	engine.tunnelAgentMu.Unlock()
	if epochs != 0 {
		t.Fatalf("stopAll left %d teardown epochs", epochs)
	}
}

type tunnelReadGateConn struct {
	net.Conn
	readBytes int
	gateBytes int
	reached   chan struct{}
	release   chan struct{}
	once      sync.Once
}

func (c *tunnelReadGateConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.readBytes += n
	if c.readBytes >= c.gateBytes {
		c.once.Do(func() { close(c.reached) })
		<-c.release
	}
	return n, err
}

// TestTunnelShutdownRaceRejectsLateConnection deterministically pauses a
// completed SOCKS request before registration, tears down or replaces its
// session, then proves the late connection is closed rather than registered or
// allowed to enqueue a control frame into the new epoch.
func TestTunnelShutdownRaceRejectsLateConnection(t *testing.T) {
	for _, mode := range []string{"stop", "shutdown", "replace"} {
		t.Run(mode, func(t *testing.T) {
			s := newSocksTestServer(t)
			engine := s.socksEngine
			t.Cleanup(engine.stopAll)
			const agentID = "shutdown-race"
			if _, err := engine.startSession(s, agentID, 0); err != nil {
				t.Fatalf("startSession: %v", err)
			}
			oldSession := engine.getSession(agentID)
			client, server := socksPair(t)
			gated := &tunnelReadGateConn{
				Conn:      server,
				gateBytes: 13, // greeting (3) + IPv4 CONNECT request (10)
				reached:   make(chan struct{}),
				release:   make(chan struct{}),
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				engine.handleOperatorConn(s, oldSession, gated)
			}()

			if reply := socksGreet(t, client, 0x05, 0x00); reply[1] != 0x00 {
				t.Fatalf("greeting reply = % x, want no-auth", reply)
			}
			if _, err := client.Write([]byte{0x05, 0x01, 0x00, 0x01, 10, 9, 8, 7, 0x01, 0xBB}); err != nil {
				t.Fatalf("write CONNECT request: %v", err)
			}
			select {
			case <-gated.reached:
			case <-time.After(socksTestIOTimeout):
				t.Fatal("handler did not reach pre-registration gate")
			}

			switch mode {
			case "stop":
				if err := engine.stopSession(s, agentID); err != nil {
					t.Fatalf("stopSession: %v", err)
				}
			case "shutdown":
				engine.stopAll()
			case "replace":
				if err := engine.stopSession(s, agentID); err != nil {
					t.Fatalf("stopSession: %v", err)
				}
				if _, err := engine.startSession(s, agentID, 0); err != nil {
					t.Fatalf("replacement startSession: %v", err)
				}
			}
			close(gated.release)

			_ = client.SetReadDeadline(time.Now().Add(socksTestIOTimeout))
			if n, err := io.ReadFull(client, make([]byte, 10)); err == nil {
				t.Fatalf("late connection received %d-byte success reply", n)
			}
			select {
			case <-done:
			case <-time.After(socksTestIOTimeout):
				t.Fatal("late handler did not close")
			}
			engine.mu.Lock()
			remaining := len(engine.connections)
			engine.mu.Unlock()
			if remaining != 0 {
				t.Fatalf("late connection was registered: %d connections remain", remaining)
			}
			if frames := engine.collectPendingFrames(agentID, 0, 0); len(frames) != 0 {
				t.Fatalf("late connection enqueued frames: %+v", frames)
			}
		})
	}
}

// TestTunnelOperatorCloseAfterAgentCloseSkipsDuplicate proves the final
// operator-side close emits no notification once the agent already removed the
// connection.
func TestTunnelOperatorCloseAfterAgentCloseSkipsDuplicate(t *testing.T) {
	s := newSocksTestServer(t)
	engine := s.socksEngine
	t.Cleanup(engine.stopAll)
	const agentID = "duplicate-close"
	if _, err := engine.startSession(s, agentID, 0); err != nil {
		t.Fatalf("startSession: %v", err)
	}
	sess := engine.getSession(agentID)
	client, server := socksPair(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		engine.handleOperatorConn(s, sess, server)
	}()
	if reply := socksGreet(t, client, 0x05, 0x00); reply[1] != 0x00 {
		t.Fatalf("greeting reply = % x, want no-auth", reply)
	}
	if _, err := client.Write([]byte{0x05, 0x01, 0x00, 0x01, 10, 9, 8, 7, 0x01, 0xBB}); err != nil {
		t.Fatalf("write CONNECT request: %v", err)
	}
	if _, err := io.ReadFull(client, make([]byte, 10)); err != nil {
		t.Fatalf("read CONNECT reply: %v", err)
	}
	if frames := engine.collectPendingFrames(agentID, 0, 0); len(frames) != 1 || frames[0].Action != "connect" {
		t.Fatalf("initial frames = %+v, want connect", frames)
	}
	engine.processAgentData(s, agentID, []socksFrame{{ConnID: 1, Action: "close"}})
	select {
	case <-done:
	case <-time.After(socksTestIOTimeout):
		t.Fatal("operator handler did not exit after agent close")
	}
	if frames := engine.collectPendingFrames(agentID, 0, 0); len(frames) != 0 {
		t.Fatalf("agent close caused duplicate operator notification: %+v", frames)
	}
}

func BenchmarkTunnelDedupeAndRetransmit(b *testing.B) {
	engine := newSocksRelayEngine()
	const agentID = "benchmark-agent"
	frame := socksFrame{ID: "benchmark-frame", Action: "rportfwd_data", Data: []byte("payload")}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		claim, ok := engine.claimTunnelFrame(agentID, frame.ID, time.Now())
		if !ok {
			b.Fatal("fresh frame claim rejected")
		}
		engine.finishTunnelFrame(claim, true)
		if _, duplicate := engine.claimTunnelFrame(agentID, frame.ID, time.Now()); duplicate {
			b.Fatal("duplicate frame claim accepted")
		}
		engine.finishTunnelFrame(agentID+"\x00"+frame.ID, false)

		engine.trackTunnelOutbound(agentID, []socksFrame{frame})
		first := engine.tunnelOutboundSnapshot(agentID)
		second := engine.tunnelOutboundSnapshot(agentID)
		if len(first) != 1 || len(second) != 1 || first[0].ID != frame.ID || second[0].ID != frame.ID {
			b.Fatal("retransmission lost frame identity")
		}
		engine.ackTunnelOutbound(agentID, []string{first[0].ID})
	}
}
