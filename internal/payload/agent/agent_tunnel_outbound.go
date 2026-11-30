package main

import (
	"container/heap"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/r0si/sovereign/pkg/protocol"
)

const (
	maxTunnelAckIDs       = 1024
	maxTunnelFrameIDBytes = 128
	maxTunnelAppliedIDs   = 65536
	tunnelAppliedTTL      = 10 * time.Minute
)

const (
	// Bound queued payloads across all connections, including batches waiting
	// for acknowledgement during a prolonged outage.
	maxTunnelOutboundBytes = 16 * 1024 * 1024
	// Conservatively include frame metadata and slice/string overhead.
	tunnelFrameOverheadBytes = 128
)

var (
	tunnelQueueMu       sync.Mutex
	tunnelQueuedBytes   int64
	tunnelDroppedFrames atomic.Uint64
	tunnelDroppedBytes  atomic.Uint64
)

var (
	pendingTunnelAcks  []string
	inflightTunnelAcks []string

	tunnelReliability atomic.Bool
	tunnelAppliedMu   sync.Mutex
	tunnelApplied     = make(map[string]time.Time)

	tunnelAppliedRevisions = make(map[string]uint64)
	tunnelAppliedHeap      tunnelAppliedHeapQueue
	tunnelAppliedRevision  uint64
)

type tunnelAppliedEntry struct {
	id       string
	applied  time.Time
	revision uint64
}

type tunnelAppliedHeapQueue []tunnelAppliedEntry

func (h tunnelAppliedHeapQueue) Len() int { return len(h) }
func (h tunnelAppliedHeapQueue) Less(i, j int) bool {
	if h[i].applied.Equal(h[j].applied) {
		return h[i].revision < h[j].revision
	}
	return h[i].applied.Before(h[j].applied)
}
func (h tunnelAppliedHeapQueue) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *tunnelAppliedHeapQueue) Push(x any)   { *h = append(*h, x.(tunnelAppliedEntry)) }
func (h *tunnelAppliedHeapQueue) Pop() any {
	old := *h
	n := len(old)
	entry := old[n-1]
	old[n-1] = tunnelAppliedEntry{}
	*h = old[:n-1]
	return entry
}

// rebuildTunnelAppliedHeapLocked is used only for initial state restoration.
// Normal processing maintains the heap incrementally and never scans the map.
func rebuildTunnelAppliedHeapLocked() {
	tunnelAppliedHeap = tunnelAppliedHeapQueue(make([]tunnelAppliedEntry, 0, len(tunnelApplied)))
	tunnelAppliedRevisions = make(map[string]uint64, len(tunnelApplied))
	tunnelAppliedRevision = 0
	for id, applied := range tunnelApplied {
		tunnelAppliedRevision++
		tunnelAppliedRevisions[id] = tunnelAppliedRevision
		heap.Push(&tunnelAppliedHeap, tunnelAppliedEntry{id: id, applied: applied, revision: tunnelAppliedRevision})
	}
}

func pruneTunnelAppliedLocked(now time.Time) {
	if len(tunnelAppliedHeap) == 0 && len(tunnelApplied) != 0 {
		rebuildTunnelAppliedHeapLocked()
	}
	for len(tunnelAppliedHeap) > 0 {
		entry := tunnelAppliedHeap[0]
		applied, exists := tunnelApplied[entry.id]
		if !exists || tunnelAppliedRevisions[entry.id] != entry.revision || !applied.Equal(entry.applied) {
			heap.Pop(&tunnelAppliedHeap)
			continue
		}
		if now.Sub(applied) < tunnelAppliedTTL {
			return
		}
		heap.Pop(&tunnelAppliedHeap)
		delete(tunnelApplied, entry.id)
		delete(tunnelAppliedRevisions, entry.id)
	}
}

func recordTunnelAppliedLocked(id string, now time.Time) {
	if len(tunnelApplied) >= maxTunnelAppliedIDs {
		pruneTunnelAppliedLocked(now)
		for len(tunnelApplied) >= maxTunnelAppliedIDs && len(tunnelAppliedHeap) > 0 {
			entry := heap.Pop(&tunnelAppliedHeap).(tunnelAppliedEntry)
			applied, exists := tunnelApplied[entry.id]
			if !exists || tunnelAppliedRevisions[entry.id] != entry.revision || !applied.Equal(entry.applied) {
				continue
			}
			delete(tunnelApplied, entry.id)
			delete(tunnelAppliedRevisions, entry.id)
		}
	}
	tunnelAppliedRevision++
	tunnelApplied[id] = now
	tunnelAppliedRevisions[id] = tunnelAppliedRevision
	heap.Push(&tunnelAppliedHeap, tunnelAppliedEntry{id: id, applied: now, revision: tunnelAppliedRevision})
}

