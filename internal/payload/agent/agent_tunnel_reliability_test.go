//go:build linux || windows || darwin
// +build linux windows darwin

package main

import (
	"fmt"
	"github.com/r0si/sovereign/pkg/protocol"
	"io"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"
)

type tunnelTestState struct {
	socksConns    map[uint64]*socksRelayConn
	socksOrphan   []socksFrame
	udpConns      map[uint64]*udpRelayConn
	udpOrphan     []socksFrame
	rportfwdConns map[uint64]*rportfwdConn
	lportfwdConns map[uint64]*lpfConn
	pendingAcks   []string
	inflightAcks  []string
	reliability   bool
	applied       map[string]time.Time
	appliedHeap   tunnelAppliedHeapQueue
	revisions     map[string]uint64
	revision      uint64
	queuedBytes   int64
	droppedFrames uint64
	droppedBytes  uint64
	closedOrder   []uint64
	closedSet     map[uint64]struct{}
}

func isolateTunnelTestState(t *testing.T) {
	t.Helper()
	socksRelayMu.Lock()
	tunnelQueueMu.Lock()
	udpRelayMu.Lock()
	rportfwdMu.Lock()
	lpfMu.Lock()
	pendingMu.Lock()
	tunnelAppliedMu.Lock()
	state := tunnelTestState{
		socksConns:    socksRelayConns,
		socksOrphan:   socksOrphanOut,
		udpConns:      udpRelayConns,
		udpOrphan:     udpOrphanOut,
		rportfwdConns: rportfwdConns,
		lportfwdConns: lpfConns,
		pendingAcks:   pendingTunnelAcks,
		inflightAcks:  inflightTunnelAcks,
		reliability:   tunnelReliability.Load(),
		applied:       tunnelApplied,
		appliedHeap:   tunnelAppliedHeap,
		revisions:     tunnelAppliedRevisions,
		revision:      tunnelAppliedRevision,
		queuedBytes:   tunnelQueuedBytes,
		droppedFrames: tunnelDroppedFrames.Load(),
		droppedBytes:  tunnelDroppedBytes.Load(),
		closedOrder:   lpfClosedOrder,
		closedSet:     lpfClosedSet,
	}
	socksRelayConns = make(map[uint64]*socksRelayConn)
	socksOrphanOut = nil
	udpRelayConns = make(map[uint64]*udpRelayConn)
	udpOrphanOut = nil
	rportfwdConns = make(map[uint64]*rportfwdConn)
	lpfConns = make(map[uint64]*lpfConn)
	lpfClosedOrder = nil
	lpfClosedSet = make(map[uint64]struct{})
	pendingTunnelAcks = nil
	inflightTunnelAcks = nil
	tunnelReliability.Store(false)
	tunnelApplied = make(map[string]time.Time)
	tunnelAppliedHeap = nil
	tunnelAppliedRevisions = make(map[string]uint64)
	tunnelAppliedRevision = 0
	tunnelQueuedBytes = 0
	tunnelDroppedFrames.Store(0)
	tunnelDroppedBytes.Store(0)
	tunnelQueueMu.Unlock()
	tunnelAppliedMu.Unlock()
	pendingMu.Unlock()
	lpfMu.Unlock()
	rportfwdMu.Unlock()
	udpRelayMu.Unlock()
	socksRelayMu.Unlock()
	t.Cleanup(func() {
		socksRelayMu.Lock()
		tunnelQueueMu.Lock()
		udpRelayMu.Lock()
		rportfwdMu.Lock()
		lpfMu.Lock()
		pendingMu.Lock()
		tunnelAppliedMu.Lock()
		socksRelayConns = state.socksConns
		socksOrphanOut = state.socksOrphan
		udpRelayConns = state.udpConns
		udpOrphanOut = state.udpOrphan
		rportfwdConns = state.rportfwdConns
		lpfConns = state.lportfwdConns
		pendingTunnelAcks = state.pendingAcks
		inflightTunnelAcks = state.inflightAcks
		tunnelReliability.Store(state.reliability)
		tunnelApplied = state.applied
		tunnelAppliedHeap = state.appliedHeap
		tunnelAppliedRevisions = state.revisions
		tunnelAppliedRevision = state.revision
		tunnelQueuedBytes = state.queuedBytes
		tunnelDroppedFrames.Store(state.droppedFrames)
		tunnelDroppedBytes.Store(state.droppedBytes)
		lpfClosedOrder = state.closedOrder
		lpfClosedSet = state.closedSet
		tunnelQueueMu.Unlock()
		tunnelAppliedMu.Unlock()
		pendingMu.Unlock()
		lpfMu.Unlock()
		rportfwdMu.Unlock()
		udpRelayMu.Unlock()
		socksRelayMu.Unlock()
	})
}

func tunnelFrameKeys(frames []socksFrame) []string {
	keys := make([]string, len(frames))
	for i, frame := range frames {
		keys[i] = fmt.Sprintf("%s/%s/%x", frame.ID, frame.Action, frame.Data)
	}
	return keys
}

