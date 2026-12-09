package server

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/r0si/sovereign/internal/db"
)

// newBroadcastCapture wires one /ws client with a wide queue so a delivered frame
// can be inspected without racing the reader.
func newBroadcastCapture(t *testing.T, s *Server, tenantID uint) *wsClientConn {
	t.Helper()
	serverSide, _ := newTestWSPair(t)
	client := &wsClientConn{
		conn:          serverSide,
		session:       UserSession{Username: "capture-operator"},
		tenantID:      tenantID,
		canViewAgents: true,
		ch:            make(chan []byte, 8),
		done:          make(chan struct{}),
	}
	if s.wsClients == nil {
		s.wsClients = make(map[*websocket.Conn]*wsClientConn)
	}
	s.wsClients[serverSide] = client
	return client
}

func drainFrames(client *wsClientConn) []map[string]interface{} {
	var out []map[string]interface{}
	for {
		select {
		case raw := <-client.ch:
			var frame map[string]interface{}
			if err := json.Unmarshal(raw, &frame); err == nil {
				out = append(out, frame)
			}
		default:
			return out
		}
	}
}

// TestBeaconDisconnectBroadcastsStaleStatus pins the operator-visible half of a
// transport drop. The handler applied the 60s status cooldown and then called
// broadcastAgentOffline, which applies the SAME cooldown: the second check always
// lost, so the agent was marked stale in the database while every operator socket
// kept showing it online.
func TestBeaconDisconnectBroadcastsStaleStatus(t *testing.T) {
	s := mustTenantServer(t)
	if s.ctx == nil {
		s.ctx = context.Background()
	}
	if err := s.db.Create(&db.Implant{
		ID: "ws-drop", TenantID: 1, Hostname: "h", Status: "online", LastSeen: time.Now(),
	}).Error; err != nil {
		t.Fatalf("seed agent: %v", err)
	}
	client := newBroadcastCapture(t, s, 1)

	s.handleWSBeaconDisconnect("ws-drop")

	frames := drainFrames(client)
	var stale map[string]interface{}
	for _, f := range frames {
		if f["type"] == "agent_offline" && f["agent_id"] == "ws-drop" {
			stale = f
		}
	}
	if stale == nil {
		t.Fatalf("no agent_offline frame reached the operator socket: %v", frames)
	}
	if stale["status"] != "stale" {
		t.Fatalf("status = %v, want stale", stale["status"])
	}

	var stored db.Implant
	if err := s.db.First(&stored, "id = ?", "ws-drop").Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if stored.Status != "stale" {
		t.Fatalf("stored status = %q, want stale", stored.Status)
	}
}

// TestBeaconDisconnectStillRespectsTheCooldown: the cooldown must still apply, or
// a flapping transport would spam every operator socket.
func TestBeaconDisconnectStillRespectsTheCooldown(t *testing.T) {
	s := mustTenantServer(t)
	if s.ctx == nil {
		s.ctx = context.Background()
	}
	if err := s.db.Create(&db.Implant{
		ID: "ws-flap", TenantID: 1, Hostname: "h", Status: "online", LastSeen: time.Now(),
	}).Error; err != nil {
		t.Fatalf("seed agent: %v", err)
	}
	client := newBroadcastCapture(t, s, 1)

	s.handleWSBeaconDisconnect("ws-flap")
	if err := s.db.Model(&db.Implant{}).Where("id = ?", "ws-flap").Update("status", "online").Error; err != nil {
		t.Fatalf("reset status: %v", err)
	}
	drainFrames(client)

	// Second drop inside the cooldown window: no second frame.
	s.handleWSBeaconDisconnect("ws-flap")
	if frames := drainFrames(client); len(frames) != 0 {
		t.Fatalf("a flapping transport spammed the socket: %v", frames)
	}
}
