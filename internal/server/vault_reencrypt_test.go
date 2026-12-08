package server

import (
	"strings"
	"testing"
	"time"

	"github.com/r0si/sovereign/internal/crypto"
	"github.com/r0si/sovereign/internal/db"
	"gorm.io/gorm"
)

const (
	vaultTestKeyA = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	vaultTestKeyB = "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899"
)

func newVaultContractDB(t *testing.T) *gorm.DB {
	t.Helper()
	database := newContractDB(t)
	if err := database.AutoMigrate(
		&db.Task{}, &db.CredentialEntry{}, &db.WebhookConfig{}, &db.CloudCred{},
		&db.Redirector{},
		&db.AIChatSession{}, &db.AIChatMessage{}, &db.AIProviderProfile{}, &db.AIChatRun{},
		&db.AIChatRunEvent{}, &db.AIExecutionIntent{}, &db.AIAttachment{},
	); err != nil {
		t.Fatalf("migrate vault schema: %v", err)
	}
	return database
}

// TestVaultReencryptNormalizesPrevKey seeds rows under key A, rotates to B,
// and verifies the job re-encrypts them to B while leaving garbage rows
// untouched and counted as failed.
func TestVaultReencryptNormalizesPrevKey(t *testing.T) {
	crypto.InitLootEncryption(vaultTestKeyA)
	defer crypto.InitLootEncryption(vaultTestKeyA)
	encA, err := crypto.EncryptLoot("rotate-me")
	if err != nil {
		t.Fatalf("encrypt under A: %v", err)
	}
	crypto.InitLootEncryption(vaultTestKeyB)

	s := &Server{db: newVaultContractDB(t)}
	seed := []db.Task{
		{AgentID: "vault-a1", Type: "shell", Status: "completed", Result: encA},
		{AgentID: "vault-a1", Type: "shell", Status: "completed", Result: "FC2ENC:!!!invalid-base64!!!"},
		{AgentID: "vault-a1", Type: "shell", Status: "completed", Result: "legacy plaintext"},
	}
	for i := range seed {
		if err := s.db.Create(&seed[i]).Error; err != nil {
			t.Fatalf("seed %d: %v", i, err)
		}
	}

	scanned, reencrypted, failed := s.runVaultReencryptOnce()
	if scanned != 3 {
		t.Fatalf("scanned = %d, want 3 (all non-empty loot columns)", scanned)
	}
	if reencrypted != 2 {
		t.Fatalf("reencrypted = %d, want 2 (previous key + legacy plaintext)", reencrypted)
	}
	if failed != 1 {
		t.Fatalf("failed = %d, want 1 (garbage row)", failed)
	}

	// Raw row must now decrypt under the active key B.
	var raw struct{ Result string }
	if err := s.db.Table("tasks").Where("id = ?", seed[0].ID).Scan(&raw).Error; err != nil {
		t.Fatalf("raw scan: %v", err)
	}
	if !strings.HasPrefix(raw.Result, "FC2ENC:") {
		t.Fatalf("row lost its ciphertext marker: %q", raw.Result)
	}
	if plain, err := crypto.DecryptLoot(raw.Result); err != nil || plain != "rotate-me" {
		t.Fatalf("re-encrypted row unreadable: %q %v", plain, err)
	}
	if _, state := crypto.DecryptLootState(raw.Result); state != crypto.LootDecryptable {
		t.Fatalf("re-encrypted state = %v, want LootDecryptable", state)
	}

	// Garbage row untouched.
	var rawBad struct{ Result string }
	if err := s.db.Table("tasks").Where("id = ?", seed[1].ID).Scan(&rawBad).Error; err != nil {
		t.Fatalf("raw scan bad: %v", err)
	}
	if rawBad.Result != "FC2ENC:!!!invalid-base64!!!" {
		t.Fatalf("garbage row mutated: %q", rawBad.Result)
	}
	var rawPlain struct{ Result string }
	if err := s.db.Table("tasks").Where("id = ?", seed[2].ID).Scan(&rawPlain).Error; err != nil {
		t.Fatal(err)
	}
	if plain, err := crypto.DecryptLoot(rawPlain.Result); err != nil || plain != "legacy plaintext" {
		t.Fatalf("legacy plaintext was not sealed: %q %v", plain, err)
	}
}

