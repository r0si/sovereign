//go:build linux || windows || darwin
// +build linux windows darwin

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The report is what the UI shows, so its shape is a contract: a successful
// decrypt names the count and the client build, a failed one names the reason,
// and shards the key did not open stay listed.
func TestWeChatDecryptReportShapes(t *testing.T) {
	t.Run("nothing encrypted", func(t *testing.T) {
		if got := wechatDecryptReport(wechatDecrypted{}, nil, 0); got != "" {
			t.Fatalf("want no report, got %q", got)
		}
	})

	t.Run("all decrypted", func(t *testing.T) {
		d := wechatDecrypted{version: "3.9.12.51", paths: map[string]string{"a": "b", "c": "d"}}
		got := wechatDecryptReport(d, nil, 2)
		want := "# decrypted_dbs=2 of 2 (WeChat 3.9.12.51)\n"
		if got != want {
			t.Fatalf("got %q want %q", got, want)
		}
		if n := len(wechatEncryptedRemaining([]string{"a", "c"}, d)); n != 0 {
			t.Fatalf("leftover shards = %d, want 0", n)
		}
	})

	t.Run("partial decrypt", func(t *testing.T) {
		d := wechatDecrypted{version: "3.9.12.51", paths: map[string]string{"a": "b"}, skipped: []string{"x.db"}}
		remaining := wechatEncryptedRemaining([]string{"a", "x.db"}, d)
		if len(remaining) != 1 || remaining[0] != "x.db" {
			t.Fatalf("remaining = %v", remaining)
		}
		got := wechatDecryptReport(d, remaining, 2)
		want := "# decrypted_dbs=1 of 2 (WeChat 3.9.12.51)\n# encrypted_dbs=1\n# encrypted: x.db\n"
		if got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	})

	t.Run("no key at all", func(t *testing.T) {
		d := wechatDecrypted{reason: "WeChat.exe is not running"}
		remaining := wechatEncryptedRemaining([]string{"/m/ChatMsg.db"}, d)
		if len(remaining) != 1 || remaining[0] != "ChatMsg.db" {
			t.Fatalf("remaining = %v", remaining)
		}
		got := wechatDecryptReport(d, remaining, 1)
		want := "# decrypt_error: WeChat.exe is not running\n# encrypted_dbs=1\n# encrypted: ChatMsg.db\n"
		if got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	})
}

// A decrypted copy must not collide across accounts: WeChat reuses one file name
// (ChatMsg.db) in every account's Msg directory.
func TestWeChatCacheNameIsAccountScoped(t *testing.T) {
	a := wechatCacheName(filepath.Join("WeChat Files", "wxid_a", "Msg", "ChatMsg.db"))
	b := wechatCacheName(filepath.Join("WeChat Files", "wxid_b", "Msg", "ChatMsg.db"))
	if a == b {
		t.Fatalf("two accounts share a cache name: %q", a)
	}
	if filepath.Base(a) != "wxid_a_ChatMsg.db" {
		t.Fatalf("name = %q", filepath.Base(a))
	}
}

// Cleanup must remove the plaintext copies: they are chat history.
func TestWeChatDecryptedCleanupRemovesCopies(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "wxid_a_ChatMsg.db")
	if err := os.WriteFile(file, []byte("plaintext"), 0o600); err != nil {
		t.Fatal(err)
	}
	wechatDecrypted{dir: dir}.cleanup()
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("cleanup left %s behind", file)
	}
}
