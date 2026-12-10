//go:build linux || windows || darwin
// +build linux windows darwin

package main

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestParseWeChatRangeDefaultsEndToNow(t *testing.T) {
	before := time.Now().UTC()
	_, endTime := parseWeChatRange(wechatFilter{})
	after := time.Now().UTC()

	if endTime.IsZero() {
		t.Fatal("empty end time must default to now")
	}
	if endTime.Before(before) || endTime.After(after) {
		t.Fatalf("end time %v is outside [%v, %v]", endTime, before, after)
	}
}

func TestParseWeChatRangeKeepsExplicitBounds(t *testing.T) {
	start := "2026-09-01T00:00:00Z"
	end := "2026-09-13T23:59:59Z"
	startTime, endTime := parseWeChatRange(wechatFilter{StartTime: start, EndTime: end})

	if got := startTime.UTC().Format(time.RFC3339); got != start {
		t.Fatalf("start=%q", got)
	}
	if got := endTime.UTC().Format(time.RFC3339); got != end {
		t.Fatalf("end=%q", got)
	}
}

// createWeChatTestDB builds a minimal WeChat-like SQLite db under t.TempDir.
// withContact controls whether the (separately-stored) contact table exists.
func createWeChatTestDB(t *testing.T, withContact bool) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "MicroMsg_test.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	defer db.Close()

	stmts := []string{
		`CREATE TABLE message (MsgId INTEGER PRIMARY KEY, CreateTime INTEGER, TalkerId TEXT, Type INTEGER, Content TEXT, IsSender INTEGER)`,
	}
	if withContact {
		stmts = append(stmts, `CREATE TABLE contact (UserName TEXT PRIMARY KEY, NickName TEXT, Alias TEXT, Remark TEXT)`)
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("exec %q: %v", s, err)
		}
	}
	return path
}

// seedMessages inserts n messages for one talker; CreateTime advances 1s per
// row so ORDER BY CreateTime DESC is deterministic. MsgId is left to SQLite
// (rowid) so several talkers can share one db without PK collisions.
func seedMessages(t *testing.T, path string, talker string, isSender int, base time.Time, n int) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	for i := 0; i < n; i++ {
		_, err := db.Exec(
			"INSERT INTO message (CreateTime, TalkerId, Type, Content, IsSender) VALUES (?,?,?,?,?)",
			base.Add(time.Duration(i)*time.Second).UnixMilli(), talker, 1, "msg "+talker+"#"+strconv.Itoa(i), isSender,
		)
		if err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
}

func seedContact(t *testing.T, path string, uname, nick, alias, remark string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec("INSERT INTO contact (UserName, NickName, Alias, Remark) VALUES (?,?,?,?)", uname, nick, alias, remark); err != nil {
		t.Fatalf("insert contact: %v", err)
	}
}

func TestQueryWeChatDBPopulatesSenderAndContact(t *testing.T) {
	path := createWeChatTestDB(t, true)
	base := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)

	// remark > alias > nick precedence:
	seedContact(t, path, "wxid_a", "NickA", "AliasA", "Boss") // -> Boss
	seedContact(t, path, "wxid_b", "NickB", "Bob", "")        // -> Bob
	// wxid_c has no contact row at all -> fall back to the raw wxid

	seedMessages(t, path, "wxid_a", 1, base, 1) // isSender=1 -> me
	seedMessages(t, path, "wxid_b", 0, base, 1) // isSender=0 -> other
	seedMessages(t, path, "wxid_c", 0, base, 1)

	idx := map[string]string{}
	got, err := queryWeChatDB(path, wechatFilter{}, base.Add(-time.Hour), base.Add(time.Hour), 100, idx)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("want 3 rows, got %d", len(got))
	}
	byID := map[string]wechatMessage{}
	for _, m := range got {
		byID[m.ContactID] = m
	}
	if m := byID["wxid_a"]; m.Sender != "me" {
		t.Errorf("wxid_a Sender=%q, want me", m.Sender)
	}
	if m := byID["wxid_a"]; m.Contact != "Boss" {
		t.Errorf("wxid_a Contact=%q, want Boss (remark wins)", m.Contact)
	}
	if m := byID["wxid_b"]; m.Sender != "other" {
		t.Errorf("wxid_b Sender=%q, want other", m.Sender)
	}
	if m := byID["wxid_b"]; m.Contact != "Bob" {
		t.Errorf("wxid_b Contact=%q, want Bob (alias beats nick)", m.Contact)
	}
	if m := byID["wxid_c"]; m.Contact != "wxid_c" {
		t.Errorf("wxid_c Contact=%q, want raw wxid fallback", m.Contact)
	}
	// shared index must be populated
	if idx["wxid_a"] != "Boss" {
		t.Errorf("index[wxid_a]=%q, want Boss", idx["wxid_a"])
	}
}