// TestVaultReencryptNoPrevKeyNoop verifies the job is a no-op without a
// previous key (fresh installs must not churn the vault).
func TestVaultReencryptNoPrevKeyNoop(t *testing.T) {
	crypto.InitLootEncryption(vaultTestKeyA)
	defer crypto.InitLootEncryption(vaultTestKeyA)
	s := &Server{db: newVaultContractDB(t)}
	if scanned, reencrypted, failed := s.runVaultReencryptOnce(); scanned != 0 || reencrypted != 0 || failed != 0 {
		t.Fatalf("expected noop, got scanned=%d reencrypted=%d failed=%d", scanned, reencrypted, failed)
	}
}

func TestVaultReencryptHandlesStringPrimaryKeys(t *testing.T) {
	crypto.InitLootEncryption(vaultTestKeyA)
	defer crypto.InitLootEncryption(vaultTestKeyA)
	encrypted, err := crypto.EncryptLoot("old-key-input")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{db: newVaultContractDB(t)}
	run := db.AIChatRun{ID: "run-0002", TenantID: 1, OwnerID: 1, Owner: "operator", SessionID: 1, Status: "completed", Input: encrypted}
	if err := s.db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.db.Table("ai_execution_intents").Create(map[string]any{
		"id": "intent-0001", "tenant_id": 1, "owner_id": 1, "owner": "operator",
		"session_id": 1, "run_id": run.ID, "tool_name": "shell", "risk": "low",
		"status": "completed", "arguments": "legacy-arguments",
	}).Error; err != nil {
		t.Fatal(err)
	}
	crypto.InitLootEncryption(vaultTestKeyB)

	scanned, reencrypted, failed := s.runVaultReencryptOnce()
	if scanned != 2 || reencrypted != 2 || failed != 0 {
		t.Fatalf("string-id rebuild = scanned:%d reencrypted:%d failed:%d", scanned, reencrypted, failed)
	}
	var input string
	if err := s.db.Table("ai_chat_runs").Where("id = ?", run.ID).Select("input").Scan(&input).Error; err != nil {
		t.Fatal(err)
	}
	if plain, err := crypto.DecryptLoot(input); err != nil || plain != "old-key-input" {
		t.Fatalf("string-id ciphertext not normalized: %q %v", plain, err)
	}
	var arguments string
	if err := s.db.Table("ai_execution_intents").Where("id = ?", "intent-0001").Select("arguments").Scan(&arguments).Error; err != nil {
		t.Fatal(err)
	}
	if plain, err := crypto.DecryptLoot(arguments); err != nil || plain != "legacy-arguments" {
		t.Fatalf("string-id plaintext not sealed: %q %v", plain, err)
	}
}

