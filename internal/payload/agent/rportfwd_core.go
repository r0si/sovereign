//go:build linux || windows || darwin
// +build linux windows darwin

package main

import (
	"net"
	"sync"
	"time"
)

// rportfwdConn tracks a single reverse-port-forward (pivot) connection. The
// agent dials `target` on behalf of the operator (who connected to the C2
// server's rportfwd listener); bytes read from the target are buffered as
// rportfwd_data frames for the next beacon, and rportfwd_data frames from the
// server are written through to the target.
var (
	rportfwdConns = make(map[uint64]*rportfwdConn)
	rportfwdMu    sync.Mutex
)

type rportfwdConn struct {
	connID   uint64
	target   string
	tcpConn  net.Conn
	mu       sync.Mutex
	closed   bool
	outbound []socksFrame
}

func rportfwdCollectOutbound() []socksFrame {
	rportfwdMu.Lock()
	defer rportfwdMu.Unlock()
	var frames []socksFrame
	for _, rc := range rportfwdConns {
		rc.mu.Lock()
		if len(rc.outbound) > 0 {
			frames = append(frames, rc.outbound...)
			rc.outbound = nil
		}
		// Reaping is deferred until an accepted beacon acknowledges this
		// batch, allowing failed transmissions to restore the tail frames.
		rc.mu.Unlock()
	}
	return frames
}

func rportfwdRequeueOutbound(frames []socksFrame) {
	byConn := make(map[uint64][]socksFrame)
	for _, frame := range frames {
		byConn[frame.ConnID] = append(byConn[frame.ConnID], frame)
	}
	rportfwdMu.Lock()
	defer rportfwdMu.Unlock()
	for connID, failed := range byConn {
		if rc := rportfwdConns[connID]; rc != nil {
			rc.mu.Lock()
			rc.outbound = prependRetainedTunnelFrames(rc.outbound, failed, socksMaxConnOut)
			rc.mu.Unlock()
		} else {
			for i := range failed {
				releaseTunnelBytes(tunnelFrameBytes(failed[i]))
				recordTunnelDrop(failed[i])
			}
		}
	}
}

func rportfwdAcknowledgeOutbound() {
	rportfwdMu.Lock()
	defer rportfwdMu.Unlock()
	for connID, rc := range rportfwdConns {
		rc.mu.Lock()
		if rc.closed && len(rc.outbound) == 0 {
			delete(rportfwdConns, connID)
		}
		rc.mu.Unlock()
	}
}

// releaseRportfwdOutboundLocked drops a replaced connection's queued frames.
// The caller holds rc.mu; collected in-flight frames are released by the batch
// acknowledgement instead.
func releaseRportfwdOutboundLocked(rc *rportfwdConn) {
	for i := range rc.outbound {
		releaseTunnelBytes(tunnelFrameBytes(rc.outbound[i]))
		recordTunnelDrop(rc.outbound[i])
		rc.outbound[i] = socksFrame{}
	}
	rc.outbound = nil
}

func rportfwdDial(connID uint64, target string) {
	conn, err := net.DialTimeout("tcp", target, 10*time.Second)
	rportfwdMu.Lock()
	if previous := rportfwdConns[connID]; previous != nil {
		previous.mu.Lock()
		previous.closed = true
		if previous.tcpConn != nil {
			previous.tcpConn.Close()
			previous.tcpConn = nil
		}
		releaseRportfwdOutboundLocked(previous)
		previous.mu.Unlock()
	}
	if err != nil {
		rc := &rportfwdConn{connID: connID, target: target, closed: true}
		rc.mu.Lock()
		rc.outbound, _ = appendRetainedTunnelFrame(rc.outbound, socksFrame{ConnID: connID, Action: "rportfwd_error", Data: []byte(err.Error())}, socksMaxConnOut)
		rc.mu.Unlock()
		rportfwdConns[connID] = rc
		rportfwdMu.Unlock()
		return
	}

	rc := &rportfwdConn{
		connID:  connID,
		target:  target,
		tcpConn: conn,
	}
	rc.mu.Lock()
	rc.outbound, _ = appendRetainedTunnelFrame(rc.outbound, socksFrame{ConnID: connID, Action: "rportfwd_connected"}, socksMaxConnOut)
	rc.mu.Unlock()
	rportfwdConns[connID] = rc
	rportfwdMu.Unlock()

	go func() {
		buf := make([]byte, 10240)
		for {
			n, err := conn.Read(buf)
			rportfwdMu.Lock()
			if rportfwdConns[connID] != rc {
				rportfwdMu.Unlock()
				return
			}
			if err != nil {
				rportfwdCloseLocked(connID)
				rportfwdMu.Unlock()
				return
			}
			rc.mu.Lock()
			rc.outbound, _ = appendRetainedTunnelFrame(rc.outbound, socksFrame{ConnID: connID, Action: "rportfwd_data", Data: append([]byte{}, buf[:n]...)}, socksMaxConnOut)
			rc.mu.Unlock()
			rportfwdMu.Unlock()
		}
	}()
}

func rportfwdWrite(connID uint64, data []byte) {
	// Read closed under the map lock (it is written under the same lock in
	// rportfwdClose) — reading it after unlocking was a data race.
	rportfwdMu.Lock()
	rc, ok := rportfwdConns[connID]
	closed := !ok || rc.closed
	rportfwdMu.Unlock()
	if closed {
		return
	}
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if rc.tcpConn != nil {
		rc.tcpConn.SetWriteDeadline(time.Now().Add(30 * time.Second))
		if _, err := rc.tcpConn.Write(data); err != nil {
			// A dead target leg must not linger: without this the entry
			// stays live, keeps buffering frames and silently drops them.
			rc.closed = true
			rc.tcpConn.Close()
			go rportfwdClose(connID)
		}
	}
}

// rportfwdClose marks the leg closed. The entry and any still-buffered
// outbound bytes are kept until the collector drains them and an accepted
// beacon acknowledges the batch.
func rportfwdClose(connID uint64) {
	rportfwdMu.Lock()
	rportfwdCloseLocked(connID)
	rportfwdMu.Unlock()
}

// rportfwdCloseLocked requires rportfwdMu. A read goroutine uses it directly
// so an old, replaced connection can never close the replacement with the same
// ID.
func rportfwdCloseLocked(connID uint64) {
	if rc, ok := rportfwdConns[connID]; ok {
		rc.mu.Lock()
		rc.closed = true
		if rc.tcpConn != nil {
			rc.tcpConn.Close()
			rc.tcpConn = nil
		}
		rc.mu.Unlock()
	}
}