func TestQueryWeChatDBRespectsLimit(t *testing.T) {
	path := createWeChatTestDB(t, false)
	base := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
	seedMessages(t, path, "wxid_z", 0, base, 10)

	got, err := queryWeChatDB(path, wechatFilter{}, base.Add(-time.Hour), base.Add(time.Hour), 4, map[string]string{})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(got) != 4 {
		t.Fatalf("want 4 rows (limit), got %d", len(got))
	}
	// Most recent first: of 10 seeded rows (#0..#9), the newest 4 are #9,#8,#7,#6.
	want := []string{"msg wxid_z#9", "msg wxid_z#8", "msg wxid_z#7", "msg wxid_z#6"}
	for i := range got {
		if got[i].Sender != "other" || got[i].Contact != "wxid_z" {
			t.Errorf("row %d = %+v, want Sender=other Contact=wxid_z", i, got[i])
		}
		if got[i].Content != want[i] {
			t.Errorf("row %d Content=%q, want %q (CreateTime DESC)", i, got[i].Content, want[i])
		}
	}
}

func TestQueryWeChatDBSharesContactIndexAcrossDBs(t *testing.T) {
	// db1 holds the contact table; db2 holds messages only (newer layout).
	db1 := createWeChatTestDB(t, true)
	db2 := createWeChatTestDB(t, false)
	base := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)

	seedContact(t, db1, "wxid_x", "NickX", "AliasX", "Dana")
	seedMessages(t, db2, "wxid_x", 0, base, 2)

	idx := map[string]string{}
	if _, err := queryWeChatDB(db1, wechatFilter{}, base.Add(-time.Hour), base.Add(time.Hour), 100, idx); err != nil {
		t.Fatalf("query db1: %v", err)
	}
	got, err := queryWeChatDB(db2, wechatFilter{}, base.Add(-time.Hour), base.Add(time.Hour), 100, idx)
	if err != nil {
		t.Fatalf("query db2 (no contact table): %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 rows from db2, got %d", len(got))
	}
	for _, m := range got {
		if m.Contact != "Dana" {
			t.Errorf("db2 Contact=%q, want Dana (from shared index of db1)", m.Contact)
		}
	}
}

