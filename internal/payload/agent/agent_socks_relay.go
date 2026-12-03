//go:build linux || windows || darwin
// +build linux windows darwin

package main

import (
	"encoding/binary"
	"fmt"
	"net"
	"time"
)

func socksProcessFrames(frames []socksFrame) []string {
	var consumed []string
	pruned := false

	for _, f := range frames {
		validID := f.ID != "" && len(f.ID) <= maxTunnelFrameIDBytes
		if f.ID != "" {
			consumed = append(consumed, f.ID)
			if !validID {
				continue
			}
			tunnelAppliedMu.Lock()
			if !pruned {
				pruneTunnelAppliedLocked(time.Now())
				pruned = true
			}
			_, duplicate := tunnelApplied[f.ID]
			tunnelAppliedMu.Unlock()
			if duplicate {
				continue
			}
		}

		switch f.Action {
		case "connect":
			go socksHandleConnect(f.ConnID, string(f.Data))
		case "data":
			socksHandleData(f.ConnID, f.Data)
		case "close":
			socksHandleClose(f.ConnID)
		case "rportfwd_connect":
			go rportfwdDial(f.ConnID, string(f.Data))
		case "rportfwd_data":
			rportfwdWrite(f.ConnID, f.Data)
		case "rportfwd_close":
			rportfwdClose(f.ConnID)
		case "lportfwd_data":
			lpfWrite(f.ConnID, f.Data)
		case "lportfwd_close":
			lpfCloseLocal(f.ConnID)
		case "tunnel_add":
			// Legacy dynamic-routing frames: the route store was removed with
			// the tunnel_add_route task (never consumed by the SOCKS relay).
		case "tunnel_remove":
			// Legacy dynamic-routing frames: see tunnel_add.

		// UDP ASSOCIATE
		case "udp_associate":
			go socksHandleUDPAssociate(f.ConnID)
		case "udp_data":
			socksHandleUDPData(f.ConnID, f.Data)

		// Linux TUN framed over the same SOCKS beacon channel.
		case "tun_data":
			tunWritePacket(f.Data)
		case "tun_down":
			if err := stopAgentTUN(); err != nil {
				logDebugf("tun_down: %v", err)
			}
		}

		if validID {
			tunnelAppliedMu.Lock()
			recordTunnelAppliedLocked(f.ID, time.Now())
			tunnelAppliedMu.Unlock()
		}
	}
	return consumed
}

func socksHandleConnect(connID uint64, destAddr string) {
	conn, err := net.DialTimeout("tcp", destAddr, 10*time.Second)
	if err != nil {
		if Debug {
			fmt.Printf("[socks] connect %s failed: %v\n", destAddr, err)
		}
		// Send close to orphan buffer ? server will close operator TCP on receipt.
		// Always enqueue so operator connection doesn't hang.
		socksEnqueueOut(connID, "close", nil)
		return
	}

	rc := &socksRelayConn{tcpConn: conn}
	socksRelayMu.Lock()
	socksRelayConns[connID] = rc
	socksRelayMu.Unlock()

	socksEnqueueOut(connID, "connected", nil)

	if Debug {
		fmt.Printf("[socks] connected to %s (conn %d)\n", destAddr, connID)
	}

	// Read from target ? buffer for server
	buf := make([]byte, 32*1024) // 32KB read chunks
	for {
		conn.SetReadDeadline(time.Now().Add(SocksReadTimeout))
		n, err := conn.Read(buf)
		if n > 0 {
			data := make([]byte, n)
			copy(data, buf[:n])
			socksEnqueueOut(connID, "data", data)
		}
		if err != nil {
			break
		}
	}

	// Target disconnected. Mark closed but KEEP the entry: bytes enqueued
	// since the last beacon must still be drained and acknowledged before
	// socksAcknowledgeOutbound reaps the connection.
	socksRelayMu.Lock()
	if rc2, ok := socksRelayConns[connID]; ok {
		rc2.mu.Lock()
		rc2.closed = true
		rc2.mu.Unlock()
	}
	socksRelayMu.Unlock()
	socksEnqueueOut(connID, "close", nil)

	if Debug {
		fmt.Printf("[socks] target %s disconnected (conn %d)\n", destAddr, connID)
	}
}

func socksHandleData(connID uint64, data []byte) {
	socksRelayMu.Lock()
	conn, ok := socksRelayConns[connID]
	socksRelayMu.Unlock()
	if !ok || len(data) == 0 {
		return
	}
	conn.mu.Lock()
	defer conn.mu.Unlock()
	if conn.closed {
		return
	}
	conn.tcpConn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := conn.tcpConn.Write(data); err != nil {
		// Write failed: mark the relay closed and drop the underlying
		// connection so we don't silently lose data or leak the socket.
		conn.closed = true
		conn.tcpConn.Close()
		return
	}
	conn.tcpConn.SetWriteDeadline(time.Time{})
}