func TestTunnelOutboundBatchPreservesFailedFramesAndAcknowledges(t *testing.T) {
	isolateTunnelTestState(t)

	socksInitial := []socksFrame{
		{ConnID: 11, ID: "socks-1", Action: "data", Data: []byte("one")},
		{ConnID: 11, ID: "socks-2", Action: "close", Data: []byte("two")},
	}
	rportfwdInitial := []socksFrame{
		{ConnID: 21, ID: "rportfwd-1", Action: "rportfwd_data", Data: []byte("three")},
		{ConnID: 21, ID: "rportfwd-2", Action: "rportfwd_close", Data: []byte("four")},
	}
	lportfwdInitial := []socksFrame{
		{ConnID: 31, ID: "lportfwd-1", Action: "lportfwd_data", Data: []byte("five")},
		{ConnID: 31, ID: "lportfwd-2", Action: "lportfwd_close", Data: []byte("six")},
	}
	socksRelayConns[11] = &socksRelayConn{closed: true, outbound: append([]socksFrame(nil), socksInitial...)}
	rportfwdConns[21] = &rportfwdConn{connID: 21, closed: true, outbound: append([]socksFrame(nil), rportfwdInitial...)}
	lpfConns[31] = &lpfConn{connID: 31, closed: true, outbound: append([]socksFrame(nil), lportfwdInitial...)}

	batch := collectTunnelOutboundBatch()
	if !reflect.DeepEqual(tunnelFrameKeys(batch.socks), tunnelFrameKeys(socksInitial)) ||
		!reflect.DeepEqual(tunnelFrameKeys(batch.rportfwd), tunnelFrameKeys(rportfwdInitial)) ||
		!reflect.DeepEqual(tunnelFrameKeys(batch.lportfwd), tunnelFrameKeys(lportfwdInitial)) {
		t.Fatalf("collected batch changed frames: %+v", batch)
	}
	if socksRelayConns[11] == nil || rportfwdConns[21] == nil || lpfConns[31] == nil {
		t.Fatal("collect reaped a closed connection before acknowledgement")
	}

	// Frames produced while the beacon is in flight must remain behind the
	// restored failed batch for the same connection.
	socksRelayConns[11].outbound = append(socksRelayConns[11].outbound, socksFrame{ConnID: 11, ID: "socks-new", Action: "data", Data: []byte("new")})
	rportfwdConns[21].outbound = append(rportfwdConns[21].outbound, socksFrame{ConnID: 21, ID: "rportfwd-new", Action: "rportfwd_data", Data: []byte("new")})
	lpfConns[31].outbound = append(lpfConns[31].outbound, socksFrame{ConnID: 31, ID: "lportfwd-new", Action: "lportfwd_data", Data: []byte("new")})
	batch.requeue()

	delivered := collectTunnelOutboundBatch()
	wantSocks := append(append([]socksFrame(nil), socksInitial...), socksFrame{ConnID: 11, ID: "socks-new", Action: "data", Data: []byte("new")})
	wantRportfwd := append(append([]socksFrame(nil), rportfwdInitial...), socksFrame{ConnID: 21, ID: "rportfwd-new", Action: "rportfwd_data", Data: []byte("new")})
	wantLportfwd := append(append([]socksFrame(nil), lportfwdInitial...), socksFrame{ConnID: 31, ID: "lportfwd-new", Action: "lportfwd_data", Data: []byte("new")})
	if !reflect.DeepEqual(tunnelFrameKeys(delivered.socks), tunnelFrameKeys(wantSocks)) ||
		!reflect.DeepEqual(tunnelFrameKeys(delivered.rportfwd), tunnelFrameKeys(wantRportfwd)) ||
		!reflect.DeepEqual(tunnelFrameKeys(delivered.lportfwd), tunnelFrameKeys(wantLportfwd)) {
		t.Fatalf("requeue changed IDs, payloads, or order: %+v", delivered)
	}
	socksRelayConns[12] = &socksRelayConn{}
	rportfwdConns[22] = &rportfwdConn{connID: 22}
	lpfConns[32] = &lpfConn{connID: 32}

	// Acknowledgement must not discard a newly queued tail, and must retain
	// open connections even after their current queue drains.
	socksRelayConns[11].outbound = append(socksRelayConns[11].outbound, socksFrame{ConnID: 11, ID: "socks-tail", Action: "close"})
	rportfwdConns[21].outbound = append(rportfwdConns[21].outbound, socksFrame{ConnID: 21, ID: "rportfwd-tail", Action: "rportfwd_close"})
	lpfConns[31].outbound = append(lpfConns[31].outbound, socksFrame{ConnID: 31, ID: "lportfwd-tail", Action: "lportfwd_close"})
	delivered.acknowledge()
	if socksRelayConns[11] == nil || rportfwdConns[21] == nil || lpfConns[31] == nil {
		t.Fatal("acknowledgement reaped a connection with queued tail frames")
	}

	tail := collectTunnelOutboundBatch()
	tail.requeue()
	collectTunnelOutboundBatch().acknowledge()
	if socksRelayConns[11] != nil || rportfwdConns[21] != nil || lpfConns[31] != nil {
		t.Fatal("accepted drained closed connections were not reaped")
	}
	if socksRelayConns[12] == nil || rportfwdConns[22] == nil || lpfConns[32] == nil {
		t.Fatal("acknowledgement reaped an open connection")
	}
}