// A contact-only db (no message table) must be skipped silently, not error.
func TestQueryWeChatDBIgnoresContactOnlyDB(t *testing.T) {
	path := createWeChatTestDB(t, true)
	base := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
	seedContact(t, path, "wxid_solo", "N", "", "Solo")

	idx := map[string]string{}
	got, err := queryWeChatDB(path, wechatFilter{}, base.Add(-time.Hour), base.Add(time.Hour), 100, idx)
	if err != nil {
		t.Fatalf("contact-only db must not error, got %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("want 0 rows, got %d", len(got))
	}
	if idx["wxid_solo"] != "Solo" {
		t.Errorf("index not populated from contact-only db: %v", idx)
	}
}

// A Contact filter containing a LIKE metachar must match literally: "0%0"
// should match the name "0%0" but NOT "0X0" (an unescaped LIKE would let the
// % swallow the X).
func TestQueryWeChatDBContactFilterEscapesWildcards(t *testing.T) {
	path := createWeChatTestDB(t, true)
	base := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
	seedContact(t, path, "wxid_lit", "", "", "0%0")
	seedContact(t, path, "wxid_x", "", "", "0X0")
	seedMessages(t, path, "wxid_lit", 0, base, 1)
	seedMessages(t, path, "wxid_x", 0, base, 1)

	idx := map[string]string{}
	got, err := queryWeChatDB(path, wechatFilter{Contact: "0%0"}, base.Add(-time.Hour), base.Add(time.Hour), 100, idx)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("want only wxid_lit to match literal '0%%0', got %d rows: %+v", len(got), got)
	}
	if got[0].ContactID != "wxid_lit" {
		t.Fatalf("matched=%q, want wxid_lit", got[0].ContactID)
	}
}

func TestQueryWeChatDBContactFilterMatches(t *testing.T) {
	path := createWeChatTestDB(t, true)
	base := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
	seedContact(t, path, "wxid_lee", "Lee", "", "TheBoss")
	seedContact(t, path, "wxid_kim", "Kim", "", "")
	seedMessages(t, path, "wxid_lee", 1, base, 1)
	seedMessages(t, path, "wxid_kim", 0, base, 1)

	idx := map[string]string{}
	got, err := queryWeChatDB(path, wechatFilter{Contact: "theboss"}, base.Add(-time.Hour), base.Add(time.Hour), 100, idx)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("want 1 row matching 'theboss', got %d", len(got))
	}
	if got[0].ContactID != "wxid_lee" {
		t.Fatalf("matched=%q, want wxid_lee", got[0].ContactID)
	}
}

// createWeChatMSGTestDB builds a modern-layout db: MSG + Name2ID tables,
// no legacy message/contact tables.
func createWeChatMSGTestDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "MSG_test.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	defer db.Close()
	for _, s := range []string{
		`CREATE TABLE MSG (localId INTEGER PRIMARY KEY, TalkerId INTEGER, MsgSvrID INTEGER, Type INTEGER, SubType INTEGER, IsSender INTEGER, CreateTime INTEGER, Sequence INTEGER, StrTalker TEXT, StrContent TEXT)`,
		`CREATE TABLE Name2ID (username TEXT PRIMARY KEY)`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("exec %q: %v", s, err)
		}
	}
	return path
}

func seedName2ID(t *testing.T, path string, names ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	for _, n := range names {
		if _, err := db.Exec("INSERT INTO Name2ID (username) VALUES (?)", n); err != nil {
			t.Fatalf("insert name2id: %v", err)
		}
	}
}

func seedMSG(t *testing.T, path string, talkerID int64, strTalker, content string, isSender int, base time.Time, n int) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	for i := 0; i < n; i++ {
		if _, err := db.Exec(
			"INSERT INTO MSG (TalkerId, Type, IsSender, CreateTime, StrTalker, StrContent) VALUES (?,?,?,?,?,?)",
			talkerID, 1, isSender, base.Add(time.Duration(i)*time.Second).Unix(), strTalker, content+"#"+strconv.Itoa(i),
		); err != nil {
			t.Fatalf("insert msg: %v", err)
		}
	}
}