func socksHandleClose(connID uint64) {
	socksRelayMu.Lock()
	conn, ok := socksRelayConns[connID]
	if ok {
		delete(socksRelayConns, connID)
		conn.mu.Lock()
		conn.closed = true
		for i := range conn.outbound {
			releaseTunnelBytes(tunnelFrameBytes(conn.outbound[i]))
			conn.outbound[i] = socksFrame{}
		}
		conn.outbound = nil
		conn.mu.Unlock()
	}
	socksRelayMu.Unlock()
	if ok && conn.tcpConn != nil {
		conn.tcpConn.Close()
	}

	// Also clean up UDP associations with the same ConnID
	udpRelayMu.Lock()
	uc, uok := udpRelayConns[connID]
	if uok {
		delete(udpRelayConns, connID)
	}
	udpRelayMu.Unlock()
	if uok {
		uc.mu.Lock()
		uc.closed = true
		uc.mu.Unlock()
		uc.udpConn.Close()
	}
}

// socksHandleUDPAssociate starts a local UDP listener on the agent for
// relaying UDP datagrams through the C2 tunnel for the given association.
func socksHandleUDPAssociate(connID uint64) {
	udpConn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		if Debug {
			fmt.Printf("[socks] UDP ASSOCIATE listen failed: %v\n", err)
		}
		return
	}

	uc := &udpRelayConn{
		connID:  connID,
		udpConn: udpConn,
	}

	udpRelayMu.Lock()
	udpRelayConns[connID] = uc
	udpRelayMu.Unlock()

	if Debug {
		fmt.Printf("[socks] UDP ASSOCIATE started on port %d (conn %d)\n",
			udpConn.LocalAddr().(*net.UDPAddr).Port, connID)
	}

	// Read goroutine: captures response datagrams from any target and
	// sends them back to the server via the C2 tunnel.
	buf := make([]byte, 65535)
	go func() {
		defer func() {
			udpRelayMu.Lock()
			if existing, ok := udpRelayConns[connID]; ok && existing == uc {
				delete(udpRelayConns, connID)
			}
			udpRelayMu.Unlock()
			udpConn.Close()
		}()

		for {
			n, srcAddr, err := udpConn.ReadFromUDP(buf)
			if err != nil {
				return
			}

			payload := make([]byte, n)
			copy(payload, buf[:n])

			// Encode source address + payload and enqueue for server
			encoded := encodeUDPFrameData(srcAddr.IP.String(), srcAddr.Port, payload)
			socksEnqueueOut(connID, "udp_data", encoded)
		}
	}()
}

// socksHandleUDPData sends a UDP datagram to the target address specified in
// the frame data. The response (if any) is captured by the read goroutine
// started in socksHandleUDPAssociate.
func socksHandleUDPData(connID uint64, data []byte) {
	udpRelayMu.Lock()
	uc, ok := udpRelayConns[connID]
	udpRelayMu.Unlock()
	if !ok || len(data) == 0 {
		return
	}

	dstAddr, dstPort, payload, err := decodeUDPFrameData(data)
	if err != nil {
		if Debug {
			fmt.Printf("[socks] UDP data decode error: %v\n", err)
		}
		return
	}

	dstUDPAddr, err := net.ResolveUDPAddr("udp", fmt.Sprintf("%s:%d", dstAddr, dstPort))
	if err != nil {
		if Debug {
			fmt.Printf("[socks] UDP resolve %s:%d failed: %v\n", dstAddr, dstPort, err)
		}
		return
	}

	uc.mu.Lock()
	defer uc.mu.Unlock()
	if uc.closed {
		return
	}

	if _, err := uc.udpConn.WriteTo(payload, dstUDPAddr); err != nil {
		if Debug {
			fmt.Printf("[socks] UDP write to %s:%d failed: %v\n", dstAddr, dstPort, err)
		}
	}
}

// ── UDP Frame Binary Encoding ───────────────────────────────────────────────

// encodeUDPFrameData encodes (addr, port, payload) into a binary blob for
// SocksFrame.Data. Format: addrLen(2) + addr(N) + port(2) + payload.
func encodeUDPFrameData(addr string, port int, payload []byte) []byte {
	addrBytes := []byte(addr)
	out := make([]byte, 2+len(addrBytes)+2+len(payload))
	binary.BigEndian.PutUint16(out[0:2], uint16(len(addrBytes)))
	copy(out[2:], addrBytes)
	binary.BigEndian.PutUint16(out[2+len(addrBytes):], uint16(port))
	copy(out[4+len(addrBytes):], payload)
	return out
}

