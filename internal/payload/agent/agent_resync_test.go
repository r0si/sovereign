//go:build linux || windows || darwin

package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"testing"
)

// withResyncState isolates the sequence globals and gives the test a signing
// key, so tryResync can be driven with a correctly MAC'd envelope.
func withResyncState(t *testing.T, startSeq uint64) {
	t.Helper()
	prevKey, prevUUID := agentRegKey, agentUUID
	prevSeq := beaconSeq
	prevFast := inFastMode.Load()
	agentRegKey = []byte("resync-test-registration-key")
	agentUUID = "resync-test-agent"
	beaconSeq = startSeq
	inFastMode.Store(false)
	t.Cleanup(func() {
		agentRegKey, agentUUID = prevKey, prevUUID
		beaconSeq = prevSeq
		inFastMode.Store(prevFast)
	})
}

func signedResyncBody(t *testing.T, lastSeq uint64) []byte {
	t.Helper()
	pub := "server-public-key"
	seq := lastSeq + 100 // the server's own frame seq, not the agent's
	mac := hmac.New(sha256.New, agentRegKey)
	mac.Write([]byte(agentUUID))
	mac.Write([]byte(strconv.FormatUint(seq, 10)))
	mac.Write([]byte(pub))
	body, err := json.Marshal(map[string]any{
		"seq":      seq,
		"ecdh_pub": pub,
		"mac":      base64.StdEncoding.EncodeToString(mac.Sum(nil)),
		"last_seq": lastSeq,
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// TestTryResyncFastForwards is the documented direction: the server is ahead.
func TestTryResyncFastForwards(t *testing.T) {
	withResyncState(t, 10)
	tryResync(signedResyncBody(t, 50))
	if beaconSeq != 51 {
		t.Fatalf("beaconSeq = %d, want 51", beaconSeq)
	}
	if !inFastMode.Load() {
		t.Fatal("a resync should re-beacon immediately")
	}
}

// TestTryResyncRewindsWhenAhead pins the other half: a persisted sequence that
// ran ahead of the server was never corrected, because only an increase was
// applied. Every frame was then rejected as a future sequence, forever.
func TestTryResyncRewindsWhenAhead(t *testing.T) {
	withResyncState(t, 900)
	tryResync(signedResyncBody(t, 50))
	if beaconSeq != 51 {
		t.Fatalf("beaconSeq = %d, want 51 (rewound)", beaconSeq)
	}
}

// TestTryResyncIgnoresUntrustedOrEmpty covers the guards: no last_seq, and a
// MAC that does not verify.
func TestTryResyncIgnoresUntrustedOrEmpty(t *testing.T) {
	withResyncState(t, 7)
	tryResync(signedResyncBody(t, 0))
	if beaconSeq != 7 {
		t.Fatalf("last_seq=0 must not move the counter: %d", beaconSeq)
	}

	body := signedResyncBody(t, 50)
	agentUUID = "someone-else"
	tryResync(body)
	if beaconSeq != 7 {
		t.Fatalf("an unverifiable resync must be ignored: %d", beaconSeq)
	}
}

// TestTryResyncAlreadyInSyncIsQuiet: no write, no fast mode, when the counter
// already equals last_seq+1.
func TestTryResyncAlreadyInSyncIsQuiet(t *testing.T) {
	withResyncState(t, 51)
	tryResync(signedResyncBody(t, 50))
	if beaconSeq != 51 {
		t.Fatalf("beaconSeq = %d, want 51 untouched", beaconSeq)
	}
	if inFastMode.Load() {
		t.Fatal("a no-op resync must not force fast mode")
	}
}