func TestTunnelOutboundBatchAssignsStableIDs(t *testing.T) {
	isolateTunnelTestState(t)
	socksRelayConns[1] = &socksRelayConn{outbound: []socksFrame{{ConnID: 1, Action: "data", Data: []byte("s")}}}
	rportfwdConns[2] = &rportfwdConn{connID: 2, outbound: []socksFrame{{ConnID: 2, Action: "rportfwd_data", Data: []byte("r")}}}
	lpfConns[3] = &lpfConn{connID: 3, outbound: []socksFrame{{ConnID: 3, Action: "lportfwd_data", Data: []byte("l")}}}

	batch := collectTunnelOutboundBatch()
	frames := [][]socksFrame{batch.socks, batch.rportfwd, batch.lportfwd}
	ids := make(map[string]bool)
	for _, group := range frames {
		if len(group) != 1 || len(group[0].ID) != 36 || group[0].ID[14] != '7' {
			t.Fatalf("missing UUIDv7 frame ID: %+v", group)
		}
		if ids[group[0].ID] {
			t.Fatalf("duplicate generated frame ID %q", group[0].ID)
		}
		ids[group[0].ID] = true
	}
	batch.requeue()
	replayed := collectTunnelOutboundBatch()
	for i, group := range [][]socksFrame{replayed.socks, replayed.rportfwd, replayed.lportfwd} {
		if len(group) != 1 || group[0].ID != frames[i][0].ID {
			t.Fatalf("requeue regenerated frame ID: got %+v want %+v", group, frames[i])
		}
	}
}

func TestTunnelOutboundBatchSplitPreservesRelayOwnership(t *testing.T) {
	isolateTunnelTestState(t)
	frames := []socksFrame{
		{ConnID: 1, ID: "socks-included", Action: "data"},
		{ConnID: 2, ID: "rport-included", Action: "rportfwd_data"},
		{ConnID: 3, ID: "lport-included", Action: "lportfwd_data"},
		{ConnID: 1, ID: "socks-withheld", Action: "close"},
		{ConnID: 2, ID: "rport-withheld", Action: "rportfwd_close"},
		{ConnID: 3, ID: "lport-withheld", Action: "lportfwd_close"},
	}
	socks, rportfwd, lportfwd := splitTunnelOutboundFrames(frames[:3])
	if len(socks) != 1 || len(rportfwd) != 1 || len(lportfwd) != 1 ||
		socks[0].ID != "socks-included" || rportfwd[0].ID != "rport-included" || lportfwd[0].ID != "lport-included" {
		t.Fatalf("included relay ownership changed: %+v / %+v / %+v", socks, rportfwd, lportfwd)
	}
	withheldSocks, withheldRportfwd, withheldLportfwd := splitTunnelOutboundFrames(frames[3:])
	socksRelayConns[1] = &socksRelayConn{}
	rportfwdConns[2] = &rportfwdConn{connID: 2}
	lpfConns[3] = &lpfConn{connID: 3}
	tunnelOutboundBatch{socks: withheldSocks, rportfwd: withheldRportfwd, lportfwd: withheldLportfwd}.requeue()
	replayed := collectTunnelOutboundBatch()
	if len(replayed.socks) != 1 || replayed.socks[0].ID != "socks-withheld" ||
		len(replayed.rportfwd) != 1 || replayed.rportfwd[0].ID != "rport-withheld" ||
		len(replayed.lportfwd) != 1 || replayed.lportfwd[0].ID != "lport-withheld" {
		t.Fatalf("withheld suffix was misrouted: %+v", replayed)
	}
}

func TestTunnelRequeueRoutesOrphansAndPreservesBounds(t *testing.T) {
	isolateTunnelTestState(t)

	newer := make([]socksFrame, socksMaxConnOut-1)
	for i := range newer {
		newer[i] = socksFrame{ConnID: 1, ID: fmt.Sprintf("new-%d", i), Action: "data", Data: []byte{byte(i)}}
	}
	socksRelayConns[1] = &socksRelayConn{outbound: newer}
	failed := []socksFrame{
		{ConnID: 1, ID: "failed-0", Action: "data", Data: []byte("zero")},
		{ConnID: 1, ID: "failed-1", Action: "data", Data: []byte("one")},
		{ConnID: 2, ID: "orphan-connected", Action: "connected"},
		{ConnID: 3, ID: "missing-data", Action: "data", Data: []byte("drop")},
		{ConnID: 4, ID: "orphan-close", Action: "close"},
		{ConnID: 5, ID: "udp", Action: "udp_data", Data: []byte("datagram")},
	}
	socksOrphanOut = []socksFrame{{ConnID: 2, ID: "new-control", Action: "close"}}
	udpOrphanOut = []socksFrame{{ConnID: 5, ID: "new-udp", Action: "udp_data", Data: []byte("new")}}
	socksRequeueOutbound(failed)

	got := socksRelayConns[1].outbound
	if len(got) != socksMaxConnOut || got[0].ID != "failed-1" || got[len(got)-1].ID != fmt.Sprintf("new-%d", socksMaxConnOut-2) {
		t.Fatalf("per-connection bound/order not preserved: len=%d first=%+v last=%+v", len(got), got[0], got[len(got)-1])
	}
	if keys := tunnelFrameKeys(socksOrphanOut); !reflect.DeepEqual(keys, []string{"orphan-connected/connected/", "orphan-close/close/", "new-control/close/"}) {
		t.Fatalf("orphan controls = %v", keys)
	}
	if keys := tunnelFrameKeys(udpOrphanOut); !reflect.DeepEqual(keys, []string{"udp/udp_data/646174616772616d", "new-udp/udp_data/6e6577"}) {
		t.Fatalf("orphan UDP frames = %v", keys)
	}
}