// decodeUDPFrameData reverses encodeUDPFrameData.
func decodeUDPFrameData(data []byte) (addr string, port int, payload []byte, err error) {
	if len(data) < 4 {
		return "", 0, nil, fmt.Errorf("UDP frame data too short: %d bytes", len(data))
	}
	addrLen := int(binary.BigEndian.Uint16(data[0:2]))
	if len(data) < 2+addrLen+2 {
		return "", 0, nil, fmt.Errorf("UDP frame data truncated: need %d, have %d", 2+addrLen+2, len(data))
	}
	addr = string(data[2 : 2+addrLen])
	port = int(binary.BigEndian.Uint16(data[2+addrLen : 4+addrLen]))
	payload = data[4+addrLen:]
	return
}

func socksEnqueueOut(connID uint64, action string, data []byte) {
	frame := socksFrame{ConnID: connID, Action: action, Data: data}

	// Keep the map lock through the queue lock so teardown cannot delete the
	// connection between lookup and enqueue.
	socksRelayMu.Lock()
	conn, ok := socksRelayConns[connID]

	if ok {
		conn.mu.Lock()
		conn.outbound, _ = appendRetainedTunnelFrame(conn.outbound, frame, socksMaxConnOut)
		conn.mu.Unlock()
		socksRelayMu.Unlock()
		return
	}
	socksRelayMu.Unlock()

	// Check UDP associations for udp_data frames
	if action == "udp_data" {
		udpRelayMu.Lock()
		udpOrphanOut, _ = appendRetainedTunnelFrame(udpOrphanOut, frame, socksOrphanMaxOut)
		udpRelayMu.Unlock()
		return
	}

	// Connection not in map: only control frames can still be useful.
	if action != "close" && action != "connected" && action != "tun_down" {
		recordTunnelDrop(frame)
		return
	}
	socksRelayMu.Lock()
	socksOrphanOut, _ = appendRetainedTunnelFrame(socksOrphanOut, frame, socksOrphanMaxOut)
	socksRelayMu.Unlock()
}

// socksOrphanOut holds control frames for connections not in the map
var socksOrphanOut []socksFrame

// udpOrphanOut holds UDP data frames for UDP associations not tracked via TCP
var udpOrphanOut []socksFrame

func socksCollectOutbound() []socksFrame {
	var frames []socksFrame

	// Collect orphan frames (connected/close for non-tracked conns)
	socksRelayMu.Lock()
	if len(socksOrphanOut) > 0 {
		frames = append(frames, socksOrphanOut...)
		socksOrphanOut = socksOrphanOut[:0]
	}
	socksRelayMu.Unlock()

	// Collect UDP orphan frames (udp_data for UDP associations)
	udpRelayMu.Lock()
	if len(udpOrphanOut) > 0 {
		frames = append(frames, udpOrphanOut...)
		udpOrphanOut = udpOrphanOut[:0]
	}
	udpRelayMu.Unlock()

	// Collect from active connections (direct struct copy, no marshal/unmarshal)
	socksRelayMu.Lock()
	for _, conn := range socksRelayConns {
		conn.mu.Lock()
		if len(conn.outbound) > 0 {
			frames = append(frames, conn.outbound...)
			conn.outbound = conn.outbound[:0]
		}
		// Reaping is deferred until an accepted beacon acknowledges the
		// collected batch, so a failed send can restore the tail frames.
		conn.mu.Unlock()
	}
	socksRelayMu.Unlock()

	return frames
}

func socksRequeueOutbound(frames []socksFrame) {
	socksRelayMu.Lock()
	byConn := make(map[uint64][]socksFrame)
	var orphan, udp []socksFrame
	for _, frame := range frames {
		if frame.Action == "udp_data" {
			udp = append(udp, frame)
			continue
		}
		if socksRelayConns[frame.ConnID] != nil {
			byConn[frame.ConnID] = append(byConn[frame.ConnID], frame)
		} else if frame.Action == "close" || frame.Action == "connected" || frame.Action == "tun_down" {
			orphan = append(orphan, frame)
		} else {
			releaseTunnelBytes(tunnelFrameBytes(frame))
			recordTunnelDrop(frame)
		}
	}
	for connID, failed := range byConn {
		conn := socksRelayConns[connID]
		conn.mu.Lock()
		conn.outbound = prependRetainedTunnelFrames(conn.outbound, failed, socksMaxConnOut)
		conn.mu.Unlock()
	}
	socksOrphanOut = prependRetainedTunnelFrames(socksOrphanOut, orphan, socksOrphanMaxOut)
	socksRelayMu.Unlock()

	if len(udp) > 0 {
		udpRelayMu.Lock()
		udpOrphanOut = prependRetainedTunnelFrames(udpOrphanOut, udp, socksOrphanMaxOut)
		udpRelayMu.Unlock()
	}
}

func socksAcknowledgeOutbound() {
	socksRelayMu.Lock()
	for connID, conn := range socksRelayConns {
		conn.mu.Lock()
		if conn.closed && len(conn.outbound) == 0 {
			delete(socksRelayConns, connID)
		}
		conn.mu.Unlock()
	}
	socksRelayMu.Unlock()
}
