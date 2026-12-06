//go:build linux || windows || darwin
// +build linux windows darwin

package main

import (
	"crypto/aes"
	"crypto/hmac"
	"crypto/sha1" // #nosec G505 -- SQLCipher 3's page HMAC is HMAC-SHA1 by protocol; not used for our key material.
	"crypto/subtle"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/crypto/pbkdf2"
)

// SQLCipher 3 format, which WeChat 3.9 uses for every chat/contact database: a
// 16-byte random salt, AES-256-CBC pages with a 48-byte reserved tail, and an
// HMAC over each page. The first page's MAC is keyed from the salt, so a
// candidate key can be verified without decrypting anything.
//
// Only the key acquisition is Windows-specific (it lives in the live client's
// memory); the format work here is portable so it can be unit-tested anywhere.
const (
	sqlSaltLen    = 16
	sqlPageSize   = 4096
	sqlReserveLen = 48
	sqlKDFIter    = 64000
	sqlMacKDFIter = 2
	sqlKeyLen     = 32
	// SQLCipher 3 signs with HMAC-SHA1 (20 bytes) and leaves 12 trailing bytes
	// unused, so the MAC occupies the last 32 bytes of each page.
)

// sqlcipherKeys derives the page-encryption key and the HMAC key for one
// database from its salt, mirroring SQLCipher 3's KDF.
func sqlcipherKeys(master, salt []byte) (encKey, macKey []byte) {
	macSalt := make([]byte, len(salt))
	for i := range salt {
		macSalt[i] = salt[i] ^ 0x3A
	}
	encKey = pbkdf2.Key(master, salt, sqlKDFIter, sqlKeyLen, sha1.New)
	macKey = pbkdf2.Key(encKey, macSalt, sqlMacKDFIter, sqlKeyLen, sha1.New)
	return encKey, macKey
}

// weChatKeyVerifies reports whether key opens this database. A wrong key
// produces garbage pages that SQLite reports as "file is not a database" far
// from the real cause, so the check happens before any decryption.
func weChatKeyVerifies(key []byte, dbPath string) bool {
	first := make([]byte, sqlPageSize)
	f, err := os.Open(dbPath)
	if err != nil {
		return false
	}
	defer f.Close()
	if n, err := f.Read(first); err != nil || n < sqlPageSize {
		return false
	}
	_, macKey := sqlcipherKeys(key, first[:sqlSaltLen])
	mac := hmac.New(sha1.New, macKey)
	mac.Write(first[sqlSaltLen : sqlPageSize-32])
	mac.Write([]byte{1, 0, 0, 0})
	return subtle.ConstantTimeCompare(mac.Sum(nil), first[sqlPageSize-32:sqlPageSize-12]) == 1
}

// weChatDecryptDatabase rewrites a SQLCipher file as plain SQLite bytes. Page
// bodies are AES-256-CBC decrypted with the IV stored at the start of each
// page's reserved tail; the reserved bytes themselves travel unchanged.
func weChatDecryptDatabase(key []byte, srcPath, dstPath string) error {
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		return err
	}
	if len(raw) < sqlPageSize {
		return fmt.Errorf("truncated database")
	}
	encKey, _ := sqlcipherKeys(key, raw[:sqlSaltLen])
	block, err := aes.NewCipher(encKey)
	if err != nil {
		return err
	}

	out := make([]byte, 0, len(raw))
	out = append(out, []byte("SQLite format 3\x00")...)
	for off := 0; off < len(raw); off += sqlPageSize {
		end := off + sqlPageSize
		if end > len(raw) {
			end = len(raw)
		}
		page := raw[off:end]
		start := 0
		if off == 0 {
			start = sqlSaltLen // the salt is replaced by the SQLite header
		}
		if len(page) < start+sqlReserveLen {
			break
		}
		body := page[start : len(page)-sqlReserveLen]
		if len(body) < aes.BlockSize || len(body)%aes.BlockSize != 0 {
			// A truncated tail page cannot be decrypted as a whole block; keep
			// it verbatim instead of emitting half-decrypted data.
			out = append(out, page...)
			break
		}
		reserved := page[len(page)-sqlReserveLen:]
		plain := make([]byte, len(body))
		cbcDecrypt(block, plain, body, reserved[:aes.BlockSize])
		out = append(out, plain...)
		out = append(out, reserved...)
	}

	tmp := dstPath + ".tmp"
	if err := os.WriteFile(tmp, out, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, dstPath)
}

// cbcDecrypt decrypts src into dst with CBC: every plaintext block is the AES
// inverse of its ciphertext block XORed with the previous ciphertext block (or
// with the IV for the first one).
func cbcDecrypt(block interface {
	BlockSize() int
	Decrypt(dst, src []byte)
}, dst, src, iv []byte) {
	bs := block.BlockSize()
	prev := make([]byte, bs)
	copy(prev, iv)
	for i := 0; i+bs <= len(src) && i+bs <= len(dst); i += bs {
		block.Decrypt(dst[i:i+bs], src[i:i+bs])
		for j := 0; j < bs; j++ {
			dst[i+j] ^= prev[j]
		}
		copy(prev, src[i:i+bs])
	}
}

// weChatCacheDir holds the plaintext copies produced from encrypted databases.
// They are real chat history, so the caller deletes the directory as soon as the
// collection task finishes.
func weChatCacheDir() string {
	return filepath.Join(os.TempDir(), "fc2-wx")
}
