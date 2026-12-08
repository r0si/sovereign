package server

import (
	"log/slog"
	"strings"
	"time"

	"github.com/r0si/sovereign/internal/crypto"
	"github.com/r0si/sovereign/internal/db"
)

// ── Vault re-encrypt job ────────────────────────────────────────────────
// After a loot_key rotation, rows encrypted under an older key stay readable
// while retained keys are available, but must be normalized to the active key
// promptly. The job also seals legacy plaintext so a fresh install converges
// without waiting for a rotation. It pages every encrypted column and uses a
// compare-and-swap update, so concurrent agent writes are never clobbered.
// Undecryptable rows are counted (metric + error log), never touched.

const vaultReencryptInterval = time.Hour

// lootReencryptColumn is one encryptable column of one table.
type lootReencryptColumn struct {
	table  string
	column string
	// extraWhere narrows rows when only some types are encrypted (tasks).
	extraWhere string
	extraArgs  []interface{}
	// stringID marks UUID/string primary keys used by AI run records.
	stringID bool
}

func lootReencryptColumns() []lootReencryptColumn {
	sensitiveTypes := make([]string, 0, len(db.SensitiveTaskTypes))
	for t := range db.SensitiveTaskTypes {
		sensitiveTypes = append(sensitiveTypes, t)
	}
	sensitiveShell := make([]string, 0, len(db.SensitiveShellTypes))
	for t := range db.SensitiveShellTypes {
		sensitiveShell = append(sensitiveShell, t)
	}
	return []lootReencryptColumn{
		{table: "tasks", column: "result"},
		{table: "tasks", column: "error"},
		{table: "tasks", column: "command", extraWhere: "type IN ?", extraArgs: []interface{}{sensitiveTypes}},
		{table: "tasks", column: "data", extraWhere: "type IN ?", extraArgs: []interface{}{sensitiveTypes}},
		{table: "tasks", column: "shell", extraWhere: "type IN ?", extraArgs: []interface{}{sensitiveShell}},
		{table: "tasks", column: "credential_params"},
		{table: "tasks", column: "resolved_command"},
		{table: "tasks", column: "resolved_shell"},
		{table: "credential_entries", column: "password"},
		{table: "credential_entries", column: "hash"},
		{table: "credential_entries", column: "notes"},
		{table: "webhook_configs", column: "headers"},
		{table: "cloud_creds", column: "key"},
		{table: "cloud_creds", column: "value"},
		{table: "cloud_creds", column: "extra"},
		{table: "redirectors", column: "ssh_key"},
		{table: "redirectors", column: "ssh_password"},
		{table: "ai_chat_sessions", column: "draft"},
		{table: "ai_chat_messages", column: "content"},
		{table: "ai_provider_profiles", column: "api_key"},
		{table: "ai_chat_runs", column: "input", stringID: true},
		{table: "ai_chat_runs", column: "error_message", stringID: true},
		{table: "ai_chat_run_events", column: "payload"},
		{table: "ai_execution_intents", column: "arguments", stringID: true},
		{table: "ai_execution_intents", column: "result", stringID: true},
		{table: "ai_attachments", column: "content", stringID: true},
		// extc2_channels.bot_token deliberately excluded: it is sealed with
		// the independent extc2 key, which has no rotation tracking.
	}
}

