package server

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/r0si/sovereign/internal/auditchain"
	"github.com/r0si/sovereign/internal/config"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/dbtest"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type backupDrillArtifactReport struct {
	ProductBackup        string            `json:"product_backup"`
	SnapshotSHA256       string            `json:"snapshot_sha256"`
	SourceDatabase       string            `json:"source_database"`
	ScratchDatabase      string            `json:"scratch_database"`
	MigrationFingerprint string            `json:"migration_fingerprint"`
	KeyID                string            `json:"key_id"`
	Tables               map[string]int64  `json:"tables"`
	ContentSHA256        map[string]string `json:"content_sha256"`
	AuditHeadID          uint              `json:"audit_head_id"`
	AuditHeadHash        string            `json:"audit_head_hash"`
}

// TestPostgresProductBackupRestoreDrill is the required release drill. It uses
// the production PostgreSQL driver, migration/bootstrap path, encrypted backup
// manager, and scratch-restore verifier. A plain pg_dump/gzip fixture cannot
// satisfy the authenticated .fbk, checkpoint, content-hash, or negative checks.
func TestPostgresProductBackupRestoreDrill(t *testing.T) {
	if os.Getenv("FORGEC2_BACKUP_DRILL_DISPOSABLE") != "1" {
		t.Skip("set FORGEC2_BACKUP_DRILL_DISPOSABLE=1 only for the disposable database created by scripts/ci-pg-restore-drill.sh")
	}
	dsn := dbtest.RequireDSN(t)
	sourceDB := strings.TrimSpace(os.Getenv("PG_DRILL_DB"))
	if sourceDB == "" {
		t.Fatal("PG_DRILL_DB is required")
	}
	key := strings.TrimSpace(os.Getenv("FORGEC2_BACKUP_DRILL_KEY"))
	decodedKey, err := hex.DecodeString(key)
	if err != nil || len(decodedKey) != backupKeySize {
		t.Fatal("FORGEC2_BACKUP_DRILL_KEY must contain exactly 64 hexadecimal characters")
	}

	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open drill admin connection: %v", err)
	}
	adminSQL, err := admin.DB()
	if err != nil {
		t.Fatalf("get drill admin connection: %v", err)
	}
	t.Cleanup(func() { _ = adminSQL.Close() })
	var currentDB string
	if err := admin.Raw("SELECT current_database()").Scan(&currentDB).Error; err != nil {
		t.Fatalf("read current database: %v", err)
	}
	if currentDB != sourceDB {
		t.Fatalf("drill DSN points at %q, want disposable database %q", currentDB, sourceDB)
	}
	var publicExists bool
	if err := admin.Raw("SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'public')").Scan(&publicExists).Error; err != nil {
		t.Fatalf("inspect public schema: %v", err)
	}
	if publicExists {
		t.Fatal("refusing to replace an existing public schema; run scripts/ci-pg-restore-drill.sh")
	}

	// dbtest.Open supplies an isolated PostgreSQL schema and the real GORM
	// driver. Production backup verification intentionally audits public, so the
	// script creates a fresh disposable database and this test promotes only the
	// isolated schema after proving public does not exist.
	isolated, schema := dbtest.Open(t)
	isolatedSQL, err := isolated.DB()
	if err != nil {
		t.Fatalf("get isolated schema connection: %v", err)
	}
	_ = isolatedSQL.Close()
	quotedSchema := `"` + strings.ReplaceAll(schema, `"`, `""`) + `"`
	if err := admin.Exec("ALTER SCHEMA " + quotedSchema + " RENAME TO public").Error; err != nil {
		t.Fatalf("promote migrated drill schema to public: %v", err)
	}
	t.Cleanup(func() {
		if err := admin.Exec("DROP SCHEMA IF EXISTS public CASCADE").Error; err != nil {
			t.Errorf("drop drill public schema: %v", err)
		}
	})

	publicDSN, err := backupDrillDSNWithSearchPath(dsn, "public")
	if err != nil {
		t.Fatalf("build public-schema DSN: %v", err)
	}
	database, err := db.InitDBWithDriver("postgres", publicDSN, "", slog.LevelError, 4, 1, time.Minute, "Drill-Only-Admin-Password-2026!")
	if err != nil {
		t.Fatalf("run production PostgreSQL migrations: %v", err)
	}
	databaseSQL, err := database.DB()
	if err != nil {
		t.Fatalf("get migrated database connection: %v", err)
	}
	t.Cleanup(func() { _ = databaseSQL.Close() })

	seedBackupDrillRows(t, database)
	manager, err := NewBackupManager(database, "", t.TempDir(), key)
	if err != nil {
		t.Fatalf("NewBackupManager: %v", err)
	}
	if err := manager.SetPostgresDSN(publicDSN); err != nil {
		t.Fatalf("SetPostgresDSN: %v", err)
	}
	manager.Sidecar = func() backupSidecar {
		return backupSidecar{ServerVersion: "postgres-backup-drill", Host: "127.0.0.1"}
	}
	manager.mu.Lock()
	manager.running = true
	manager.mu.Unlock()
	defer func() {
		manager.mu.Lock()
		manager.running = false
		manager.mu.Unlock()
	}()

	expectedCounts, err := manager.liveBackupCounts(context.Background())
	if err != nil {
		t.Fatalf("count seeded source tables: %v", err)
	}
	for _, table := range backupCountTables {
		if expectedCounts[table] <= 0 {
			t.Fatalf("drill seed left %s empty", table)
		}
	}
	if err := manager.PerformBackup(); err != nil {
		t.Fatalf("PerformBackup through product encryption/restore path: %v", err)
	}

	entries, err := os.ReadDir(manager.backupDir)
	if err != nil {
		t.Fatalf("list product backups: %v", err)
	}
	var backups []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".fbk") {
			backups = append(backups, entry.Name())
		}
	}
	if len(backups) != 1 {
		t.Fatalf("product backup count = %d, want 1", len(backups))
	}
	backupName := backups[0]
	backupPath := filepath.Join(manager.backupDir, backupName)
	sidecarPath := backupPath + ".meta.json"
	ciphertext, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("read encrypted backup: %v", err)
	}
	if len(ciphertext) == 0 || bytes.HasPrefix(ciphertext, []byte("PGDMP")) {
		t.Fatal("product backup is empty or contains an unencrypted PostgreSQL custom dump")
	}
	plaintext, err := manager.decrypt(ciphertext)
	if err != nil {
		t.Fatalf("decrypt product backup: %v", err)
	}
	if len(plaintext) < 5 || !bytes.HasPrefix(plaintext, []byte("PGDMP")) {
		t.Fatal("decrypted product backup is not a non-empty PostgreSQL custom-format dump")
	}
	snapshotSHA, snapshotSize, err := sha256File(backupPath)
	if err != nil {
		t.Fatalf("hash encrypted snapshot: %v", err)
	}
	sidecarBytes, err := os.ReadFile(sidecarPath)
	if err != nil {
		t.Fatalf("read product sidecar: %v", err)
	}
	var sidecar backupSidecar
	if err := json.Unmarshal(sidecarBytes, &sidecar); err != nil {
		t.Fatalf("decode product sidecar: %v", err)
	}
	if sidecar.Version != "fbk1" || sidecar.Format != postgresBackupFormat || sidecar.DBDriver != "postgres" || sidecar.KeyID != manager.keyID {
		t.Fatalf("unexpected product sidecar identity: %+v", sidecar)
	}
	if sidecar.SHA256 != snapshotSHA || sidecar.SizeBytes != snapshotSize {
		t.Fatalf("sidecar digest/size mismatch: sha=%s size=%d", sidecar.SHA256, sidecar.SizeBytes)
	}
	if !validRestoreReport(sidecar, sidecar.RestoreReport) {
		t.Fatal("product sidecar does not contain a valid restore report")
	}
	report := *sidecar.RestoreReport
	for _, table := range backupCountTables {
		if report.Tables[table] != expectedCounts[table] {
			t.Fatalf("restored %s count = %d, want %d", table, report.Tables[table], expectedCounts[table])
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	conn, err := manager.postgresConnection()
	if err != nil {
		t.Fatalf("parse product PostgreSQL connection: %v", err)
	}
	liveTables, err := manager.listScratchTables(ctx, conn, sourceDB)
	if err != nil {
		t.Fatalf("list live application tables: %v", err)
	}
	if len(report.ContentSHA256) != len(liveTables) {
		t.Fatalf("content hash table count = %d, want %d", len(report.ContentSHA256), len(liveTables))
	}
	for _, table := range liveTables {
		columns, err := manager.scratchColumns(ctx, conn, sourceDB, table)
		if err != nil {
			t.Fatalf("read live columns for %s: %v", table, err)
		}
		primaryKey, err := manager.scratchPrimaryKey(ctx, conn, sourceDB, table)
		if err != nil {
			t.Fatalf("read live primary key for %s: %v", table, err)
		}
		liveHash, err := manager.scratchTableHash(ctx, conn, sourceDB, table, columns, primaryKey)
		if err != nil {
			t.Fatalf("hash live table %s: %v", table, err)
		}
		if report.ContentSHA256[table] != liveHash {
			t.Fatalf("content hash mismatch for %s: restored=%s live=%s", table, report.ContentSHA256[table], liveHash)
		}
	}

	var migrationIDs []string
	if err := database.Table("migrations").Order("id").Pluck("id", &migrationIDs).Error; err != nil {
		t.Fatalf("read live migration history: %v", err)
	}
	if len(migrationIDs) == 0 || !slices.Equal(report.MigrationIDs, migrationIDs) {
		t.Fatalf("restored migration history does not match live schema: got=%v want=%v", report.MigrationIDs, migrationIDs)
	}
	wantFingerprint := migrationFingerprint(migrationIDs)
	liveAuditID, liveAuditHash, err := manager.verifyScratchAuditChain(ctx, conn, sourceDB)
	if err != nil {
		t.Fatalf("verify live audit chain: %v", err)
	}
	if liveAuditID == 0 || liveAuditHash == "" || report.AuditHeadID != liveAuditID || report.AuditHeadHash != liveAuditHash {
		t.Fatalf("restored audit head = (%d,%s), want (%d,%s)", report.AuditHeadID, report.AuditHeadHash, liveAuditID, liveAuditHash)
	}

	checkpoint := backupDrillCheckpoint(manager)
	if checkpoint == nil {
		t.Fatal("successful product backup did not publish a restore checkpoint")
	}
	if checkpoint.Snapshot != backupName || checkpoint.SnapshotSHA256 != snapshotSHA || checkpoint.KeyID != manager.keyID ||
		checkpoint.DBDriver != "postgres" || checkpoint.Database != sourceDB || checkpoint.ScratchDatabase != report.ScratchDatabase ||
		checkpoint.MigrationFingerprint != wantFingerprint || checkpoint.AuditHeadID != liveAuditID || checkpoint.AuditHeadHash != liveAuditHash {
		t.Fatalf("restore checkpoint identity mismatch: %+v", checkpoint)
	}
	if !backupDrillCountsEqual(checkpoint.Tables, report.Tables) || !backupDrillHashesEqual(checkpoint.ContentSHA256, report.ContentSHA256) {
		t.Fatal("restore checkpoint does not preserve verified counts and content hashes")
	}
	if ready, reason, _ := manager.postgresRestoreReadiness(time.Now()); !ready {
		t.Fatalf("successful product restore is not ready: %s", reason)
	}

	loader := backupDrillCheckpointLoader(t, database, manager.backupDir, key, publicDSN)
	if err := loader.loadRestoreCheckpoint(); err != nil {
		t.Fatalf("reconstruct durable restore checkpoint: %v", err)
	}
	loaded := backupDrillCheckpoint(loader)
	if loaded == nil || loaded.Snapshot != backupName || loaded.SnapshotSHA256 != snapshotSHA ||
		loaded.MigrationFingerprint != wantFingerprint || loaded.AuditHeadID != liveAuditID || loaded.AuditHeadHash != liveAuditHash ||
		!backupDrillCountsEqual(loaded.Tables, report.Tables) || !backupDrillHashesEqual(loaded.ContentSHA256, report.ContentSHA256) {
		t.Fatalf("durable restore checkpoint mismatch: %+v", loaded)
	}

	artifactDir := strings.TrimSpace(os.Getenv("FORGEC2_BACKUP_DRILL_ARTIFACT_DIR"))
	if artifactDir != "" {
		if err := os.MkdirAll(artifactDir, 0700); err != nil {
			t.Fatalf("create drill artifact directory: %v", err)
		}
		if err := backupDrillCopyFile(backupPath, filepath.Join(artifactDir, backupName)); err != nil {
			t.Fatalf("preserve encrypted product backup: %v", err)
		}
		if err := backupDrillCopyFile(sidecarPath, filepath.Join(artifactDir, backupName+".meta.json")); err != nil {
			t.Fatalf("preserve product sidecar: %v", err)
		}
		artifact := backupDrillArtifactReport{
			ProductBackup:        backupName,
			SnapshotSHA256:       snapshotSHA,
			SourceDatabase:       sourceDB,
			ScratchDatabase:      report.ScratchDatabase,
			MigrationFingerprint: wantFingerprint,
			KeyID:                manager.keyID,
			Tables:               report.Tables,
			ContentSHA256:        report.ContentSHA256,
			AuditHeadID:          report.AuditHeadID,
			AuditHeadHash:        report.AuditHeadHash,
		}
		data, err := json.MarshalIndent(artifact, "", "  ")
		if err != nil {
			t.Fatalf("encode drill report: %v", err)
		}
		data = append(data, '\n')
		if err := os.WriteFile(filepath.Join(artifactDir, "drill-report.json"), data, 0600); err != nil {
			t.Fatalf("write drill report: %v", err)
		}
	}

	t.Logf("product backup: %s", backupName)
	t.Logf("snapshot SHA256: %s", snapshotSHA)
	t.Logf("scratch database: %s", report.ScratchDatabase)
	t.Logf("migration fingerprint: %s", wantFingerprint)
	t.Logf("audit head: id=%d hash=%s", report.AuditHeadID, report.AuditHeadHash)
	for _, table := range backupCountTables {
		t.Logf("table %s: rows=%d content_sha256=%s", table, report.Tables[table], report.ContentSHA256[table])
	}

	t.Run("tampered sidecar rejected before restore and checkpoint", func(t *testing.T) {
		dir := t.TempDir()
		candidate := filepath.Join(dir, backupName)
		if err := backupDrillCopyFile(backupPath, candidate); err != nil {
			t.Fatal(err)
		}
		var tampered backupSidecar
		if err := json.Unmarshal(sidecarBytes, &tampered); err != nil {
			t.Fatal(err)
		}
		tampered.SHA256 = strings.Repeat("0", 64)
		if err := writeBackupSidecar(candidate+".meta.json", tampered); err != nil {
			t.Fatal(err)
		}
		server := &Server{cfg: &config.Config{}}
		server.cfg.Crypto.BackupKey = key
		if _, err := server.validatePostgresRestoreSidecar(candidate, ".fbk"); err == nil {
			t.Fatal("tampered sidecar was admitted by the product restore validator")
		}
		loader := backupDrillCheckpointLoader(t, database, dir, key, publicDSN)
		if err := loader.loadRestoreCheckpoint(); err != nil {
			t.Fatalf("load tampered checkpoint: %v", err)
		}
		if backupDrillCheckpoint(loader) != nil {
			t.Fatal("tampered sidecar published a restore checkpoint")
		}
		if ready, reason, _ := loader.postgresRestoreReadiness(time.Now()); ready || !strings.Contains(reason, "no successful") {
			t.Fatalf("tampered sidecar readiness = %v (%s)", ready, reason)
		}
	})

	t.Run("corrupted ciphertext rejected by restore and checkpoint", func(t *testing.T) {
		dir := t.TempDir()
		candidate := filepath.Join(dir, backupName)
		corrupted := append([]byte(nil), ciphertext...)
		corrupted[len(corrupted)-1] ^= 0xff
		if err := os.WriteFile(candidate, corrupted, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(candidate+".meta.json", sidecarBytes, 0600); err != nil {
			t.Fatal(err)
		}
		server := &Server{cfg: &config.Config{}}
		server.cfg.Crypto.BackupKey = key
		if _, err := server.validatePostgresRestoreSidecar(candidate, ".fbk"); err == nil {
			t.Fatal("corrupted ciphertext was admitted by the product restore validator")
		}
		file, err := os.Open(candidate)
		if err != nil {
			t.Fatal(err)
		}
		_, restoreErr := manager.restorePostgres(ctx, file, true, expectedCounts)
		_ = file.Close()
		if restoreErr == nil {
			t.Fatal("corrupted ciphertext passed the product scratch restore")
		}
		loader := backupDrillCheckpointLoader(t, database, dir, key, publicDSN)
		if err := loader.loadRestoreCheckpoint(); err != nil {
			t.Fatalf("load corrupted checkpoint: %v", err)
		}
		if backupDrillCheckpoint(loader) != nil {
			t.Fatal("corrupted ciphertext published a restore checkpoint")
		}
	})

	t.Run("empty dump rejected", func(t *testing.T) {
		encryptedEmpty, err := manager.encrypt(nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := manager.restorePostgres(ctx, bytes.NewReader(encryptedEmpty), true, expectedCounts); err == nil {
			t.Fatal("empty encrypted dump passed the product scratch restore")
		}
	})
}

func seedBackupDrillRows(t *testing.T, database *gorm.DB) {
	t.Helper()
	stamp := time.Date(2026, time.January, 2, 3, 4, 5, 123456000, time.UTC)
	err := database.Transaction(func(tx *gorm.DB) error {
		tenants := []db.Tenant{{ID: 101, Name: "drill-tenant-a", CreatedAt: stamp}, {ID: 102, Name: "drill-tenant-b", CreatedAt: stamp}}
		if err := tx.Create(&tenants).Error; err != nil {
			return err
		}
		users := []db.User{
			{ID: 501, Username: "drill-admin-a", PasswordHash: "drill-only", Role: db.RoleAdmin, TenantID: 101, IsActive: true, CreatedAt: stamp, UpdatedAt: stamp},
			{ID: 502, Username: "drill-user-b", PasswordHash: "drill-only", Role: db.RoleUser, TenantID: 102, IsActive: true, CreatedAt: stamp, UpdatedAt: stamp},
		}
		if err := tx.Create(&users).Error; err != nil {
			return err
		}
		implants := []db.Implant{
			{ID: "drill-agent-a", TenantID: 101, Hostname: "drill-host-a", Username: "operator-a", OS: "linux", Arch: "amd64", IP: "192.0.2.10", Status: "online", Notes: "representative drill agent A", LastSeen: stamp, CreatedAt: stamp, UpdatedAt: stamp},
			{ID: "drill-agent-b", TenantID: 102, Hostname: "drill-host-b", Username: "operator-b", OS: "windows", Arch: "amd64", IP: "192.0.2.11", Status: "offline", Notes: "representative drill agent B", LastSeen: stamp, CreatedAt: stamp, UpdatedAt: stamp},
		}
		if err := tx.Create(&implants).Error; err != nil {
			return err
		}
		tasks := []db.Task{
			{ID: 501, TenantID: 101, AgentID: "drill-agent-a", Type: "shell", Command: "printf drill-task-a", Shell: "sh", Status: "completed", CreatedBy: "drill-admin-a", CreatedAt: stamp, UpdatedAt: stamp},
			{ID: 502, TenantID: 102, AgentID: "drill-agent-b", Type: "shell", Command: "printf drill-task-b", Shell: "cmd", Status: "pending", CreatedBy: "drill-user-b", CreatedAt: stamp, UpdatedAt: stamp},
		}
		if err := tx.Create(&tasks).Error; err != nil {
			return err
		}
		groups := []db.AgentGroup{{ID: "drill-group-a", Name: "drill-group-a", TenantID: 101, CreatedBy: "drill-admin-a", CreatedAt: stamp, UpdatedAt: stamp}, {ID: "drill-group-b", Name: "drill-group-b", TenantID: 102, CreatedBy: "drill-user-b", CreatedAt: stamp, UpdatedAt: stamp}}
		if err := tx.Create(&groups).Error; err != nil {
			return err
		}
		tags := []db.AgentTag{{ID: "drill-tag-a", Name: "drill-tag-a", TenantID: 101, CreatedBy: "drill-admin-a", CreatedAt: stamp, UpdatedAt: stamp}, {ID: "drill-tag-b", Name: "drill-tag-b", TenantID: 102, CreatedBy: "drill-user-b", CreatedAt: stamp, UpdatedAt: stamp}}
		if err := tx.Create(&tags).Error; err != nil {
			return err
		}
		assignments := []db.AgentGroupAssignment{{AgentGroupID: "drill-group-a", ImplantID: "drill-agent-a", CreatedAt: stamp}, {AgentGroupID: "drill-group-b", ImplantID: "drill-agent-b", CreatedAt: stamp}}
		if err := tx.Create(&assignments).Error; err != nil {
			return err
		}
		tagAssignments := []db.AgentTagAssignment{{AgentTagID: "drill-tag-a", ImplantID: "drill-agent-a", CreatedAt: stamp}, {AgentTagID: "drill-tag-b", ImplantID: "drill-agent-b", CreatedAt: stamp}}
		if err := tx.Create(&tagAssignments).Error; err != nil {
			return err
		}
		listener := db.Listener{ID: 501, Name: "drill-listener", Scheme: "https", Type: "https", Host: "127.0.0.1", Port: 8443, Enabled: false, Status: "stopped", TenantID: 101, CreatedAt: stamp, UpdatedAt: stamp}
		if err := tx.Create(&listener).Error; err != nil {
			return err
		}

		var head db.AuditLog
		if err := tx.Order("id DESC").Limit(1).Find(&head).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		previous := head.EntryHash
		auditRows := []db.AuditLog{
			{User: "drill-admin-a", Action: "drill_seed", Resource: "tenant", AgentID: "drill-agent-a", TenantID: 101, IP: "192.0.2.20", Success: true, Details: "tenant A seed", CreatedAt: stamp},
			{User: "drill-user-b", Action: "drill_seed", Resource: "tenant", AgentID: "drill-agent-b", TenantID: 102, IP: "192.0.2.21", Success: true, Details: "tenant B seed", CreatedAt: stamp.Add(time.Second)},
			{User: "system", Action: "backup_drill", Resource: "database", TenantID: 101, IP: "127.0.0.1", Success: true, Details: "representative audit head", CreatedAt: stamp.Add(2 * time.Second)},
		}
		for i := range auditRows {
			auditRows[i].PrevHash = previous
			auditRows[i].EntryHash = auditchain.Hash(auditRows[i].User, auditRows[i].Action, auditRows[i].Resource, auditRows[i].AgentID, auditRows[i].IP, auditRows[i].Success, auditRows[i].Error, auditRows[i].Details)
			previous = auditRows[i].EntryHash
		}
		return tx.Create(&auditRows).Error
	})
	if err != nil {
		t.Fatalf("seed representative drill rows: %v", err)
	}
}

func backupDrillCheckpoint(manager *BackupManager) *RestoreCheckpoint {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	if manager.checkpoint == nil {
		return nil
	}
	checkpoint := *manager.checkpoint
	return &checkpoint
}

func backupDrillCheckpointLoader(t *testing.T, database *gorm.DB, dir, key, dsn string) *BackupManager {
	t.Helper()
	manager, err := NewBackupManager(database, "", dir, key)
	if err != nil {
		t.Fatalf("NewBackupManager for checkpoint validation: %v", err)
	}
	if err := manager.SetPostgresDSN(dsn); err != nil {
		t.Fatalf("SetPostgresDSN for checkpoint validation: %v", err)
	}
	return manager
}

func backupDrillDSNWithSearchPath(dsn, schema string) (string, error) {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		parsed, err := url.Parse(dsn)
		if err != nil {
			return "", err
		}
		query := parsed.Query()
		query.Set("search_path", schema)
		parsed.RawQuery = query.Encode()
		return parsed.String(), nil
	}
	if strings.Contains(dsn, "search_path=") {
		return "", fmt.Errorf("drill DSN must not set search_path")
	}
	return dsn + " search_path=" + schema, nil
}

func backupDrillCopyFile(source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func backupDrillCountsEqual(left, right map[string]int64) bool {
	if len(left) != len(right) {
		return false
	}
	for table, count := range left {
		other, ok := right[table]
		if !ok || other != count {
			return false
		}
	}
	return true
}

func backupDrillHashesEqual(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for table, digest := range left {
		other, ok := right[table]
		if !ok || other != digest {
			return false
		}
	}
	return true
}