type tunnelRecordingConn struct {
	writes int
	closes int
}

func (c *tunnelRecordingConn) Read([]byte) (int, error)         { return 0, io.EOF }
func (c *tunnelRecordingConn) Write(p []byte) (int, error)      { c.writes++; return len(p), nil }
func (c *tunnelRecordingConn) Close() error                     { c.closes++; return nil }
func (c *tunnelRecordingConn) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (c *tunnelRecordingConn) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (c *tunnelRecordingConn) SetDeadline(time.Time) error      { return nil }
func (c *tunnelRecordingConn) SetReadDeadline(time.Time) error  { return nil }
func (c *tunnelRecordingConn) SetWriteDeadline(time.Time) error { return nil }

func TestTunnelDuplicateFramesSuppressActionsButReturnIDs(t *testing.T) {
	isolateTunnelTestState(t)
	tcp := &tunnelRecordingConn{}
	rportfwd := &tunnelRecordingConn{}
	lportfwd := &tunnelRecordingConn{}
	socksRelayConns[1] = &socksRelayConn{tcpConn: tcp}
	rportfwdConns[2] = &rportfwdConn{connID: 2, tcpConn: rportfwd}
	lpfConns[3] = &lpfConn{connID: 3, tcpConn: lportfwd}

	frames := []socksFrame{
		{ConnID: 1, ID: "data", Action: "data", Data: []byte("once")},
		{ConnID: 1, ID: "data", Action: "data", Data: []byte("once")},
		{ConnID: 1, Action: "data", Data: []byte("legacy")},
		{ConnID: 1, Action: "data", Data: []byte("legacy")},
		{ConnID: 1, ID: "close", Action: "close"},
		{ConnID: 1, ID: "close", Action: "close"},
		{ConnID: 2, ID: "rportfwd-close", Action: "rportfwd_close"},
		{ConnID: 2, ID: "rportfwd-close", Action: "rportfwd_close"},
		{ConnID: 3, ID: "lportfwd-close", Action: "lportfwd_close"},
		{ConnID: 3, ID: "lportfwd-close", Action: "lportfwd_close"},
	}
	consumed := socksProcessFrames(frames)
	want := []string{"data", "data", "close", "close", "rportfwd-close", "rportfwd-close", "lportfwd-close", "lportfwd-close"}
	if !reflect.DeepEqual(consumed, want) {
		t.Fatalf("consumed IDs = %v, want %v", consumed, want)
	}
	if tcp.writes != 3 || tcp.closes != 1 {
		t.Fatalf("TCP actions: writes=%d closes=%d, want 3/1", tcp.writes, tcp.closes)
	}
	if rportfwd.closes != 1 || lportfwd.closes != 1 {
		t.Fatalf("control closes: rportfwd=%d lportfwd=%d, want 1/1", rportfwd.closes, lportfwd.closes)
	}
	if len(lpfConns[3].outbound) != 1 || lpfConns[3].outbound[0].Action != "lportfwd_close" {
		t.Fatalf("duplicate lportfwd close enqueued again: %+v", lpfConns[3].outbound)
	}
	for _, id := range consumed {
		queueTunnelAck(id)
	}
	if !reflect.DeepEqual(pendingTunnelAcks, []string{"data", "close", "rportfwd-close", "lportfwd-close"}) {
		t.Fatalf("acks were not deduplicated: %v", pendingTunnelAcks)
	}
}