func TestQueryWeChatMSGDBReadsModernLayout(t *testing.T) {
	path := createWeChatMSGTestDB(t)
	base := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
	// rowid 1 -> room-a, rowid 2 -> room-b
	seedName2ID(t, path, "room-a", "room-b")
	seedMSG(t, path, 1, "wxid_sender", "hello", 0, base, 2)
	seedMSG(t, path, 2, "wxid_other", "hi", 1, base, 1)
	// TalkerId 99 has no Name2ID row -> falls back to StrTalker.
	seedMSG(t, path, 99, "wxid_lonely", "yo", 0, base, 1)

	idx := map[string]string{}
	got, err := queryWeChatDB(path, wechatFilter{}, base.Add(-time.Hour), base.Add(time.Hour), 100, idx)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(got) != 4 {
		t.Fatalf("want 4 rows, got %d", len(got))
	}
	byID := map[string]wechatMessage{}
	for _, m := range got {
		byID[m.ContactID] = m
	}
	if m := byID["room-a"]; m.Contact != "room-a" || m.Sender != "other" || m.Content != "hello#0" && m.Content != "hello#1" {
		t.Errorf("room-a wrong: %+v", m)
	}
	if m := byID["room-b"]; m.Sender != "me" {
		t.Errorf("room-b Sender=%q, want me", m.Sender)
	}
	if m := byID["wxid_lonely"]; m.Contact != "wxid_lonely" {
		t.Errorf("missing Name2ID must fall back to StrTalker, got %+v", m)
	}
	// Contact filter matches the mapped room name.
	got, err = queryWeChatDB(path, wechatFilter{Contact: "room-b"}, base.Add(-time.Hour), base.Add(time.Hour), 100, idx)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(got) != 1 || got[0].ContactID != "room-b" {
		t.Fatalf("want only room-b, got %+v", got)
	}
}

