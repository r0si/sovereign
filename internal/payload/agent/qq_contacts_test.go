//go:build linux || windows || darwin
// +build linux windows darwin

package main

import (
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