func TestTunnelFrameDedupeTTLCapAndOverlongID(t *testing.T) {
	isolateTunnelTestState(t)
	before := time.Now()
	tunnelApplied["expired"] = before.Add(-tunnelAppliedTTL - time.Second)
	tunnelApplied["fresh"] = before
	overlong := strings.Repeat("x", maxTunnelFrameIDBytes+1)
	valid := strings.Repeat("v", maxTunnelFrameIDBytes)
	overlongConn := &tunnelRecordingConn{}
	validConn := &tunnelRecordingConn{}
	socksRelayConns[1] = &socksRelayConn{tcpConn: overlongConn}
	socksRelayConns[2] = &socksRelayConn{tcpConn: validConn}

	after := time.Now()
	consumed := socksProcessFrames([]socksFrame{
		{ConnID: 1, ID: overlong, Action: "close"},
		{ConnID: 2, ID: valid, Action: "close"},
		{ConnID: 9, ID: "expired", Action: "tunnel_add"},
		{ConnID: 9, ID: "fresh", Action: "tunnel_add"},
	})
	if !reflect.DeepEqual(consumed, []string{overlong, valid, "expired", "fresh"}) {
		t.Fatalf("consumed IDs = %v", consumed)
	}
	if overlongConn.closes != 0 || validConn.closes != 1 {
		t.Fatalf("ID length handling: overlong closes=%d valid closes=%d", overlongConn.closes, validConn.closes)
	}
	if _, ok := tunnelApplied[overlong]; ok {
		t.Fatal("overlong ID was retained")
	}
	if tunnelApplied["expired"].Equal(before.Add(-tunnelAppliedTTL - time.Second)) {
		t.Fatal("expired ID was not evicted and recorded after handling")
	}
	if applied := tunnelApplied["fresh"]; applied.Before(before) || applied.After(after) {
		t.Fatal("fresh duplicate timestamp changed")
	}

	tunnelApplied = make(map[string]time.Time, maxTunnelAppliedIDs+1)
	tunnelAppliedHeap = nil
	tunnelAppliedRevisions = make(map[string]uint64)
	tunnelAppliedRevision = 0
	base := time.Now()
	tunnelAppliedMu.Lock()
	for i := range maxTunnelAppliedIDs {
		recordTunnelAppliedLocked(fmt.Sprintf("cap-%05d", i), base)
	}
	tunnelAppliedMu.Unlock()
	socksProcessFrames([]socksFrame{{ConnID: 9, ID: "cap-new", Action: "tunnel_add"}})
	if len(tunnelApplied) != maxTunnelAppliedIDs {
		t.Fatalf("applied ID cap = %d, want %d", len(tunnelApplied), maxTunnelAppliedIDs)
	}
	if _, ok := tunnelApplied["cap-00000"]; ok {
		t.Fatal("earliest applied ID was not evicted at cap")
	}
	if _, ok := tunnelApplied["cap-new"]; !ok {
		t.Fatal("new applied ID was not recorded")
	}
	if len(tunnelAppliedHeap) > maxTunnelAppliedIDs {
		t.Fatalf("applied heap grew beyond cap: %d", len(tunnelAppliedHeap))
	}
}

func TestTunnelAckQueueCapDedupeAndInflightRestore(t *testing.T) {
	isolateTunnelTestState(t)
	queueTunnelAck("a")
	queueTunnelAck("b")
	queueTunnelAck("a")
	inflightTunnelAcks = []string{"in-flight"}
	queueTunnelAck("in-flight")
	if !reflect.DeepEqual(pendingTunnelAcks, []string{"a", "b"}) {
		t.Fatalf("pending acks = %v", pendingTunnelAcks)
	}
	clearInflightTunnelAcks()
	tunnelReliability.Store(true)
	req := BeaconRequest{}
	attachPendingTunnelAcks(&req)
	if !reflect.DeepEqual(req.SocksAckIDs, []string{"a", "b"}) || len(pendingTunnelAcks) != 0 ||
		!reflect.DeepEqual(inflightTunnelAcks, []string{"a", "b"}) {
		t.Fatalf("ack attachment: req=%v pending=%v inflight=%v", req.SocksAckIDs, pendingTunnelAcks, inflightTunnelAcks)
	}
	queueTunnelAck("c")
	queueTunnelAck("a")
	restoreInflightTunnelAcks()
	if !reflect.DeepEqual(pendingTunnelAcks, []string{"a", "b", "c"}) || len(inflightTunnelAcks) != 0 {
		t.Fatalf("restored acks: pending=%v inflight=%v", pendingTunnelAcks, inflightTunnelAcks)
	}

	pendingTunnelAcks = nil
	for i := range maxTunnelAckIDs + 10 {
		queueTunnelAck(fmt.Sprintf("ack-%04d", i))
	}
	if len(pendingTunnelAcks) != maxTunnelAckIDs || pendingTunnelAcks[0] != "ack-0010" || pendingTunnelAcks[len(pendingTunnelAcks)-1] != "ack-1033" {
		t.Fatalf("ack cap did not drop oldest: len=%d first=%q last=%q", len(pendingTunnelAcks), pendingTunnelAcks[0], pendingTunnelAcks[len(pendingTunnelAcks)-1])
	}
}