func TestQueryWeChatMSGDBRejectsBadSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MSG_bad.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE MSG (Foo TEXT)`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	base := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
	if _, err := queryWeChatDB(path, wechatFilter{}, base.Add(-time.Hour), base.Add(time.Hour), 100, map[string]string{}); err == nil {
		t.Fatal("MSG table missing core columns must error, not silently skip")
	}
}

func TestWeChatExplainDBErrorFlagsEncryption(t *testing.T) {
	if got := wechatExplainDBError(`C:\x\MicroMsg.db`, errors.New("file is not a database")); !strings.Contains(got, "encrypted or unsupported") {
		t.Fatalf("must flag encryption, got %q", got)
	}
	if got := wechatExplainDBError(`C:\x\MSG0.db`, errors.New("no such table: MSG")); strings.Contains(got, "encrypted") {
		t.Fatalf("plain errors must not claim encryption, got %q", got)
	}
}

func TestWeChatProfileContainersSkipsServiceProfiles(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"alice", "bob", "Default", "Default User", "Public", "All Users"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A stray file must not become a container either.
	if err := os.WriteFile(filepath.Join(root, "notadir"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := wechatProfileContainers(root)
	if len(got) != 2*5 {
		t.Fatalf("want 2 users x 5 layouts, got %v", got)
	}
	for _, p := range got {
		if strings.Contains(p, "Default") || strings.Contains(p, "Public") || strings.Contains(p, "All Users") {
			t.Fatalf("service profile leaked: %q", p)
		}
	}
}
func TestWeChatMsgRootsFindsBothLayouts(t *testing.T) {
	mkContainer := func(t *testing.T, withMsg bool) string {
		t.Helper()
		dir := t.TempDir()
		if withMsg {
			if err := os.MkdirAll(filepath.Join(dir, "wxid_aaa", "Msg"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		// A sibling account dir without Msg must be ignored.
		if err := os.MkdirAll(filepath.Join(dir, "wxid_empty"), 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	legacy := mkContainer(t, true)
	modern := mkContainer(t, true)
	roots := wechatMsgRoots([]string{legacy, modern, filepath.Join(t.TempDir(), "missing")})
	if len(roots) != 2 {
		t.Fatalf("want 2 Msg roots (legacy+modern), got %v", roots)
	}

	// Same Msg dir listed twice (e.g. overlapping containers) is returned once.
	dup := wechatMsgRoots([]string{legacy, legacy})
	if len(dup) != 1 {
		t.Fatalf("want deduped roots, got %v", dup)
	}

	if got := wechatMsgRoots(nil); len(got) != 0 {
		t.Fatalf("want no roots for nil containers, got %v", got)
	}
}

func TestWeChatIsPlainSQLiteRejectsEncryptedHeaders(t *testing.T) {
	plain := createWeChatTestDB(t, false)
	if !wechatIsPlainSQLite(plain) {
		t.Fatal("a real SQLite db must be detected as plaintext")
	}
	encrypted := filepath.Join(t.TempDir(), "ChatMsg.db")
	// SQLCipher files start with a random per-database salt, not the magic.
	if err := os.WriteFile(encrypted, []byte("0123456789abcdef not sqlite"), 0o644); err != nil {
		t.Fatal(err)
	}
	if wechatIsPlainSQLite(encrypted) {
		t.Fatal("a non-SQLite header must not be treated as plaintext")
	}
	if wechatIsPlainSQLite(filepath.Join(t.TempDir(), "missing.db")) {
		t.Fatal("a missing file must not be treated as plaintext")
	}
}

func TestQueryWeChatContactsReadsLegacyColumns(t *testing.T) {
	path := createWeChatTestDB(t, true)
	seedContact(t, path, "wxid_a", "NickA", "AliasA", "Boss")
	seedContact(t, path, "wxid_b", "NickB", "", "")

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	got := queryWeChatContacts(db)
	if len(got) != 2 {
		t.Fatalf("want 2 contacts, got %#v", got)
	}
	if got[0].Wxid != "wxid_a" || got[0].Nickname != "NickA" || got[0].Alias != "AliasA" || got[0].Remark != "Boss" {
		t.Fatalf("legacy contact mismatch: %#v", got[0])
	}
}

func TestQueryWeChatContactsReadsModernColumnsAndType(t *testing.T) {
	path := filepath.Join(t.TempDir(), "contact.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE contact (user_name TEXT, nick_name TEXT, alias TEXT, remark TEXT, type INTEGER)`); err != nil {
		t.Fatalf("schema: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO contact VALUES ('wxid_m', 'NickM', 'AliasM', 'RemarkM', 3)`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	got := queryWeChatContacts(db)
	if len(got) != 1 || got[0].Wxid != "wxid_m" || got[0].Type != 3 || got[0].Nickname != "NickM" {
		t.Fatalf("modern contact mismatch: %#v", got)
	}
}

// WeChat 3.x keeps the address book in `rcontact`, not `contact`. Reading only
// `contact` answered "no contacts" on those installs, which is where most of the
// "some WeChat ids are missing" reports came from.
func TestQueryWeChatContactsReadsRContact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MicroMsg.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE rcontact (username TEXT PRIMARY KEY, alias TEXT, nickname TEXT, remark TEXT, type INTEGER)`); err != nil {
		t.Fatalf("schema: %v", err)
	}
	for _, row := range []struct {
		user, alias, nick, remark string
		typ                       int
	}{
		{"wxid_withalias", "custom_id", "Nick1", "", 3},
		{"wxid_noalias", "", "Nick2", "Boss", 3},
		{"1234@chatroom", "", "", "", 2},
	} {
		if _, err := db.Exec(`INSERT INTO rcontact VALUES (?,?,?,?,?)`, row.user, row.alias, row.nick, row.remark, row.typ); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	got := queryWeChatContacts(db)
	if len(got) != 3 {
		t.Fatalf("want 3 contacts from rcontact, got %#v", got)
	}
	byWxid := map[string]wechatContact{}
	for _, c := range got {
		byWxid[c.Wxid] = c
	}
	if byWxid["wxid_withalias"].Alias != "custom_id" {
		t.Fatalf("a real alias must be kept: %#v", byWxid["wxid_withalias"])
	}
	// No custom 微信号: WeChat shows the wxid, and so must the export.
	if byWxid["wxid_noalias"].Alias != "wxid_noalias" {
		t.Fatalf("missing 微信号 was not filled with the wxid: %#v", byWxid["wxid_noalias"])
	}
	// A room has no 微信号 at all: never invent one.
	if byWxid["1234@chatroom"].Alias != "" {
		t.Fatalf("a chatroom must not carry a 微信号: %#v", byWxid["1234@chatroom"])
	}
	if byWxid["wxid_noalias"].Nickname != "Nick2" || byWxid["wxid_noalias"].Remark != "Boss" {
		t.Fatalf("columns not mapped: %#v", byWxid["wxid_noalias"])
	}
}

// A contact whose address book row was pruned but whose chat history remains is
// invisible to the contact table; the message shards still know the talker.
func TestWeChatDBTalkerIDsDerivesMissingContacts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MSG_test.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE MSG (localId INTEGER PRIMARY KEY, TalkerId INTEGER, StrTalker TEXT)`); err != nil {
		t.Fatalf("schema: %v", err)
	}
	for _, talker := range []string{"wxid_kept", "wxid_kept", "wxid_second", "555@chatroom"} {
		if _, err := db.Exec(`INSERT INTO MSG (TalkerId, StrTalker) VALUES (0, ?)`, talker); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	got := wechatDBTalkerIDs(db)
	// Groups are derived too (the console reveals them on request) and every id
	// carries its kind; the duplicate talker still collapses.
	if len(got) != 3 {
		t.Fatalf("want three deduplicated talkers including the room, got %v", got)
	}
	want := map[string]string{
		"555@chatroom": wechatKindGroup,
		"wxid_kept":    wechatKindPerson,
		"wxid_second":  wechatKindPerson,
	}
	for _, id := range got {
		if kind, ok := want[id]; !ok || wechatContactKind(id) != kind {
			t.Fatalf("derived id %q kind = %q", id, wechatContactKind(id))
		}
	}
}