type tunnelOutboundBatch struct {
	socks         []socksFrame
	rportfwd      []socksFrame
	lportfwd      []socksFrame
	retainedBytes int64
	transmitted   bool
}

func collectTunnelOutboundBatch() tunnelOutboundBatch {
	batch := tunnelOutboundBatch{
		socks:    socksCollectOutbound(),
		rportfwd: rportfwdCollectOutbound(),
		lportfwd: lportfwdCollectOutbound(),
	}
	assignTunnelFrameIDs(batch.socks)
	assignTunnelFrameIDs(batch.rportfwd)
	assignTunnelFrameIDs(batch.lportfwd)
	batch.retainedBytes = retainedTunnelFramesBytes(batch.socks) + retainedTunnelFramesBytes(batch.rportfwd) + retainedTunnelFramesBytes(batch.lportfwd)
	return batch
}

// markTransportDispatch records whether this batch was actually carried by an
// encrypted envelope dispatched to a transport. Registration/handshake bodies
// and envelopes that failed to build never reach this point.
func (b *tunnelOutboundBatch) markTransportDispatch(kind agentFrameKind) {
	b.transmitted = kind == agentFrameEncrypted
}

// splitTunnelOutboundFrames restores relay ownership after SocksData has been
// bounded for datagram transport. Stable frame IDs and per-relay order survive
// the split so retries and acknowledgements affect only the included prefix.
func splitTunnelOutboundFrames(frames []socksFrame) (socks, rportfwd, lportfwd []socksFrame) {
	for _, frame := range frames {
		switch {
		case strings.HasPrefix(frame.Action, "rportfwd_"):
			rportfwd = append(rportfwd, frame)
		case strings.HasPrefix(frame.Action, "lportfwd_"):
			lportfwd = append(lportfwd, frame)
		default:
			socks = append(socks, frame)
		}
	}
	return socks, rportfwd, lportfwd
}

func assignTunnelFrameIDs(frames []socksFrame) {
	for i := range frames {
		if frames[i].ID == "" {
			frames[i].ID = protocol.UUIDv7()
		}
	}
}

func (b tunnelOutboundBatch) requeue() {
	socksRequeueOutbound(b.socks)
	rportfwdRequeueOutbound(b.rportfwd)
	lportfwdRequeueOutbound(b.lportfwd)
}

func (b tunnelOutboundBatch) acknowledge() {
	socksAcknowledgeOutbound()
	rportfwdAcknowledgeOutbound()
	lportfwdAcknowledgeOutbound()
	releaseTunnelBytes(b.retainedBytes)
	b.retainedBytes = 0
}

// queueTunnelAck records a consumed server frame for the next negotiated
// beacon. An ID already pending or in flight must not be queued twice.
func queueTunnelAck(id string) {
	if id == "" {
		return
	}
	pendingMu.Lock()
	defer pendingMu.Unlock()
	if containsTunnelAck(pendingTunnelAcks, id) || containsTunnelAck(inflightTunnelAcks, id) {
		return
	}
	pendingTunnelAcks = append(pendingTunnelAcks, id)
	if len(pendingTunnelAcks) > maxTunnelAckIDs {
		pendingTunnelAcks = pendingTunnelAcks[len(pendingTunnelAcks)-maxTunnelAckIDs:]
	}
}

func containsTunnelAck(ids []string, id string) bool {
	for _, existing := range ids {
		if existing == id {
			return true
		}
	}
	return false
}

// attachPendingTunnelAcks moves the pending set in flight immediately before
// request transmission. Legacy peers neither send nor retain these acks.
func attachPendingTunnelAcks(req *BeaconRequest) {
	if !tunnelReliability.Load() {
		return
	}
	pendingMu.Lock()
	inflightTunnelAcks = pendingTunnelAcks
	pendingTunnelAcks = nil
	req.SocksAckIDs = inflightTunnelAcks
	pendingMu.Unlock()
}

func clearInflightTunnelAcks() {
	pendingMu.Lock()
	inflightTunnelAcks = nil
	pendingMu.Unlock()
}

// restoreInflightTunnelAcks returns unaccepted acks ahead of newly queued
// acks, deduplicating both sets and retaining the bounded oldest-first policy.
func restoreInflightTunnelAcks() {
	pendingMu.Lock()
	defer pendingMu.Unlock()
	if len(inflightTunnelAcks) == 0 {
		return
	}
	restored := make([]string, 0, len(inflightTunnelAcks)+len(pendingTunnelAcks))
	for _, id := range inflightTunnelAcks {
		if id != "" && !containsTunnelAck(restored, id) {
			restored = append(restored, id)
		}
	}
	for _, id := range pendingTunnelAcks {
		if id != "" && !containsTunnelAck(restored, id) {
			restored = append(restored, id)
		}
	}
	if len(restored) > maxTunnelAckIDs {
		restored = restored[len(restored)-maxTunnelAckIDs:]
	}
	pendingTunnelAcks = restored
	inflightTunnelAcks = nil
}