func TestTunnelOldPeerSkipsAckAndRetry(t *testing.T) {
	isolateTunnelTestState(t)
	pendingTunnelAcks = []string{"unsent"}
	req := BeaconRequest{}
	attachPendingTunnelAcks(&req)
	if len(req.SocksAckIDs) != 0 || !reflect.DeepEqual(pendingTunnelAcks, []string{"unsent"}) || len(inflightTunnelAcks) != 0 {
		t.Fatalf("legacy peer ack state: req=%v pending=%v inflight=%v", req.SocksAckIDs, pendingTunnelAcks, inflightTunnelAcks)
	}

	failed := socksFrame{ConnID: 1, ID: "failed", Action: "data", Data: []byte("payload")}
	retained := tunnelFrameBytes(failed)
	if !reserveTunnelBytes(retained) {
		t.Fatal("reserve failed test frame")
	}
	socksRelayConns[1] = &socksRelayConn{outbound: []socksFrame{{ConnID: 1, ID: "new", Action: "data", Data: []byte("new")}}}
	batch := tunnelOutboundBatch{socks: []socksFrame{failed}, retainedBytes: retained, transmitted: true}
	retryTunnelOutboundBatch(batch)
	if got := tunnelFrameKeys(socksRelayConns[1].outbound); !reflect.DeepEqual(got, []string{"new/data/6e6577"}) {
		t.Fatalf("legacy peer retried transmitted batch: %v", got)
	}
	if tunnelQueuedBytes != 0 {
		t.Fatalf("legacy transmitted batch leaked %d retained bytes", tunnelQueuedBytes)
	}
}

func TestTunnelOutboundBatchRequeuesUntransmittedLegacyFrames(t *testing.T) {
	for _, tc := range []struct {
		name string
		auth bool
	}{
		{name: "auth frame", auth: true},
		{name: "envelope build failure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			isolateTunnelTestState(t)
			frame := socksFrame{ConnID: 1, ID: "stable-id", Action: "data", Data: []byte("payload")}
			socksRelayConns[1] = &socksRelayConn{}
			socksRelayConns[1].outbound, _ = appendRetainedTunnelFrame(nil, frame, socksMaxConnOut)
			batch := collectTunnelOutboundBatch()
			if tc.auth {
				batch.markTransportDispatch(agentFrameRegister)
			}
			// Envelope-build failures never call markTransportDispatch.
			retryTunnelOutboundBatch(batch)
			replayed := collectTunnelOutboundBatch()
			if len(replayed.socks) != 1 || replayed.socks[0].ID != frame.ID {
				t.Fatalf("untransmitted legacy batch was not requeued: %+v", replayed.socks)
			}
			if tunnelQueuedBytes != replayed.retainedBytes {
				t.Fatalf("retry accounting: queued=%d batch=%d", tunnelQueuedBytes, replayed.retainedBytes)
			}
			replayed.acknowledge()
		})
	}
}

func TestTunnelDownFailedRetryReturnsToOrphanQueue(t *testing.T) {
	isolateTunnelTestState(t)
	frame := socksFrame{ConnID: 0, ID: "stable-tun-down", Action: "tun_down"}
	retained := tunnelFrameBytes(frame)
	if !reserveTunnelBytes(retained) {
		t.Fatal("reserve failed tun_down frame")
	}
	socksRequeueOutbound([]socksFrame{frame})
	if len(socksOrphanOut) != 1 || socksOrphanOut[0].ID != frame.ID {
		t.Fatalf("tun_down did not return to orphan queue: %+v", socksOrphanOut)
	}
	if tunnelQueuedBytes != retained || tunnelDroppedFrames.Load() != 0 {
		t.Fatalf("tun_down retry accounting: bytes=%d drops=%d", tunnelQueuedBytes, tunnelDroppedFrames.Load())
	}
}

func TestTunnelReliabilityAuthCapability(t *testing.T) {
	isolateTunnelTestState(t)
	savedKey, savedUUID := agentRegKey, agentUUID
	t.Cleanup(func() { agentRegKey, agentUUID = savedKey, savedUUID })
	agentRegKey = []byte("deterministic-agent-registration-key")
	agentUUID = "11111111-2222-4333-8444-555555555555"
	capability := protocol.TunnelReliabilityFrameIDV1
	mac := protocol.TunnelReliabilityMAC(agentRegKey, agentUUID, capability)

	tunnelReliability.Store(true)
	applyAuthTunnelReliability("", "")
	if tunnelReliability.Load() {
		t.Fatal("old server without capability enabled reliability")
	}
	applyAuthTunnelReliability(capability, "")
	if tunnelReliability.Load() {
		t.Fatal("missing capability MAC enabled reliability")
	}
	applyAuthTunnelReliability(capability, "tampered")
	if tunnelReliability.Load() {
		t.Fatal("tampered capability MAC enabled reliability")
	}
	applyAuthTunnelReliability(capability, mac)
	if !tunnelReliability.Load() {
		t.Fatal("valid capability MAC did not enable reliability")
	}
	applyAuthTunnelReliability("frame-id-v2", mac)
	if tunnelReliability.Load() {
		t.Fatal("unrecognized capability enabled reliability")
	}
	agentRegKey = []byte("wrong-registration-key")
	applyAuthTunnelReliability(capability, mac)
	if tunnelReliability.Load() {
		t.Fatal("MAC from another registration key enabled reliability")
	}
}

