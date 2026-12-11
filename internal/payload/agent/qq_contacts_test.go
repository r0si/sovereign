//go:build linux || windows || darwin
// +build linux windows darwin

package main

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// qqTestDB builds a SQLite file with the given schema and returns its path.
func qqTestDB(t *testing.T, name string, stmts ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open %s: %v", name, err)
	}
	defer db.Close()
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	return path
}

// The NTQQ address book lives in a buddy_list-shaped table; the collector
// recognises it by COLUMN shape, so a renamed table with a uin column still works
// and a table without one is ignored instead of producing junk rows.
func TestQQReadDBContactsFindsAddressBookTables(t *testing.T) {
	path := qqTestDB(t, "profile_info.db",
		`CREATE TABLE buddy_list (uin INTEGER, nick TEXT, remark TEXT, alias TEXT)`,
		`INSERT INTO buddy_list VALUES (10001, 'Alice', 'work', 'alice')`,
		`INSERT INTO buddy_list VALUES (10002, 'Bob', '', '')`,
		// A local rowid, not a QQ number: must be dropped.
		`INSERT INTO buddy_list VALUES (NULL, 'no-number', '', '')`,
		`CREATE TABLE group_list (groupCode TEXT, groupName TEXT, memo TEXT)`,
		`INSERT INTO group_list VALUES ('20001', 'Team', 'ops')`,
		// Message shards carry the same words but are not an address book.
		`CREATE TABLE group_msg (uin INTEGER, content TEXT)`,
		`INSERT INTO group_msg VALUES (30001, 'chat')`,
	)
	contacts := qqReadDBContacts(path)
	byUIN := map[string]qqContact{}
	for _, c := range contacts {
		byUIN[c.UIN] = c
	}
	if len(contacts) != 3 {
		t.Fatalf("contacts = %+v, want 2 friends and 1 group", contacts)
	}
	if got := byUIN["10001"]; got.Nickname != "Alice" || got.Remark != "work" || got.Alias != "alice" || got.Kind != "friend" {
		t.Fatalf("friend row mapped wrong: %+v", got)
	}
	if got := byUIN["20001"]; got.Nickname != "Team" || got.Remark != "ops" || got.Kind != "group" {
		t.Fatalf("group row mapped wrong: %+v", got)
	}
	if _, leaked := byUIN["30001"]; leaked {
		t.Fatal("a message shard was read as a contact table")
	}
}

// A table whose name looks like a contact list but has no QQ-number column must be
// skipped rather than emitted with empty numbers.
func TestQQTableContactsRequiresANumberColumn(t *testing.T) {
	path := qqTestDB(t, "empty.db",
		`CREATE TABLE contact_meta (label TEXT, value TEXT)`,
		`INSERT INTO contact_meta VALUES ('version', '9.9')`,
	)
	if got := qqReadDBContacts(path); len(got) != 0 {
		t.Fatalf("contacts = %+v, want none", got)
	}
}