func retryTunnelOutboundBatch(batch tunnelOutboundBatch) {
	// Reliability peers replay every unacknowledged batch. Legacy peers drop a
	// batch only after its encrypted envelope reached transport dispatch; auth
	// frames and envelope-build failures never carried the batch at all.
	if !batch.transmitted || tunnelReliability.Load() {
		batch.requeue()
		return
	}
	releaseTunnelBytes(batch.retainedBytes)
}

// prependTunnelFrames restores a failed batch ahead of frames produced while
// the beacon was in flight. Dropping the oldest entries preserves the existing
// per-connection queue bound without changing the order of retained frames.
func prependTunnelFrames(queue, failed []socksFrame, limit int) []socksFrame {
	if len(failed) == 0 {
		return queue
	}
	combined := make([]socksFrame, 0, len(failed)+len(queue))
	combined = append(combined, failed...)
	combined = append(combined, queue...)
	if len(combined) > limit {
		combined = combined[len(combined)-limit:]
	}
	return combined
}

func tunnelFrameBytes(frame socksFrame) int64 {
	idBytes := len(frame.ID)
	if idBytes < 36 { // reserve UUIDv7 space before collect assigns the ID
		idBytes = 36
	}
	return int64(tunnelFrameOverheadBytes + idBytes + len(frame.Action) + len(frame.Data))
}

func retainedTunnelFramesBytes(frames []socksFrame) int64 {
	var total int64
	for i := range frames {
		total += tunnelFrameBytes(frames[i])
	}
	return total
}

func reserveTunnelBytes(n int64) bool {
	if n > maxTunnelOutboundBytes {
		return false
	}
	tunnelQueueMu.Lock()
	defer tunnelQueueMu.Unlock()
	if tunnelQueuedBytes+n > maxTunnelOutboundBytes {
		return false
	}
	tunnelQueuedBytes += n
	return true
}

func tunnelBytesAvailable(n int64) bool {
	tunnelQueueMu.Lock()
	defer tunnelQueueMu.Unlock()
	return n <= maxTunnelOutboundBytes && tunnelQueuedBytes+n <= maxTunnelOutboundBytes
}

func releaseTunnelBytes(n int64) {
	if n <= 0 {
		return
	}
	tunnelQueueMu.Lock()
	tunnelQueuedBytes -= n
	if tunnelQueuedBytes < 0 {
		tunnelQueuedBytes = 0
	}
	tunnelQueueMu.Unlock()
}

func recordTunnelDrop(frame socksFrame) {
	tunnelDroppedFrames.Add(1)
	tunnelDroppedBytes.Add(uint64(tunnelFrameBytes(frame)))
	if Debug {
		fmt.Printf("[tunnel] dropped %s frame for conn %d (%d retained bytes)\n", frame.Action, frame.ConnID, tunnelFrameBytes(frame))
	}
}

// appendRetainedTunnelFrame enforces the per-queue frame cap and global byte
// cap. Existing traffic evicts its oldest frame; a new connection with an
// empty queue is rejected when the outage budget is exhausted.
func appendRetainedTunnelFrame(queue []socksFrame, frame socksFrame, limit int) ([]socksFrame, bool) {
	n := tunnelFrameBytes(frame)
	if n > maxTunnelOutboundBytes {
		recordTunnelDrop(frame)
		return queue, false
	}
	for {
		if reserveTunnelBytes(n) {
			if len(queue) >= limit {
				dropped := queue[0]
				queue[0] = socksFrame{}
				queue = queue[1:]
				releaseTunnelBytes(tunnelFrameBytes(dropped))
				recordTunnelDrop(dropped)
				continue
			}
			return append(queue, frame), true
		}
		if len(queue) == 0 {
			recordTunnelDrop(frame)
			return queue, false
		}
		dropped := queue[0]
		queue[0] = socksFrame{}
		queue = queue[1:]
		releaseTunnelBytes(tunnelFrameBytes(dropped))
		recordTunnelDrop(dropped)
	}
}

// prependRetainedTunnelFrames restores already-accounted in-flight frames.
// Only the discarded prefix releases its reservation; retained frames keep
// their charge across collect/retry cycles.
func prependRetainedTunnelFrames(queue, failed []socksFrame, limit int) []socksFrame {
	if len(failed) == 0 {
		return queue
	}
	combined := make([]socksFrame, 0, len(failed)+len(queue))
	combined = append(combined, failed...)
	combined = append(combined, queue...)
	for len(combined) > limit || !tunnelBytesAvailable(0) {
		if len(combined) == 0 {
			break
		}
		dropped := combined[0]
		combined[0] = socksFrame{}
		combined = combined[1:]
		releaseTunnelBytes(tunnelFrameBytes(dropped))
		recordTunnelDrop(dropped)
	}
	return combined
}