func TestTunnelQuickBeaconRequestNegotiation(t *testing.T) {
	isolateTunnelTestState(t)
	results := []TaskResult{{Type: "shell", Output: "ok"}}
	tunnelReliability.Store(false)
	if req := newQuickBeaconRequest(results); req.TunnelReliability != "" {
		t.Fatalf("legacy peer quick request advertised %q", req.TunnelReliability)
	}
	tunnelReliability.Store(true)
	for i := 0; i < 3; i++ {
		req := newQuickBeaconRequest(results)
		if req.TunnelReliability != protocol.TunnelReliabilityFrameIDV1 || len(req.Results) != 1 || req.Results[0].Output != "ok" {
			t.Fatalf("negotiated quick request = %+v", req)
		}
	}
}

func TestTunnelGlobalOutboundByteBound(t *testing.T) {
	isolateTunnelTestState(t)
	socksRelayConns[1] = &socksRelayConn{}
	socksRelayConns[2] = &socksRelayConn{}
	payload := make([]byte, 32*1024)
	for i := 0; i < maxTunnelOutboundBytes/(32*1024)+64; i++ {
		socksEnqueueOut(uint64(i%2+1), "data", payload)
		if tunnelQueuedBytes > maxTunnelOutboundBytes {
			t.Fatalf("global retained bytes exceeded cap: %d", tunnelQueuedBytes)
		}
	}
	actual := retainedTunnelFramesBytes(socksRelayConns[1].outbound) + retainedTunnelFramesBytes(socksRelayConns[2].outbound)
	if actual != tunnelQueuedBytes || actual > maxTunnelOutboundBytes {
		t.Fatalf("retained accounting = %d, actual = %d, cap = %d", tunnelQueuedBytes, actual, maxTunnelOutboundBytes)
	}
	if tunnelDroppedFrames.Load() == 0 || tunnelDroppedBytes.Load() == 0 {
		t.Fatal("global pressure did not record explicit drops")
	}

	// Collected but unacknowledged frames remain charged across outage retries.
	tunnelReliability.Store(true)
	for cycle := 0; cycle < 3; cycle++ {
		batch := collectTunnelOutboundBatch()
		if tunnelQueuedBytes != batch.retainedBytes || tunnelQueuedBytes > maxTunnelOutboundBytes {
			t.Fatalf("cycle %d lost in-flight byte accounting: queued=%d batch=%d", cycle, tunnelQueuedBytes, batch.retainedBytes)
		}
		socksEnqueueOut(1, "data", []byte("tail"))
		batch.requeue()
		if tunnelQueuedBytes > maxTunnelOutboundBytes {
			t.Fatalf("cycle %d retry exceeded global cap: %d", cycle, tunnelQueuedBytes)
		}
	}
	collectTunnelOutboundBatch().acknowledge()
	if tunnelQueuedBytes != 0 {
		t.Fatalf("acknowledgement leaked %d retained bytes", tunnelQueuedBytes)
	}
}

func TestRportFwdGlobalOutboundByteAccounting(t *testing.T) {
	isolateTunnelTestState(t)
	const connections = 8
	for id := uint64(1); id <= connections; id++ {
		rportfwdConns[id] = &rportfwdConn{connID: id}
	}
	payload := make([]byte, 32*1024)
	for i := range maxTunnelOutboundBytes/(32*1024) + connections {
		id := uint64(i%connections + 1)
		rc := rportfwdConns[id]
		rc.mu.Lock()
		rc.outbound, _ = appendRetainedTunnelFrame(rc.outbound, socksFrame{ConnID: id, Action: "rportfwd_data", Data: payload}, socksMaxConnOut)
		rc.mu.Unlock()
		if tunnelQueuedBytes > maxTunnelOutboundBytes {
			t.Fatalf("rportfwd retained bytes exceeded cap: %d", tunnelQueuedBytes)
		}
	}
	var actual int64
	for _, rc := range rportfwdConns {
		actual += retainedTunnelFramesBytes(rc.outbound)
	}
	if actual != tunnelQueuedBytes || actual > maxTunnelOutboundBytes || tunnelDroppedFrames.Load() == 0 {
		t.Fatalf("rportfwd accounting: actual=%d queued=%d cap=%d drops=%d", actual, tunnelQueuedBytes, maxTunnelOutboundBytes, tunnelDroppedFrames.Load())
	}

	batch := collectTunnelOutboundBatch()
	if batch.retainedBytes != tunnelQueuedBytes || retainedTunnelFramesBytes(batch.rportfwd) != tunnelQueuedBytes {
		t.Fatalf("rportfwd bytes missing from batch: batch=%d rportfwd=%d queued=%d", batch.retainedBytes, retainedTunnelFramesBytes(batch.rportfwd), tunnelQueuedBytes)
	}
	tunnelReliability.Store(true)
	rc := rportfwdConns[1]
	rc.mu.Lock()
	rc.outbound, _ = appendRetainedTunnelFrame(rc.outbound, socksFrame{ConnID: 1, Action: "rportfwd_data", Data: []byte("tail")}, socksMaxConnOut)
	rc.mu.Unlock()
	batch.requeue()
	if tunnelQueuedBytes > maxTunnelOutboundBytes {
		t.Fatalf("rportfwd retry exceeded cap: %d", tunnelQueuedBytes)
	}
	collectTunnelOutboundBatch().acknowledge()
	if tunnelQueuedBytes != 0 {
		t.Fatalf("rportfwd acknowledgement leaked %d retained bytes", tunnelQueuedBytes)
	}
}

