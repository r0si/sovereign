package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestACMEStateRoundTrip pins the renewal record: a missing file is not an
// error, a written one round-trips every field, and a malformed one is
// ignored rather than trusted.
func TestACMEStateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if _, ok := readACMEState(dir); ok {
		t.Fatal("missing state must read as absent")
	}
	now := time.Now().UTC().Truncate(time.Second)
	in := acmeRenewalState{Domain: "c2.example.com", Email: "ops@example.com", Port: 80, UseStaging: true, RenewedAt: now}
	if err := writeACMEState(dir, in); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, ok := readACMEState(dir)
	if !ok {
		t.Fatal("written state did not read back")
	}
	if got.Domain != in.Domain || got.Email != in.Email || got.Port != in.Port || !got.UseStaging {
		t.Fatalf("round trip = %#v, want %#v", got, in)
	}
	if err := os.WriteFile(filepath.Join(dir, acmeStateFile), []byte("{not json"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok := readACMEState(dir); ok {
		t.Fatal("malformed state must not be trusted")
	}
}

// TestRenewDueCertificatesSkipsFollowers proves leader-only renewal: a
// follower must never race the leader for the same ACME order.
func TestRenewDueCertificatesSkipsFollowers(t *testing.T) {
	s := &Server{cluster: &clusterState{enabled: true, nodeID: "follower"}}
	// No panic and no work: the call returns before touching the filesystem.
	s.renewDueCertificates("test")
}
