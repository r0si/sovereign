package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/r0si/sovereign/internal/crypto"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/testutil"
	"github.com/r0si/sovereign/pkg/encoding"
	"github.com/r0si/sovereign/pkg/protocol"
)

// TestUDPFragmentedBeaconAssembles proves the server does not parse a partial
// FC2I stream: an encrypted beacon spread over several datagrams yields a
// response only when the final part arrives, and that response parses normally.
func TestUDPFragmentedBeaconAssembles(t *testing.T) {
	ginSetTestMode(t)
	database := testutil.SetupTestDB(t)
	crypto.InitLootEncryption(strings.Repeat("22", 32))
	s := initDNSBeaconServer(t, database)
	s.configMu.Lock()
	s.cfg.Server.BeaconKey = "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899"
	s.configMu.Unlock()

	agent := v3TestAgent(t, s, "dddddddd-eeee-4333-8444-ffffffffffff")
	addr := udpTestAddr()

	// Register (small, unfragmented) and establish the session the encrypted
	// frame needs.
	regResp := s.handleUDPBeacon([]byte(agent.registerFrame()), addr)
	if len(regResp) == 0 {
		t.Fatal("registration produced no response")
	}
	var reg struct {
		Seq     uint64 `json:"seq"`
		RegOK   bool   `json:"reg_ok"`
		ECDHPub string `json:"ecdh_pub"`
		Mac     string `json:"mac"`
	}
	if err := encoding.Unmarshal(regResp, &reg); err != nil || !reg.RegOK {
		t.Fatalf("register response = %q err=%v", regResp, err)
	}
	if err := agent.establishFromServerKey(reg.ECDHPub); err != nil {
		t.Fatalf("establish session: %v", err)
	}

	if err := database.Create(&db.Task{ID: 1, AgentID: agent.uuid, Type: "shell", Command: "fragmented", Status: "running"}).Error; err != nil {
		t.Fatal(err)
	}

	// A large encrypted beacon exceeds one datagram.
	inner, _ := json.Marshal(map[string]interface{}{
		"uuid": agent.uuid,
		"pv":   2,
		"info": map[string]string{"hostname": "UDP-FRAG", "username": "u", "ip": "10.0.0.8"},
		"results": []map[string]interface{}{
			{"task_id": 1, "type": "shell", "output": strings.Repeat("fragmented-result ", 200)},
		},
	})
	frame := []byte(agent.encryptedFrame(inner))
	if len(frame) == 0 {
		t.Fatal("encrypted frame missing")
	}
	frags := protocol.DatagramFragSplit(frame)
	if len(frags) < 2 {
		t.Fatalf("encrypted frame of %d bytes must exceed one datagram", len(frame))
	}

	// Reverse arrival order; a partial set must never reach the beacon parser.
	for i := len(frags) - 1; i > 0; i-- {
		if resp := s.handleUDPBeacon(frags[i], addr); len(resp) != 0 {
			t.Fatalf("partial fragment %d produced a response", i)
		}
	}
	resp := s.handleUDPBeacon(frags[0], addr)
	if len(resp) == 0 {
		t.Fatal("complete fragmented beacon produced no response")
	}
	var encResp struct {
		CipherB64 string `json:"c"`
	}
	if err := encoding.Unmarshal(resp, &encResp); err != nil || encResp.CipherB64 == "" {
		t.Fatalf("fragmented beacon response = %q err=%v", resp, err)
	}

	var count int64
	database.Model(&db.Implant{}).Where("id = ?", agent.uuid).Count(&count)
	if count != 1 {
		t.Fatalf("fragmented beacon implanted %d rows, want 1", count)
	}

	// The return path splits a large response into datagram-sized parts.
	parts := protocol.DatagramFragSplit([]byte(strings.Repeat("R", protocol.DatagramFragMaxPayload*3+17)))
	if len(parts) != 4 {
		t.Fatalf("return path split into %d parts, want 4", len(parts))
	}
}

func TestWriteDatagramResponseRejectsUnassemblableBody(t *testing.T) {
	err := writeDatagramResponse(nil, make([]byte, 256*1024+1), nil)
	if err == nil || !strings.Contains(err.Error(), "exceeds datagram assembly limit") {
		t.Fatalf("oversized response error = %v", err)
	}
}