func TestRportFwdMissingRetryAndReplacementReleaseBytes(t *testing.T) {
	isolateTunnelTestState(t)
	missing := socksFrame{ConnID: 1, ID: "missing", Action: "rportfwd_data", Data: []byte("payload")}
	missingBytes := tunnelFrameBytes(missing)
	if !reserveTunnelBytes(missingBytes) {
		t.Fatal("reserve missing frame")
	}
	rportfwdRequeueOutbound([]socksFrame{missing})
	if tunnelQueuedBytes != 0 || tunnelDroppedFrames.Load() != 1 {
		t.Fatalf("missing retry accounting: bytes=%d drops=%d", tunnelQueuedBytes, tunnelDroppedFrames.Load())
	}

	old := &rportfwdConn{connID: 2}
	oldFrame := socksFrame{ConnID: 2, Action: "rportfwd_data", Data: []byte("old")}
	old.outbound, _ = appendRetainedTunnelFrame(nil, oldFrame, socksMaxConnOut)
	rportfwdConns[2] = old
	rportfwdDial(2, "invalid-target")
	replacement := rportfwdConns[2]
	if replacement == old || len(replacement.outbound) != 1 || replacement.outbound[0].Action != "rportfwd_error" {
		t.Fatalf("replacement did not emit accounted error: %+v", replacement)
	}
	want := retainedTunnelFramesBytes(replacement.outbound)
	if tunnelQueuedBytes != want || tunnelDroppedFrames.Load() != 2 {
		t.Fatalf("replacement accounting: bytes=%d want=%d drops=%d", tunnelQueuedBytes, want, tunnelDroppedFrames.Load())
	}
	collectTunnelOutboundBatch().acknowledge()
	if tunnelQueuedBytes != 0 {
		t.Fatalf("replacement acknowledgement leaked %d bytes", tunnelQueuedBytes)
	}
}

func TestLPortFwdClosedTombstoneBound(t *testing.T) {
	isolateTunnelTestState(t)
	oldest := &lpfConn{connID: 1, closed: true}
	oldest.outbound, _ = appendRetainedTunnelFrame(nil, socksFrame{ConnID: 1, Action: "lportfwd_close"}, socksMaxConnOut)
	lpfConns[1] = oldest
	lpfNoteClosed(1)
	for id := uint64(2); id <= lpfMaxClosedConnections+1; id++ {
		lc := &lpfConn{connID: id, closed: true}
		lpfConns[id] = lc
		lpfNoteClosed(id)
		if len(lpfClosedSet) > lpfMaxClosedConnections || len(lpfClosedOrder) > lpfMaxClosedConnections || len(lpfConns) > lpfMaxClosedConnections {
			t.Fatalf("tombstone state grew beyond cap at id %d", id)
		}
	}
	if _, exists := lpfConns[1]; exists {
		t.Fatal("oldest closed tombstone was not evicted")
	}
	if _, exists := lpfConns[2]; !exists {
		t.Fatal("oldest eviction did not preserve FIFO order")
	}
	if tunnelQueuedBytes != 0 || tunnelDroppedFrames.Load() != 1 {
		t.Fatalf("tombstone eviction accounting: bytes=%d drops=%d", tunnelQueuedBytes, tunnelDroppedFrames.Load())
	}
}

func TestLPortFwdRejectsAcceptWhenGlobalBudgetFull(t *testing.T) {
	isolateTunnelTestState(t)
	socksRelayConns[1] = &socksRelayConn{}
	payload := make([]byte, maxTunnelOutboundBytes-tunnelFrameOverheadBytes-36-len("data"))
	socksEnqueueOut(1, "data", payload)
	if tunnelQueuedBytes != maxTunnelOutboundBytes {
		t.Fatalf("failed to fill test budget: %d", tunnelQueuedBytes)
	}
	h := &lpfListener{target: "10.0.0.1:80"}
	h.wg.Add(1)
	rec := &tunnelRecordingConn{}
	h.tunnel(rec)
	if rec.closes != 1 || len(lpfConns) != 0 {
		t.Fatalf("new accept was not rejected cleanly: closes=%d conns=%d", rec.closes, len(lpfConns))
	}
}

func TestTunnelDownFrameDeduplicates(t *testing.T) {
	isolateTunnelTestState(t)
	frames := []socksFrame{
		{ConnID: 0, ID: "tun-down-1", Action: "tun_down"},
		{ConnID: 0, ID: "tun-down-1", Action: "tun_down"},
	}
	consumed := socksProcessFrames(frames)
	if !reflect.DeepEqual(consumed, []string{"tun-down-1", "tun-down-1"}) {
		t.Fatalf("tun_down consumed IDs = %v", consumed)
	}
	if _, exists := tunnelApplied["tun-down-1"]; !exists {
		t.Fatal("tun_down was not recorded for acknowledgement dedupe")
	}
}