// ident quotes a SQL identifier so reserved words and mixed case are safe.
// Several loot columns are SQL words -- input, arguments, result, content,
// payload, extra, draft, key, hash -- and were concatenated raw into
// SELECT/WHERE/UPDATE, which on PostgreSQL parses as the keyword rather than the
// column (the same class as the audit_logs."user" and "offset" bugs).
//
// Use it for fragments you build yourself (column lists, WHERE/UPDATE clauses).
// Do NOT wrap a table name handed to gorm's Table(): that already quotes per
// dialect, and pre-quoting turned `tasks` into the literal name `"tasks"` on
// SQLite. The names come from the hardcoded lootReencryptColumns list, so this
// is correctness, not injection defence.
func ident(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// runVaultReencryptOnce scans every loot-encrypted column, normalizes
// previous-key ciphertext to the active key and seals legacy plaintext.
// Returns (scanned, reencrypted, failed).
func (s *Server) runVaultReencryptOnce() (scanned, reencrypted, failed int64) {
	if s.db == nil || crypto.LootKeyID() == "" {
		return 0, 0, 0
	}
	const pageSize = 500
	for _, col := range lootReencryptColumns() {
		var lastID any
		for {
			type row struct {
				ID    any
				Value string
			}
			// rows is per-page: it MUST start empty each iteration. Hoisted out of
			// the loop it accumulated forever, so the `len(rows) == 0` exit below
			// was unreachable after the first page and a column with >pageSize
			// rows spun forever on the empty final page (id > lastID returns
			// nothing). Declare it inside.
			var rows []row
			colName := ident(col.column)
			// The table name goes in raw: Table() already quotes identifiers
			// through the dialect (`tasks` on SQLite, "tasks" on PostgreSQL).
			// Pre-quoting it double-quotes: SQLite treats backtick content
			// literally, so it looks for a table literally named `"tasks"` and
			// every column fails with `no such table: "tasks"`.
			q := s.db.Table(col.table).Select("id, " + colName + " AS value").
				Where(colName + " <> ''")
			if lastID != nil {
				q = q.Where("id > ?", lastID)
			}
			if col.extraWhere != "" {
				q = q.Where(col.extraWhere, col.extraArgs...)
			}
			var pageErr error
			if col.stringID {
				var page []struct {
					ID    string
					Value string
				}
				pageErr = q.Order("id ASC").Limit(pageSize).Find(&page).Error
				for _, r := range page {
					rows = append(rows, row{ID: r.ID, Value: r.Value})
				}
			} else {
				var page []struct {
					ID    uint
					Value string
				}
				pageErr = q.Order("id ASC").Limit(pageSize).Find(&page).Error
				for _, r := range page {
					rows = append(rows, row{ID: r.ID, Value: r.Value})
				}
			}
			if pageErr != nil {
				slog.Error("Vault re-encrypt: page query failed", "table", col.table, "column", col.column, "err", pageErr)
				failed++
				break
			}
			if len(rows) == 0 {
				break
			}
			for _, r := range rows {
				lastID = r.ID
				scanned++
				normalized, changed, err := crypto.ReencryptLoot(r.Value)
				if err == nil && !changed {
					normalized, changed, err = crypto.EncryptLootPlaintext(r.Value)
				}
				if err != nil {
					failed++
					slog.Error("Vault re-encrypt: value undecryptable, left untouched",
						"table", col.table, "column", col.column, "id", r.ID, "err", err)
					continue
				}
				if !changed {
					continue
				}
				// Update() takes a column name and quotes it through the
				// dialect, so it gets the raw name -- the same trap as Table()
				// above: `Update(ident(col))` emits SET `"input"`, and SQLite
				// then looks for a column literally named `"input"`. The WHERE
				// fragment is hand-built, so it keeps the quoted form.
				res := s.db.Table(col.table).Where("id = ? AND "+colName+" = ?", r.ID, r.Value).
					Update(col.column, normalized)
				if res.Error != nil {
					failed++
					slog.Error("Vault re-encrypt: update failed", "table", col.table, "id", r.ID, "err", res.Error)
				} else if res.RowsAffected == 1 {
					reencrypted++
				}
				// RowsAffected == 0: row changed concurrently; next cycle picks
				// it up if it still needs normalization.
			}
			if len(rows) < pageSize {
				break
			}
		}
	}
	return scanned, reencrypted, failed
}

// startVaultReencryptLoop runs the normalization shortly after boot (covers
// a rotation that happened while down) and hourly after that.
func (s *Server) startVaultReencryptLoop() {
	if s.ctx == nil {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer func() {
			if r := recover(); r != nil {
				slog.Error("Panic in vault re-encrypt loop", "recover", r)
			}
		}()
		// Let boot finish (migrations, first beacons) before the first scan.
		select {
		case <-s.ctx.Done():
			return
		case <-time.After(time.Minute):
		}
		s.vaultReencryptCycle()
		ticker := time.NewTicker(vaultReencryptInterval)
		defer ticker.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-ticker.C:
				s.vaultReencryptCycle()
			}
		}
	}()
}

func (s *Server) vaultReencryptCycle() {
	scanned, reencrypted, failed := s.runVaultReencryptOnce()
	if scanned == 0 && reencrypted == 0 && failed == 0 {
		return
	}
	slog.Info("Vault re-encrypt cycle complete",
		"scanned", scanned, "reencrypted", reencrypted, "failed", failed,
		"active_key", crypto.LootKeyID(), "prev_key", crypto.PrevLootKeyID())
	if s.metrics != nil && s.metrics.VaultErrorsTotal != nil && failed > 0 {
		s.metrics.VaultErrorsTotal.WithLabelValues("reencrypt").Add(float64(failed))
	}
}
