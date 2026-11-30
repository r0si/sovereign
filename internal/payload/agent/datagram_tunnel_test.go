package main

import (
	"encoding/json"
	"testing"

	"github.com/r0si/sovereign/pkg/protocol"
)

func TestFitDatagramTunnelFramesDropsOversizedSocksWithoutWedging(t *testing.T) {
	for _, action := range []string{"udp_data", "icmp_data"} {
		t.Run(action, func(t *testing.T) {
			req := BeaconRequest{UUID: "agent-a", SocksData: []socksFrame{
				{ConnID: 1, ID: "stable-first", Action: action, Data: []byte("first")},
				{ConnID: 2, ID: "never-fits", Action: action, Data: make([]byte, maxDatagramBeaconPlaintext)},
				{ConnID: 3, ID: "stable-last", Action: action, Data: []byte("last")},
			}}
			remainder, err := fitDatagramTunnelFrames(&req)
			if err != nil {
				t.Fatal(err)
			}
			if len(req.SocksData) != 2 || req.SocksData[0].ID != "stable-first" || req.SocksData[1].ID != "stable-last" {
				t.Fatalf("oversized %s frame wedged later frames: %+v", action, req.SocksData)
			}
			if len(remainder.droppedSocks) != 1 || remainder.droppedSocks[0].ID != "never-fits" || len(remainder.socks) != 0 {
				t.Fatalf("unexpected %s remainder: %+v", action, remainder)
			}
			body, err := json.Marshal(req)
			if err != nil {
				t.Fatal(err)
			}
			if len(body) > maxDatagramBeaconPlaintext {
				t.Fatalf("batch plaintext is %d bytes, limit %d", len(body), maxDatagramBeaconPlaintext)
			}
		})
	}
}

func TestFitDatagramTunnelFramesDropsOversizedRelayedWithoutWedging(t *testing.T) {
	req := BeaconRequest{UUID: "agent-a", RelayedFrames: []protocol.RelayedFrame{
		{AgentID: "child-a", Envelope: []byte("first")},
		{AgentID: "child-b", Envelope: make([]byte, maxDatagramBeaconPlaintext)},
		{AgentID: "child-c", Envelope: []byte("last")},
	}}
	remainder, err := fitDatagramTunnelFrames(&req)
	if err != nil {
		t.Fatal(err)
	}
	if len(req.RelayedFrames) != 2 || req.RelayedFrames[0].AgentID != "child-a" || req.RelayedFrames[1].AgentID != "child-c" {
		t.Fatalf("oversized relayed frame wedged later frames: %+v", req.RelayedFrames)
	}
	if remainder.droppedRelayed != 1 || len(remainder.relayed) != 0 {
		t.Fatalf("unexpected relayed remainder: %+v", remainder)
	}
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > maxDatagramBeaconPlaintext {
		t.Fatalf("batch plaintext is %d bytes, limit %d", len(body), maxDatagramBeaconPlaintext)
	}
}

func TestFitDatagramTunnelFramesRetainsOrderedSuffixWithStableIDs(t *testing.T) {
	payload := make([]byte, 60*1024)
	req := BeaconRequest{UUID: "agent-a", SocksData: []socksFrame{
		{ConnID: 1, ID: "one", Action: "udp_data", Data: payload},
		{ConnID: 2, ID: "two", Action: "udp_data", Data: payload},
		{ConnID: 3, ID: "three", Action: "udp_data", Data: payload},
		{ConnID: 4, ID: "four", Action: "udp_data", Data: payload},
	}}
	remainder, err := fitDatagramTunnelFrames(&req)
	if err != nil {
		t.Fatal(err)
	}
	if len(req.SocksData) == 0 || len(remainder.socks) == 0 || len(req.SocksData)+len(remainder.socks) != 4 {
		t.Fatalf("unexpected prefix/suffix sizes: kept=%d withheld=%d", len(req.SocksData), len(remainder.socks))
	}
	for i, frame := range req.SocksData {
		if frame.ID != []string{"one", "two"}[i] {
			t.Fatalf("included frame %d lost stable ID/order: %+v", i, frame)
		}
	}
	for i, frame := range remainder.socks {
		if frame.ID != []string{"three", "four"}[i] {
			t.Fatalf("withheld frame %d lost stable ID/order: %+v", i, frame)
		}
	}
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > maxDatagramBeaconPlaintext {
		t.Fatalf("batch plaintext is %d bytes, limit %d", len(body), maxDatagramBeaconPlaintext)
	}
}