// Official accounts and rooms are classified so the console can hide them by
// default without guessing from the nickname.
func TestWeChatContactKind(t *testing.T) {
	cases := map[string]string{
		"wxid_abc123":   wechatKindPerson,
		"mycustomid":    wechatKindPerson,
		"1234@chatroom": wechatKindGroup,
		"gh_8f2c1e":     wechatKindOfficial,
		" GH_ABC ":      wechatKindOfficial,
		"":              wechatKindPerson,
	}
	for wxid, want := range cases {
		if got := wechatContactKind(wxid); got != want {
			t.Fatalf("wechatContactKind(%q) = %q, want %q", wxid, got, want)
		}
	}
}

// The numeric layout resolves talkers through Name2ID; unresolvable ids are
// dropped instead of being reported as wxids.
func TestWeChatDBTalkerIDsResolvesNumericTalkers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "MSG_num.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE MSG (localId INTEGER PRIMARY KEY, TalkerId INTEGER)`,
		`CREATE TABLE Name2ID (username TEXT PRIMARY KEY)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("schema: %v", err)
		}
	}
	if _, err := db.Exec(`INSERT INTO Name2ID (rowid, username) VALUES (7, 'wxid_seven')`); err != nil {
		t.Fatalf("seed name2id: %v", err)
	}
	for _, id := range []int64{7, 7, 99} {
		if _, err := db.Exec(`INSERT INTO MSG (TalkerId) VALUES (?)`, id); err != nil {
			t.Fatalf("seed msg: %v", err)
		}
	}
	got := wechatDBTalkerIDs(db)
	if len(got) != 1 || got[0] != "wxid_seven" {
		t.Fatalf("resolved ids = %v, want only wxid_seven", got)
	}
}

// The legacy `message` table stores the wxid directly in TalkerId (TEXT), so the
// numeric branch must not assume an integer there.
func TestWeChatDBTalkerIDsReadsLegacyTextTalker(t *testing.T) {
	path := createWeChatTestDB(t, false)
	seedMessages(t, path, "wxid_legacy", 0, time.Now(), 2)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	got := wechatDBTalkerIDs(db)
	if len(got) != 1 || got[0] != "wxid_legacy" {
		t.Fatalf("legacy talkers = %v, want wxid_legacy", got)
	}
}
