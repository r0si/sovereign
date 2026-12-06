//go:build linux || windows || darwin
// +build linux windows darwin

package main

import (
	"crypto/aes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"os"
	"path/filepath"
	"testing"
)

// sqlcipherFixture builds a SQLCipher 3 file by hand, so the format work can be
// tested without a WeChat install. Layout per page: [salt on page 0] body
// reserved, where the reserved tail's first 16 bytes are the CBC IV and the last
// 32 bytes hold an HMAC over "body + padding" (HMAC-SHA1, 12 bytes unused).
// sqliteHeader is what a decrypted database must start with.
const sqliteHeader = "SQLite format 3\x00"

type sqlcipherFixture struct {
	path  string
	plain [][]byte
}

func makeSQLCipherFixture(t *testing.T, key []byte, pages int) sqlcipherFixture {
	t.Helper()
	salt := make([]byte, sqlSaltLen)
	if _, err := rand.Read(salt); err != nil {
		t.Fatal(err)
	}
	encKey, macKey := sqlcipherKeys(key, salt)
	block, err := aes.NewCipher(encKey)
	if err != nil {
		t.Fatal(err)
	}

	var out []byte
	var plainPages [][]byte
	for p := 0; p < pages; p++ {
		bodyLen := sqlPageSize - sqlReserveLen
		if p == 0 {
			bodyLen -= sqlSaltLen // the salt occupies the head of page 0
		}
		body := make([]byte, bodyLen)
		if _, err := rand.Read(body); err != nil {
			t.Fatal(err)
		}
		plainPages = append(plainPages, body)

		reserved := make([]byte, sqlReserveLen)
		if _, err := rand.Read(reserved[:aes.BlockSize]); err != nil {
			t.Fatal(err)
		}
		iv := reserved[:aes.BlockSize]
		ct := cbcEncryptForTest(block, body, iv)

		page := make([]byte, 0, sqlPageSize)
		if p == 0 {
			page = append(page, salt...)
		}
		page = append(page, ct...)
		page = append(page, reserved...)
		if len(page) != sqlPageSize {
			t.Fatalf("page %d built %d bytes, want %d", p, len(page), sqlPageSize)
		}

		// The MAC covers the page body plus a 4-byte page number, and is stored
		// in the last 32 bytes of the page (20-byte digest + 12 unused).
		bodyStart := 0
		if p == 0 {
			bodyStart = sqlSaltLen
		}
		mac := hmac.New(sha1.New, macKey)
		mac.Write(page[bodyStart : sqlPageSize-32])
		mac.Write([]byte{1, 0, 0, 0})
		copy(page[sqlPageSize-32:sqlPageSize-12], mac.Sum(nil))
		out = append(out, page...)
	}

	fixture := sqlcipherFixture{path: filepath.Join(t.TempDir(), "fixture.db"), plain: plainPages}
	if err := os.WriteFile(fixture.path, out, 0o600); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func cbcEncryptForTest(block interface {
	BlockSize() int
	Encrypt(dst, src []byte)
}, src, iv []byte) []byte {
	bs := block.BlockSize()
	ct := make([]byte, len(src))
	prev := append([]byte{}, iv...)
	tmp := make([]byte, bs)
	for i := 0; i < len(src); i += bs {
		for j := 0; j < bs; j++ {
			tmp[j] = src[i+j] ^ prev[j]
		}
		block.Encrypt(ct[i:i+bs], tmp)
		copy(prev, ct[i:i+bs])
	}
	return ct
}

func TestSQLCipherKeyVerification(t *testing.T) {
	key := make([]byte, sqlKeyLen)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	fixture := makeSQLCipherFixture(t, key, 2)

	if !weChatKeyVerifies(key, fixture.path) {
		t.Fatal("the correct key must verify the fixture")
	}
	if weChatKeyVerifies(make([]byte, sqlKeyLen), fixture.path) {
		t.Fatal("a wrong key must not verify")
	}
}

func TestSQLCipherDecryptRestoresPages(t *testing.T) {
	key := make([]byte, sqlKeyLen)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	fixture := makeSQLCipherFixture(t, key, 3)

	dst := filepath.Join(t.TempDir(), "plain.db")
	if err := weChatDecryptDatabase(key, fixture.path, dst); err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(got[:16]) != sqliteHeader {
		t.Fatalf("header = %q", got[:16])
	}
	if len(got) != 16+3*sqlPageSize-sqlSaltLen {
		t.Fatalf("decrypted size = %d", len(got))
	}

	// Page 0 carries the header, so its body starts after it in the output.
	offset := 16
	for p, want := range fixture.plain {
		bodyLen := len(want)
		gotBody := got[offset : offset+bodyLen]
		if string(gotBody) != string(want) {
			t.Fatalf("page %d body mismatch", p)
		}
		offset += bodyLen + sqlReserveLen
	}
}