// Containers are expanded into account databases: only numeric account dirs count,
// and the NTQQ layout is picked up alongside the legacy one.
func TestQQAccountDBsExpandsAccounts(t *testing.T) {
	root := t.TempDir()
	ntDB := filepath.Join(root, "10001", "nt_qq", "nt_db")
	if err := os.MkdirAll(ntDB, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ntDB, "profile_info.db"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(root, "10002")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "Msg3.0.db"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A non-account directory (client-wide cache) must not contribute files.
	if err := os.MkdirAll(filepath.Join(root, "cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "cache", "junk.db"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	files := qqAccountDBs([]string{root})
	if len(files) != 2 {
		t.Fatalf("files = %v, want the NTQQ and legacy databases only", files)
	}
	joined := strings.Join(files, "|")
	if !strings.Contains(joined, "profile_info.db") || !strings.Contains(joined, "Msg3.0.db") {
		t.Fatalf("missing layouts: %v", files)
	}
	if strings.Contains(joined, "junk.db") {
		t.Fatalf("a non-account directory contributed a database: %v", files)
	}
}

// An encrypted (non-SQLite) database is reported, never silently dropped: "no
// contacts" and "could not read" are different answers for an operator.
func TestExportQQContactsReportsEncryptedDatabases(t *testing.T) {
	root := t.TempDir()
	account := filepath.Join(root, "10001")
	if err := os.MkdirAll(filepath.Join(account, "nt_qq", "nt_db"), 0o755); err != nil {
		t.Fatal(err)
	}
	// SQLCipher salt, not the SQLite magic.
	if err := os.WriteFile(filepath.Join(account, "nt_qq", "nt_db", "profile_info.db"), []byte("not-a-sqlite-header"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("USERPROFILE", "")
	t.Setenv("APPDATA", "")
	// qqContainers also walks C:\Users; point the collector at the fixture by
	// exercising the pieces it composes instead of the whole environment scan.
	files := qqAccountDBs([]string{root})
	if len(files) != 1 {
		t.Fatalf("fixture databases = %v", files)
	}
	if qqIsPlainSQLite(files[0]) {
		t.Fatal("a non-SQLite file was read as plaintext")
	}
}

func TestQQContactTableNameSkipsMessageShards(t *testing.T) {
	cases := map[string]string{
		"buddy_list":        "friend",
		"FriendList":        "friend",
		"group_list":        "group",
		"profile_info_v6":   "friend",
		"group_msg":         "",
		"message":           "",
		"recent_contact_10": "friend",
	}
	for table, want := range cases {
		got, ok := qqContactTableName(table)
		if want == "" {
			if ok {
				t.Fatalf("%s was treated as a contact table (%s)", table, got)
			}
			continue
		}
		if !ok || got != want {
			t.Fatalf("qqContactTableName(%s) = %q,%v want %q", table, got, ok, want)
		}
	}
}

// The NTQQ container must be recognised by its own prologue, not by "is it a SQLite
// file": the whole point is that the QQ client's databases are neither plain SQLite
// nor anonymous ciphertext, and the header publishes their parameters.
func TestQQContainerInfoReadsNTQQHeader(t *testing.T) {
	head := make([]byte, 512)
	copy(head, "SQLite header 3\x00")
	copy(head[32:], "QQ_NT DB")
	copy(head[0xb0:], "\x1a\x071.1.0.1\x22\x09HMAC_SHA1")
	path := filepath.Join(t.TempDir(), "profile_info.db")
	if err := os.WriteFile(path, append(head, bytes.Repeat([]byte{0x5a}, 512)...), 0o600); err != nil {
		t.Fatal(err)
	}
	kind, version, hmac := qqContainerInfo(path)
	if kind != qqContainerNTQQ {
		t.Fatalf("kind = %q, want %q", kind, qqContainerNTQQ)
	}
	if version != "1.1.0.1" {
		t.Fatalf("version = %q, want 1.1.0.1", version)
	}
	if hmac != "HMAC_SHA1" {
		t.Fatalf("hmac = %q, want HMAC_SHA1", hmac)
	}
}

// A real SQLite file stays readable, and an unrelated file is not mislabelled.
func TestQQContainerInfoClassifiesFiles(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain.db")
	db, err := sql.Open("sqlite", plain)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE buddy_list (uin INTEGER)`); err != nil {
		t.Fatalf("schema: %v", err)
	}
	db.Close()
	if kind, _, _ := qqContainerInfo(plain); kind != qqContainerPlain {
		t.Fatalf("plain kind = %q, want %q", kind, qqContainerPlain)
	}

	noise := filepath.Join(dir, "noise.db")
	if err := os.WriteFile(noise, []byte("not a database at all"), 0o600); err != nil {
		t.Fatal(err)
	}
	if kind, _, _ := qqContainerInfo(noise); kind != qqContainerOther {
		t.Fatalf("noise kind = %q, want %q", kind, qqContainerOther)
	}
}

// The envelope must name the container and the key situation, so an operator reads
// "sign in to QQ" instead of "no contacts".
func TestExportQQContactsReportsNTQQContainer(t *testing.T) {
	root := t.TempDir()
	ntDB := filepath.Join(root, "10001", "nt_qq", "nt_db")
	if err := os.MkdirAll(ntDB, 0o755); err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 512)
	copy(head, "SQLite header 3\x00")
	copy(head[32:], "QQ_NT DB")
	copy(head[0xb0:], "\x1a\x070.9.9.9\x22\x09HMAC_SHA512")
	blob := append(head, bytes.Repeat([]byte{0x11}, 512)...)
	if err := os.WriteFile(filepath.Join(ntDB, "profile_info.db"), blob, 0o600); err != nil {
		t.Fatal(err)
	}

	out := exportQQContactsFrom([]string{root})
	for _, want := range []string{
		"# ntqq: 1 database(s) in the QQ_NT container v0.9.9.9 (HMAC_SHA512)",
		"# encrypted: profile_info.db",
		"# total_contacts=0",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "# key_source:") {
		t.Fatalf("output must state where the key comes from:\n%s", out)
	}
}

// The same file reached through two container paths (OneDrive Known Folder Move makes
// Documents and OneDrive\Documents one directory) must be collected once: the console
// reported "42 databases" for 21 files before this.
func TestQQAccountDBsDeduplicatesThroughResolvedPaths(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "Documents", "1835477566", "nt_qq", "nt_db")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(real, "profile_info.db")
	if err := os.WriteFile(db, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A second container path that points at the SAME file, which is what a per-user
	// scan produces when OneDrive redirects Documents.
	mirror := filepath.Join(root, "OneDrive", "Documents", "1835477566", "nt_qq", "nt_db")
	if err := os.MkdirAll(filepath.Dir(mirror), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, mirror); err != nil {
		// Symlinks need a privilege this account may not hold; the resolution path is
		// still covered by the exact-path case below.
		t.Logf("symlink unavailable, falling back: %v", err)
		files := qqAccountDBs([]string{filepath.Join(root, "Documents"), filepath.Join(root, "Documents")})
		if len(files) != 1 {
			t.Fatalf("duplicate container listed %d files, want 1: %v", len(files), files)
		}
		return
	}
	files := qqAccountDBs([]string{filepath.Join(root, "Documents"), filepath.Join(root, "OneDrive", "Documents")})
	if len(files) != 1 {
		t.Fatalf("resolved-path dedupe listed %d files, want 1: %v", len(files), files)
	}
}
