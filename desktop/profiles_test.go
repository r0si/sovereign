package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type xorProtector struct {
	failDecrypt bool
}

func (x xorProtector) Protect(in []byte) ([]byte, error) {
	out := make([]byte, len(in))
	for i, b := range in {
		out[i] = b ^ 0x5A
	}
	return out, nil
}

func (x xorProtector) Unprotect(in []byte) ([]byte, error) {
	if x.failDecrypt {
		return nil, errors.New("dpapi key mismatch")
	}
	return x.Protect(in)
}

func TestProfileStore_CRUDAndRememberPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	store, err := NewProfileStore(path, xorProtector{})
	if err != nil {
		t.Fatalf("NewProfileStore: %v", err)
	}

	saved, err := store.Upsert(ServerProfile{
		Name:             "VPS-1",
		URL:              "https://10.0.0.5:8000/",
		TLSMode:          TLSModePin,
		CertFingerprint:  strings.Repeat("ab", 32),
		RememberPassword: true,
	}, "s3cr3t!")
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if saved.URL != "https://10.0.0.5:8000" {
		t.Fatalf("expected trimmed URL, got %q", saved.URL)
	}
	if saved.EncryptedPassword == "" {
		t.Fatal("expected encrypted password to be populated")
	}
	rawDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(rawDisk), "s3cr3t!") {
		t.Fatal("plaintext password leaked to profiles.json")
	}

	pw, decErr, err := store.ResolvePassword(saved.ID)
	if err != nil || decErr || pw != "s3cr3t!" {
		t.Fatalf("ResolvePassword = (%q, %v, %v), want (s3cr3t!, false, nil)", pw, decErr, err)
	}

	// Turning off RememberPassword must drop stored ciphertext.
	saved.RememberPassword = false
	updated, err := store.Upsert(saved, "")
	if err != nil {
		t.Fatalf("Upsert disable remember: %v", err)
	}
	if updated.EncryptedPassword != "" {
		t.Fatalf("expected empty ciphertext when rememberPassword=false, got %q", updated.EncryptedPassword)
	}
}

func TestProfileStore_CorruptCiphertextDegradesGracefully(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	store, err := NewProfileStore(path, xorProtector{})
	if err != nil {
		t.Fatalf("NewProfileStore: %v", err)
	}
	saved, err := store.Upsert(ServerProfile{
		Name:             "VPS-2",
		URL:              "https://10.0.0.6:8000",
		TLSMode:          TLSModeSystem,
		RememberPassword: true,
	}, "hunter2")
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}

	// Reload with a protector that fails decryption (simulating cross-user copy).
	store2, err := NewProfileStore(path, xorProtector{failDecrypt: true})
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	pw, decErr, err := store2.ResolvePassword(saved.ID)
	if err != nil {
		t.Fatalf("expected nil err on decrypt degradation, got %v", err)
	}
	if !decErr || pw != "" {
		t.Fatalf("expected (\"\", true), got (%q, %v)", pw, decErr)
	}
}

func TestProfileStore_BlankNameIsOptional(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	store, err := NewProfileStore(path, xorProtector{})
	if err != nil {
		t.Fatalf("NewProfileStore: %v", err)
	}

	saved, err := store.Upsert(ServerProfile{
		URL:     "https://10.0.0.5:8443/",
		TLSMode: TLSModePin,
	}, "")
	if err != nil {
		t.Fatalf("Upsert blank name: %v", err)
	}
	if saved.Name != "10.0.0.5:8443" {
		t.Fatalf("derived profile name = %q, want %q", saved.Name, "10.0.0.5:8443")
	}

	// Editing an existing entry with a blank name keeps its current name.
	saved.Name = ""
	updated, err := store.Upsert(saved, "")
	if err != nil {
		t.Fatalf("Upsert edit blank name: %v", err)
	}
	if updated.Name != "10.0.0.5:8443" {
		t.Fatalf("edit blank name = %q, want preserved %q", updated.Name, "10.0.0.5:8443")
	}
}
