package main

// Tests for the P3 qq_key_extract / qq_decrypt parsers and redaction.

import (
	"encoding/hex"
	"strings"
	"testing"
)

func TestQQKeyExtractParseCommand(t *testing.T) {
	pid, name := parseQQKeyExtractCommand("4321")
	if pid != 4321 || name != "" {
		t.Fatalf("pid parse = %d %q", pid, name)
	}
	pid, name = parseQQKeyExtractCommand("QQNT.exe")
	if pid != 0 || name != "QQNT.exe" {
		t.Fatalf("name parse = %d %q", pid, name)
	}
	pid, name = parseQQKeyExtractCommand("  ")
	if pid != 0 || name != "" {
		t.Fatalf("empty parse = %d %q", pid, name)
	}
}

func TestQQDecryptParseCommand(t *testing.T) {
	key := strings.Repeat("ab", 32)
	opts, err := parseQQDecryptCommand("key:" + key)
	if err != nil || len(opts.Key) != 32 || opts.MaxDBs != 20 || opts.Dir != "" {
		t.Fatalf("parse key = %+v, %v", opts, err)
	}
	opts, err = parseQQDecryptCommand("dir:C:\\QQ\\nt_db|max:5|key:0x" + key)
	if err != nil || opts.MaxDBs != 5 || opts.Dir != `C:\QQ\nt_db` {
		t.Fatalf("parse ordered fields = %+v, %v", opts, err)
	}
	for _, bad := range []string{
		"",
		"key:deadbeef",
		"key:" + strings.Repeat("zz", 32),
		"dir:C:\\x",
		"key:" + key + "|max:0",
		"key:" + key + "|max:51",
		"key:" + key + "|bogus:1",
	} {
		if _, err := parseQQDecryptCommand(bad); err == nil {
			t.Errorf("command %q must be rejected", bad)
		}
	}
}

func TestQQKeyRedactionNeverEmitsFullKey(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	preview := redactKeyPreview(key)
	if preview == hex.EncodeToString(key) {
		t.Fatal("preview leaked the full key")
	}
	if len(preview) != 64 || strings.Trim(preview[4:60], "*") != "" {
		t.Fatalf("preview shape = %q", preview)
	}
	if preview[:4] != "0102" || preview[len(preview)-4:] != "1f20" {
		t.Fatalf("preview endpoints = %q", preview)
	}
}

func TestQQKeyCandidateFilter(t *testing.T) {
	good := make([]byte, 32)
	for i := range good {
		good[i] = byte(i + 0x41)
	}
	if !qqKeyCandidateOK(good) {
		t.Fatal("high-entropy candidate rejected")
	}
	if qqKeyCandidateOK(good[:16]) {
		t.Fatal("short candidate accepted")
	}
	zero := make([]byte, 32)
	if qqKeyCandidateOK(zero) {
		t.Fatal("all-zero candidate accepted")
	}
}