// TestLootReencryptColumnsAreQuoted pins which identifiers the vault job quotes
// by hand and which it hands to gorm raw. The split is the whole lesson:
//
//   - Columns are concatenated into SELECT/WHERE/UPDATE fragments by hand, so
//     they must be quoted: many loot columns are SQL words (input, arguments,
//     result, content, payload, extra, draft, key, hash) and unquoted
//     PostgreSQL parses them as the keyword.
//   - Table() and Update(column, ...) quote through the dialect themselves, so
//     they must get the raw name. Pre-quoting double-quotes it, and SQLite takes
//     backtick content literally: it looked for a table literally named
//     `"tasks"` (three re-encrypt tests red) and then for a column literally
//     named `"input"` on every update (reencrypted = 0).
//
// The second half is asserted on the SQL gorm actually renders, because that is
// the only place the doubling shows up.
func TestLootReencryptColumnsAreQuoted(t *testing.T) {
	// One dry-run session: gorm builds the statement SQL without touching rows.
	dry := newContractDB(t).Session(&gorm.Session{DryRun: true})
	for _, col := range lootReencryptColumns() {
		if got, want := ident(col.column), `"`+col.column+`"`; got != want {
			t.Errorf("column %q quoted as %s, want %s", col.column, got, want)
		}
		// The exact fragment the job builds must carry the quoted form.
		if frag := ident(col.column) + " <> ''"; !strings.Contains(frag, `"`+col.column+`" <> ''`) {
			t.Errorf("column %q is interpolated unquoted in the WHERE fragment: %s", col.column, frag)
		}
		// The page query gorm renders must reference the real table:
		// dialect-quoted once, never with a literal quote character inside.
		var page []struct {
			ID    uint
			Value string
		}
		stmt := dry.Table(col.table).
			Select("id, " + ident(col.column) + " AS value").
			Where(ident(col.column) + " <> ''").
			Order("id ASC").Limit(1).Find(&page).Statement
		pageSQL := stmt.SQL.String()
		if strings.Contains(pageSQL, `"`+col.table+`"`) {
			t.Errorf("table %q is pre-quoted before Table(); rendered SQL = %s", col.table, pageSQL)
		}
		if !strings.Contains(pageSQL, col.table) {
			t.Errorf("rendered SQL lost table %q: %s", col.table, pageSQL)
		}
		// The update must render SET `<column>`, not SET `"<column>"`.
		upd := dry.Table(col.table).
			Where("id = ? AND "+ident(col.column)+" = ?", 1, "x").
			Update(col.column, "y").Statement
		updSQL := upd.SQL.String()
		if strings.Contains(updSQL, "SET `\""+col.column+`"`+"`") {
			t.Errorf("column %q is pre-quoted for Update(); rendered SQL = %s", col.column, updSQL)
		}
		if !strings.Contains(updSQL, "SET `"+col.column+"`") {
			t.Errorf("rendered UPDATE lost column %q: %s", col.column, updSQL)
		}
	}
	// ident escapes embedded double quotes rather than breaking out.
	if got := ident(`a"b`); got != `"a""b"` {
		t.Errorf("ident escape = %s, want \"a\"\"b\"", got)
	}
}

// TestVaultReencryptMultiPageSealsAll guards the pagination fix (ca0e5794f):
// with >pageSize (500) rows in one column the job must page through them and
// finish. Before the fix `rows` accumulated across pages so the exit condition
// never fired and the job spun forever on the empty final page. A hard timeout
// turns that regression into a fast failure instead of a hung suite.
func TestVaultReencryptMultiPageSealsAll(t *testing.T) {
	crypto.InitLootEncryption(vaultTestKeyA)
	s := &Server{db: newVaultContractDB(t)}

	const total = 501 // one full page + 1 -> exactly two pages
	seed := make([]db.Task, 0, total)
	for i := 0; i < total; i++ {
		seed = append(seed, db.Task{AgentID: "vault-mp", Type: "shell", Status: "completed", Result: "legacy-plaintext"})
	}
	if err := s.db.CreateInBatches(&seed, 100).Error; err != nil {
		t.Fatalf("seed %d rows: %v", total, err)
	}

	type outcome struct{ scanned, reencrypted, failed int64 }
	done := make(chan outcome, 1)
	go func() {
		scanned, reencrypted, failed := s.runVaultReencryptOnce()
		done <- outcome{scanned, reencrypted, failed}
	}()
	select {
	case o := <-done:
		if o.scanned != total || o.reencrypted != total || o.failed != 0 {
			t.Fatalf("scanned/reencrypted/failed = %d/%d/%d, want %d/%d/0",
				o.scanned, o.reencrypted, o.failed, total, total)
		}
	case <-time.After(60 * time.Second):
		t.Fatal("runVaultReencryptOnce did not finish for >pageSize rows (pagination regression)")
	}
}
