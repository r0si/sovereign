package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTunnelReliabilityMACAuthentication(t *testing.T) {
	key := []byte("registration-key")
	const agentID = "agent-a"
	const capability = TunnelReliabilityFrameIDV1
	mac := TunnelReliabilityMAC(key, agentID, capability)
	if mac == "" || !VerifyTunnelReliabilityMAC(key, agentID, capability, mac) {
		t.Fatal("valid capability MAC was rejected")
	}
	if VerifyTunnelReliabilityMAC(nil, agentID, capability, mac) ||
		VerifyTunnelReliabilityMAC(key, agentID, capability, "") ||
		VerifyTunnelReliabilityMAC(key, "agent-b", capability, mac) ||
		VerifyTunnelReliabilityMAC(key, agentID, "frame-id-v2", mac) ||
		VerifyTunnelReliabilityMAC([]byte("wrong-key"), agentID, capability, mac) {
		t.Fatal("missing or tampered capability MAC was accepted")
	}
	replacement := "0"
	if mac[len(mac)-1] == '0' {
		replacement = "1"
	}
	tampered := mac[:len(mac)-1] + replacement
	if VerifyTunnelReliabilityMAC(key, agentID, capability, tampered) {
		t.Fatal("tampered capability MAC was accepted")
	}
}

func TestTunnelReliabilityFieldsRemainOptional(t *testing.T) {
	req := BeaconRequest{UUID: "agent-a"}
	encoded, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "tunnel_reliability") || strings.Contains(string(encoded), "socks_ack_ids") {
		t.Fatalf("empty optional fields leaked onto wire: %s", encoded)
	}
	resp := BeaconResponse{Tasks: []Task{}}
	encoded, err = json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "tunnel_reliability") {
		t.Fatalf("empty response capability leaked onto wire: %s", encoded)
	}
}
