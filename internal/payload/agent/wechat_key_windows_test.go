//go:build windows

package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	_ "modernc.org/sqlite"
)

// These tests exercise the SQLCipher round trip against a real client when one is
// running, and stay silent otherwise: the key exists only in the live process, so
// CI has nothing to read.
func TestWeChatLiveKeyDecryptsHistory(t *testing.T) {
	key, live, err := extractWeChatKey()
	if err != nil {
		t.Skipf("no live WeChat key: %v", err)
	}
	if len(key) != sqlKeyLen {
		t.Fatalf("key length = %d", len(key))
	}
	t.Logf("WeChat %s key %x", live.version, key[:4])

	files, _ := wechatDBFiles()
	var candidate string
	for _, f := range files {
		if filepath.Base(f) == "MicroMsg.db" {
			candidate = f
			break
		}
	}
	if candidate == "" {
		t.Skip("no MicroMsg.db on this host")
	}
	if !weChatKeyVerifies(key, candidate) {
		t.Fatalf("the live key does not verify %s", candidate)
	}

	dst := filepath.Join(t.TempDir(), "MicroMsg.db")
	if err := weChatDecryptDatabase(key, candidate, dst); err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw[:16]) != "SQLite format 3\x00" {
		t.Fatalf("decrypted header = %q", raw[:16])
	}

	db, err := sql.Open("sqlite", dst)
	if err != nil {
		t.Fatalf("open decrypted: %v", err)
	}
	defer db.Close()
	var tables int
	if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table'").Scan(&tables); err != nil {
		t.Fatalf("query decrypted: %v", err)
	}
	if tables == 0 {
		t.Fatal("decrypted database has no tables")
	}
	t.Logf("decrypted %s (%d bytes, %d tables)", filepath.Base(candidate), len(raw), tables)
}

// A wrong key must be rejected before any file is produced.
func TestWeChatKeyVerificationRejectsWrongKey(t *testing.T) {
	files, _ := wechatDBFiles()
	var candidate string
	for _, f := range files {
		if !wechatIsPlainSQLite(f) {
			candidate = f
			break
		}
	}
	if candidate == "" {
		t.Skip("no encrypted database on this host")
	}
	wrong := make([]byte, sqlKeyLen)
	if weChatKeyVerifies(wrong, candidate) {
		t.Fatal("a zero key verified a real database")
	}
}

// TestPeFileVersionMatchesWindowsResource pins the DWORD packing: reading the
// four 16-bit words in byte order yields minor first and turned 3.9.12.51 into
// "9.3.51.12", which silently missed every key offset.
func TestPeFileVersionMatchesWindowsResource(t *testing.T) {
	const dll = `C:\Program Files\Tencent\WeChat\[3.9.12.51]\WeChatWin.dll`
	if _, statErr := os.Stat(dll); statErr != nil {
		t.Skip("WeChat is not installed on this host")
	}
	// The Win32 API takes a NUL-terminated wide string; a pointer to one is the
	// same memory layout peFileVersion expects.
	path, err := syscall.UTF16FromString(dll)
	if err != nil {
		t.Skip("bad path")
	}
	got := peFileVersion(path)
	if got != "3.9.12.51" {
		t.Fatalf("peFileVersion = %q, want 3.9.12.51", got)
	}
}
