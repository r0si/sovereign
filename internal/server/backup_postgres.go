package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/r0si/sovereign/internal/auditchain"
)

const (
	postgresBackupFormat   = "pg_dump_custom"
	postgresRestoreMaxAge  = 8 * 24 * time.Hour
	postgresCommandTimeout = 30 * time.Minute
)

var backupCountTables = []string{"users", "implants", "tasks", "tenants", "agent_groups", "agent_tags"}

// backupCommandRunner and backupLookPathFunc are deliberately small seams. The
// production implementation shells out; tests can exercise the complete backup
// and scratch-restore protocol without PostgreSQL client tools or a server.
type backupCommandRunner func(ctx context.Context, name string, args, env []string) ([]byte, error)
type backupLookPathFunc func(string) (string, error)

// RestoreReport describes the database that was actually loaded into the
// disposable scratch database. It never asserts that the live database changed.
type RestoreReport struct {
	ScratchDatabase string            `json:"scratch_database"`
	Tables          map[string]int64  `json:"tables"`
	ContentSHA256   map[string]string `json:"content_sha256"`
	AuditHeadID     uint              `json:"audit_head_id"`
	AuditHeadHash   string            `json:"audit_head_hash"`
	MigrationIDs    []string          `json:"migration_ids"`
	ServerVersion   string            `json:"server_version,omitempty"`
}

// RestoreCheckpoint is the durable, non-secret evidence admitted by /ready and
// by deployment tooling. It is reconstructed from the newest valid sidecar.
type RestoreCheckpoint struct {
	Version              int               `json:"version"`
	DrillID              string            `json:"drill_id"`
	Snapshot             string            `json:"snapshot"`
	SnapshotSHA256       string            `json:"snapshot_sha256"`
	KeyID                string            `json:"key_id"`
	DBDriver             string            `json:"db_driver"`
	Database             string            `json:"database"`
	ScratchDatabase      string            `json:"scratch_database"`
	ServerVersion        string            `json:"server_version"`
	MigrationFingerprint string            `json:"migration_fingerprint"`
	VerifiedAt           time.Time         `json:"verified_at"`
	Tables               map[string]int64  `json:"tables"`
	ContentSHA256        map[string]string `json:"content_sha256"`
	AuditHeadID          uint              `json:"audit_head_id"`
	AuditHeadHash        string            `json:"audit_head_hash"`
}

type postgresConnection struct {
	config *pgconn.Config
	env    []string
}

// SetPostgresDSN validates and installs the production connection string. The
// password is retained only by pgconn's parsed config and is passed to child
// tools through PGPASSWORD, never through argv or logs.
func (bm *BackupManager) SetPostgresDSN(dsn string) error {
	if _, err := parsePostgresConnection(dsn); err != nil {
		return err
	}
	bm.mu.Lock()
	bm.postgresDSN = dsn
	bm.mu.Unlock()
	return nil
}

func parsePostgresConnection(dsn string) (*postgresConnection, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("PostgreSQL backup requires database.dsn")
	}
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL database.dsn")
	}
	if cfg.User == "" || cfg.Database == "" {
		return nil, errors.New("PostgreSQL database.dsn must specify a user and database")
	}
	if cfg.Port == 0 {
		cfg.Port = 5432
	}
	env := []string{"PGPASSWORD=" + cfg.Password}
	if value := cfg.RuntimeParams["sslmode"]; value != "" {
		env = append(env, "PGSSLMODE="+value)
	}
	if value := cfg.RuntimeParams["sslrootcert"]; value != "" {
		env = append(env, "PGSSLROOTCERT="+value)
	}
	if value := cfg.RuntimeParams["sslcert"]; value != "" {
		env = append(env, "PGSSLCERT="+value)
	}
	if value := cfg.RuntimeParams["sslkey"]; value != "" {
		env = append(env, "PGSSLKEY="+value)
	}
	if value := cfg.RuntimeParams["connect_timeout"]; value != "" {
		env = append(env, "PGCONNECT_TIMEOUT="+value)
	}
	return &postgresConnection{config: cfg, env: env}, nil
}

func (bm *BackupManager) postgresConnection() (*postgresConnection, error) {
	bm.mu.Lock()
	dsn := bm.postgresDSN
	bm.mu.Unlock()
	if dsn == "" {
		return nil, errors.New("PostgreSQL backup requires database.dsn")
	}
	return parsePostgresConnection(dsn)
}

func postgresToolEnvName(tool string) string {
	switch tool {
	case "pg_dump":
		return "FORGEC2_PG_DUMP"
	case "pg_restore":
		return "FORGEC2_PG_RESTORE"
	case "createdb":
		return "FORGEC2_CREATEDB"
	case "dropdb":
		return "FORGEC2_DROPDB"
	case "psql":
		return "FORGEC2_PSQL"
	default:
		return ""
	}
}

func (bm *BackupManager) resolveTool(tool string) (string, error) {
	if envName := postgresToolEnvName(tool); envName != "" {
		if path := strings.TrimSpace(os.Getenv(envName)); path != "" {
			return path, nil
		}
	}
	lookPath := bm.lookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	path, err := lookPath(tool)
	if err != nil {
		return "", fmt.Errorf("PostgreSQL client tool %s is unavailable: %w", tool, err)
	}
	return path, nil
}

func (bm *BackupManager) validatePostgresTools() error {
	if _, err := bm.postgresConnection(); err != nil {
		return err
	}
	for _, tool := range []string{"pg_dump", "pg_restore", "createdb", "dropdb", "psql"} {
		if _, err := bm.resolveTool(tool); err != nil {
			return err
		}
	}
	return nil
}

func mergeEnvironment(base, overrides []string) []string {
	values := make(map[string]string, len(base)+len(overrides))
	order := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if _, exists := values[key]; !exists {
			order = append(order, key)
		}
		values[key] = entry
	}
	for _, entry := range overrides {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if _, exists := values[key]; !exists {
			order = append(order, key)
		}
		values[key] = entry
	}
	out := make([]string, 0, len(order))
	for _, key := range order {
		out = append(out, values[key])
	}
	return out
}

func (bm *BackupManager) runTool(ctx context.Context, tool string, args, env []string) ([]byte, error) {
	path, err := bm.resolveTool(tool)
	if err != nil {
		return nil, err
	}
	run := bm.commandRunner
	if run == nil {
		run = func(ctx context.Context, name string, args, env []string) ([]byte, error) {
			cmd := exec.CommandContext(ctx, name, args...)
			cmd.Env = mergeEnvironment(os.Environ(), env)
			output, err := cmd.CombinedOutput()
			if err != nil {
				// Client stderr is intentionally omitted: it can echo connection
				// details, and the caller already receives the failing tool name.
				return nil, fmt.Errorf("%s exited unsuccessfully: %w", filepath.Base(name), err)
			}
			return output, nil
		}
	}
	output, err := run(ctx, path, args, mergeEnvironment(os.Environ(), env))
	if err != nil {
		return nil, fmt.Errorf("%s failed: %w", tool, err)
	}
	return output, nil
}

func postgresConnectionArgs(conn *postgresConnection, database string) []string {
	return []string{
		"--host", conn.config.Host,
		"--port", strconv.Itoa(int(conn.config.Port)),
		"--username", conn.config.User,
		"--dbname", database,
	}
}

func maintenanceConnectionArgs(conn *postgresConnection) []string {
	return []string{
		"--host", conn.config.Host,
		"--port", strconv.Itoa(int(conn.config.Port)),
		"--username", conn.config.User,
		"--maintenance-db", "postgres",
	}
}

func (bm *BackupManager) liveBackupCounts(ctx context.Context) (map[string]int64, error) {
	counts := make(map[string]int64, len(backupCountTables))
	for _, table := range backupCountTables {
		var count int64
		if err := bm.db.WithContext(ctx).Table(table).Count(&count).Error; err != nil {
			return nil, fmt.Errorf("count live backup table %s: %w", table, err)
		}
		counts[table] = count
	}
	return counts, nil
}

func equalRowCounts(expected, actual map[string]int64) error {
	for _, table := range backupCountTables {
		got, ok := actual[table]
		if !ok || got < 0 {
			return fmt.Errorf("restored database is missing a valid row count for %s", table)
		}
		if expected == nil {
			continue
		}
		want, ok := expected[table]
		if !ok {
			return fmt.Errorf("backup baseline is missing row count for %s", table)
		}
		if got != want {
			return fmt.Errorf("restore row-count mismatch for %s: snapshot=%d restored=%d", table, want, got)
		}
	}
	return nil
}

func (bm *BackupManager) createPostgresBackup() (string, int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), postgresCommandTimeout)
	defer cancel()
	conn, err := bm.postgresConnection()
	if err != nil {
		return "", 0, err
	}
	started := time.Now().UTC()
	before, err := bm.liveBackupCounts(ctx)
	if err != nil {
		return "", 0, err
	}

	dump, err := os.CreateTemp(bm.backupDir, ".sovereign-pg-dump-*.tmp")
	if err != nil {
		return "", 0, fmt.Errorf("create PostgreSQL dump temp file: %w", err)
	}
	dumpPath := dump.Name()
	defer os.Remove(dumpPath)
	if err := dump.Close(); err != nil {
		return "", 0, err
	}

	versionOutput, err := bm.runTool(ctx, "pg_dump", []string{"--version"}, conn.env)
	if err != nil {
		return "", 0, err
	}
	dumpArgs := []string{
		"-Fc", "--no-owner", "--no-privileges", "--file", dumpPath,
		"--host", conn.config.Host,
		"--port", strconv.Itoa(int(conn.config.Port)),
		"--username", conn.config.User,
		"--dbname", conn.config.Database,
	}
	if _, err := bm.runTool(ctx, "pg_dump", dumpArgs, conn.env); err != nil {
		return "", 0, err
	}
	after, err := bm.liveBackupCounts(ctx)
	if err != nil {
		return "", 0, err
	}
	if err := equalRowCounts(before, after); err != nil {
		return "", 0, fmt.Errorf("live database changed during pg_dump: %w", err)
	}

	plaintext, err := os.ReadFile(dumpPath)
	if err != nil {
		return "", 0, fmt.Errorf("read PostgreSQL dump: %w", err)
	}
	encrypted, err := bm.encrypt(plaintext)
	if err != nil {
		return "", 0, fmt.Errorf("encrypt PostgreSQL dump: %w", err)
	}
	backupPath := bm.nextBackupPath()
	if err := writeFileAtomic(backupPath, encrypted, 0600); err != nil {
		return "", 0, fmt.Errorf("finalize PostgreSQL backup: %w", err)
	}
	failed := true
	defer func() {
		if failed {
			_ = os.Remove(backupPath)
			_ = os.Remove(backupPath + ".meta.json")
		}
	}()

	// Verify the exact encrypted artefact, not merely the temporary dump.
	encryptedFile, err := os.Open(backupPath)
	if err != nil {
		return "", 0, err
	}
	report, restoreErr := bm.restorePostgres(ctx, encryptedFile, true, before)
	_ = encryptedFile.Close()
	bm.noteRestoreResult(restoreErr)
	if restoreErr != nil {
		return "", 0, restoreErr
	}

	completed := time.Now().UTC()
	digest := sha256.Sum256(encrypted)
	meta := backupSidecar{Version: "fbk1", KeyID: bm.keyID, DBDriver: "postgres"}
	if bm.Sidecar != nil {
		meta = bm.Sidecar()
	}
	meta.Version = "fbk1"
	meta.KeyID = bm.keyID
	meta.DBDriver = "postgres"
	meta.Format = postgresBackupFormat
	meta.PgDumpVersion = strings.TrimSpace(string(versionOutput))
	meta.StartedAt = started.Format(time.RFC3339Nano)
	meta.CompletedAt = completed.Format(time.RFC3339Nano)
	meta.RestoredAt = completed.Format(time.RFC3339Nano)
	meta.DurationSeconds = completed.Sub(started).Seconds()
	meta.SizeBytes = int64(len(encrypted))
	meta.SHA256 = hex.EncodeToString(digest[:])
	meta.RowCounts = before
	meta.RestoreReport = &report
	if err := writeBackupSidecar(backupPath+".meta.json", meta); err != nil {
		return "", 0, fmt.Errorf("write PostgreSQL backup sidecar: %w", err)
	}
	bm.setCheckpoint(filepath.Base(backupPath), meta.SHA256, meta, report)
	failed = false
	bm.cleanupOldBackups()
	slog.Info("PostgreSQL backup completed and scratch restore verified", "file", backupPath, "size", len(encrypted), "duration", completed.Sub(started))
	return filepath.Base(backupPath), int64(len(encrypted)), nil
}

func newScratchDatabaseName() (string, error) {
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("sovereign_restore_%s_%s", time.Now().UTC().Format("20060102T150405"), hex.EncodeToString(suffix[:])), nil
}

func (bm *BackupManager) restorePostgres(ctx context.Context, src io.Reader, encrypted bool, expected map[string]int64) (report RestoreReport, retErr error) {
	conn, err := bm.postgresConnection()
	if err != nil {
		return report, err
	}
	dump, err := os.CreateTemp(bm.backupDir, ".sovereign-restore-*.dump")
	if err != nil {
		return report, fmt.Errorf("create protected restore dump: %w", err)
	}
	dumpPath := dump.Name()
	defer os.Remove(dumpPath)
	if encrypted {
		ciphertext, readErr := io.ReadAll(src)
		if readErr != nil {
			_ = dump.Close()
			return report, errors.New("failed to read encrypted PostgreSQL backup")
		}
		plaintext, decryptErr := bm.decryptWithKey(ciphertext, bm.key)
		if decryptErr != nil {
			_ = dump.Close()
			return report, errors.New("failed to decrypt PostgreSQL backup (key mismatch or corrupt file)")
		}
		if _, writeErr := dump.Write(plaintext); writeErr != nil {
			_ = dump.Close()
			return report, fmt.Errorf("write decrypted PostgreSQL dump: %w", writeErr)
		}
	} else if _, err := io.Copy(dump, src); err != nil {
		_ = dump.Close()
		return report, fmt.Errorf("write PostgreSQL restore dump: %w", err)
	}
	if err := dump.Sync(); err != nil {
		_ = dump.Close()
		return report, err
	}
	if err := dump.Close(); err != nil {
		return report, err
	}

	scratch, err := newScratchDatabaseName()
	if err != nil {
		return report, fmt.Errorf("allocate scratch database name: %w", err)
	}
	// The random name is disposable. Attempt cleanup even when createdb failed:
	// a client timeout can leave a database created server-side.
	defer func() {
		dropCtx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		dropArgs := append(maintenanceConnectionArgs(conn), scratch)
		if _, dropErr := bm.runTool(dropCtx, "dropdb", dropArgs, conn.env); dropErr != nil {
			retErr = errors.Join(retErr, fmt.Errorf("drop scratch database %s: %w", scratch, dropErr))
		}
	}()

	createArgs := append(maintenanceConnectionArgs(conn), scratch)
	if _, err := bm.runTool(ctx, "createdb", createArgs, conn.env); err != nil {
		return report, fmt.Errorf("create scratch database (configured role needs CREATEDB): %w", err)
	}
	restoreArgs := []string{"--clean", "--if-exists", "--no-owner", "--no-privileges", "--exit-on-error", "--single-transaction"}
	restoreArgs = append(restoreArgs, postgresConnectionArgs(conn, scratch)...)
	restoreArgs = append(restoreArgs, dumpPath)
	if _, err := bm.runTool(ctx, "pg_restore", restoreArgs, conn.env); err != nil {
		return report, fmt.Errorf("pg_restore into scratch database: %w", err)
	}

	tables, err := bm.listScratchTables(ctx, conn, scratch)
	if err != nil {
		return report, err
	}
	counts, err := bm.scratchTableCounts(ctx, conn, scratch, tables)
	if err != nil {
		return report, err
	}
	if err := equalRowCounts(expected, counts); err != nil {
		return report, err
	}
	return bm.buildRestoreReport(ctx, conn, scratch, tables, counts)
}

func (bm *BackupManager) psql(ctx context.Context, conn *postgresConnection, database, separator, query string) ([]byte, error) {
	args := []string{"-X", "--no-psqlrc", "-qAt", "-v", "ON_ERROR_STOP=1", "-F", separator}
	args = append(args, postgresConnectionArgs(conn, database)...)
	args = append(args, "-c", query)
	output, err := bm.runTool(ctx, "psql", args, conn.env)
	if err != nil {
		return nil, err
	}
	return normalizePsqlRows(output), nil
}

// normalizePsqlRows strips the CRLF that Windows psql writes.
//
// The scratch-restore verification splits this output on "\n" and compares the
// last field of each row verbatim (an audit row's entry_hash, a table's row
// count). On Windows every line ended with "\r", so those comparisons could never
// match: the drill reported "restored audit entry hash mismatch at row 1" for a
// perfectly restored database and /ready stayed 503 on every Windows deployment.
func normalizePsqlRows(output []byte) []byte {
	return bytes.ReplaceAll(output, []byte("\r\n"), []byte("\n"))
}

func (bm *BackupManager) listScratchTables(ctx context.Context, conn *postgresConnection, scratch string) ([]string, error) {
	query := `SELECT table_name FROM information_schema.tables WHERE table_schema='public' AND table_type='BASE TABLE' ORDER BY table_name`
	output, err := bm.psql(ctx, conn, scratch, "\n", query)
	if err != nil {
		return nil, fmt.Errorf("list restored tables: %w", err)
	}
	var tables []string
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		if table := strings.TrimSpace(line); table != "" {
			tables = append(tables, table)
		}
	}
	if len(tables) == 0 {
		return nil, errors.New("restored scratch database contains no application tables")
	}
	return tables, nil
}

func quotePostgresIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func (bm *BackupManager) scratchTableCounts(ctx context.Context, conn *postgresConnection, scratch string, tables []string) (map[string]int64, error) {
	var query strings.Builder
	query.WriteString("SELECT '")
	for i, table := range tables {
		if i > 0 {
			query.WriteString(" UNION ALL SELECT '")
		}
		query.WriteString(strings.ReplaceAll(table, "'", "''"))
		query.WriteString("', count(*) FROM public.")
		query.WriteString(quotePostgresIdentifier(table))
	}
	output, err := bm.psql(ctx, conn, scratch, "|", query.String())
	if err != nil {
		return nil, fmt.Errorf("count restored tables: %w", err)
	}
	counts := make(map[string]int64, len(tables))
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		name, value, ok := strings.Cut(strings.TrimSpace(line), "|")
		if !ok {
			return nil, errors.New("malformed restored table-count response")
		}
		count, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid restored count for %s", name)
		}
		counts[name] = count
	}
	return counts, nil
}

type scratchColumn struct {
	name     string
	dataType string
	udtName  string
}

func (bm *BackupManager) scratchColumns(ctx context.Context, conn *postgresConnection, scratch, table string) ([]scratchColumn, error) {
	query := `SELECT column_name,data_type,udt_name FROM information_schema.columns WHERE table_schema='public' AND table_name='` +
		strings.ReplaceAll(table, "'", "''") + `' ORDER BY ordinal_position`
	output, err := bm.psql(ctx, conn, scratch, "|", query)
	if err != nil {
		return nil, fmt.Errorf("read restored columns for %s: %w", table, err)
	}
	var columns []scratchColumn
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) != 3 {
			return nil, fmt.Errorf("malformed column metadata for %s", table)
		}
		columns = append(columns, scratchColumn{name: parts[0], dataType: parts[1], udtName: parts[2]})
	}
	if len(columns) == 0 {
		return nil, fmt.Errorf("restored table %s has no columns", table)
	}
	return columns, nil
}

func (bm *BackupManager) scratchPrimaryKey(ctx context.Context, conn *postgresConnection, scratch, table string) ([]string, error) {
	literal := "'public." + strings.ReplaceAll(table, "'", "''") + "'::regclass"
	query := `SELECT a.attname FROM pg_index i JOIN pg_attribute a ON a.attrelid=i.indrelid AND a.attnum=ANY(i.indkey) ` +
		`JOIN unnest(i.indkey) WITH ORDINALITY AS k(attnum,ord) ON k.attnum=a.attnum ` +
		`WHERE i.indrelid=` + literal + ` AND i.indisprimary ORDER BY k.ord`
	output, err := bm.psql(ctx, conn, scratch, "\n", query)
	if err != nil {
		return nil, fmt.Errorf("read restored primary key for %s: %w", table, err)
	}
	var keys []string
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		if key := strings.TrimSpace(line); key != "" {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("restored table %s has no primary key for deterministic hashing", table)
	}
	return keys, nil
}

func canonicalTimeSQL(column string) string {
	base := "to_char((" + column + ") AT TIME ZONE 'UTC', 'YYYY-MM-DD\"T\"HH24:MI:SS')"
	fraction := "to_char((" + column + ") AT TIME ZONE 'UTC', 'YYYY-MM-DD\"T\"HH24:MI:SS.US')"
	return "CASE WHEN extract(microsecond FROM " + column + ") = 0 THEN " + base + " ELSE regexp_replace(" + fraction + ", '0+$', '') END"
}

func canonicalColumnSQL(column scratchColumn) (expression string, binary bool) {
	quoted := quotePostgresIdentifier(column.name)
	switch column.dataType {
	case "bytea":
		return "encode(" + quoted + ", 'hex')", true
	case "boolean":
		return "CASE WHEN " + quoted + " THEN '1' ELSE '0' END", false
	case "timestamp without time zone", "timestamp with time zone":
		return canonicalTimeSQL(quoted), false
	default:
		return quoted + "::text", false
	}
}

func (bm *BackupManager) scratchTableHash(ctx context.Context, conn *postgresConnection, scratch, table string, columns []scratchColumn, primaryKey []string) (string, error) {
	parts := make([]string, 0, len(columns))
	for _, column := range columns {
		canonical, binary := canonicalColumnSQL(column)
		quoted := quotePostgresIdentifier(column.name)
		var encoded string
		if binary {
			encoded = "'01' || lpad(to_hex(octet_length(" + quoted + ")),16,'0') || encode(" + quoted + ", 'hex')"
		} else {
			encoded = "'01' || lpad(to_hex(octet_length(convert_to(" + canonical + ",'UTF8'))),16,'0') || encode(convert_to(" + canonical + ",'UTF8'),'hex')"
		}
		parts = append(parts, "CASE WHEN "+quoted+" IS NULL THEN '00' ELSE "+encoded+" END")
	}
	order := make([]string, 0, len(primaryKey))
	for _, key := range primaryKey {
		order = append(order, quotePostgresIdentifier(key))
	}
	query := "SELECT " + strings.Join(parts, " || ") + " FROM public." + quotePostgresIdentifier(table) + " ORDER BY " + strings.Join(order, ",")
	output, err := bm.psql(ctx, conn, scratch, "\n", query)
	if err != nil {
		return "", fmt.Errorf("hash restored table %s: %w", table, err)
	}
	hash := sha256.New()
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line == `\.` {
			continue
		}
		row, err := hex.DecodeString(line)
		if err != nil {
			return "", fmt.Errorf("malformed canonical row hash input for %s", table)
		}
		_, _ = hash.Write(row)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func decodeHexField(value string) (string, error) {
	decoded, err := hex.DecodeString(value)
	if err != nil {
		return "", err
	}
	return string(decoded), nil
}

func (bm *BackupManager) verifyScratchAuditChain(ctx context.Context, conn *postgresConnection, scratch string) (uint, string, error) {
	query := `SELECT id,success::int,encode(convert_to("user",'UTF8'),'hex'),encode(convert_to(action,'UTF8'),'hex'),` +
		`encode(convert_to(resource,'UTF8'),'hex'),encode(convert_to(agent_id,'UTF8'),'hex'),encode(convert_to(ip,'UTF8'),'hex'),` +
		`encode(convert_to(error,'UTF8'),'hex'),encode(convert_to(details,'UTF8'),'hex'),prev_hash,entry_hash FROM audit_logs ORDER BY id`
	output, err := bm.psql(ctx, conn, scratch, "\t", query)
	if err != nil {
		return 0, "", fmt.Errorf("read restored audit chain: %w", err)
	}
	var headID uint
	var headHash, previous string
	for lineNumber, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 11 {
			return 0, "", fmt.Errorf("malformed restored audit row %d", lineNumber+1)
		}
		id, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil || id == 0 {
			return 0, "", errors.New("invalid restored audit row id")
		}
		success := fields[1] == "1"
		values := make([]string, 7)
		for i := range values {
			values[i], err = decodeHexField(fields[i+2])
			if err != nil {
				return 0, "", errors.New("invalid restored audit text encoding")
			}
		}
		prevHash, entryHash := fields[9], fields[10]
		if lineNumber > 0 && prevHash != previous {
			return 0, "", fmt.Errorf("restored audit chain is discontinuous at row %d", id)
		}
		if want := auditchain.Hash(values[0], values[1], values[2], values[3], values[4], success, values[5], values[6]); entryHash != want {
			return 0, "", fmt.Errorf("restored audit entry hash mismatch at row %d", id)
		}
		headID, headHash, previous = uint(id), entryHash, entryHash
	}
	return headID, headHash, nil
}

func (bm *BackupManager) buildRestoreReport(ctx context.Context, conn *postgresConnection, scratch string, tables []string, counts map[string]int64) (RestoreReport, error) {
	report := RestoreReport{
		ScratchDatabase: scratch,
		Tables:          counts,
		ContentSHA256:   make(map[string]string, len(tables)),
	}
	for _, table := range tables {
		columns, err := bm.scratchColumns(ctx, conn, scratch, table)
		if err != nil {
			return report, err
		}
		primaryKey, err := bm.scratchPrimaryKey(ctx, conn, scratch, table)
		if err != nil {
			return report, err
		}
		digest, err := bm.scratchTableHash(ctx, conn, scratch, table, columns, primaryKey)
		if err != nil {
			return report, err
		}
		report.ContentSHA256[table] = digest
	}
	versionOutput, err := bm.psql(ctx, conn, scratch, "\n", "SHOW server_version")
	if err != nil {
		return report, fmt.Errorf("read restored server version: %w", err)
	}
	report.ServerVersion = strings.TrimSpace(string(versionOutput))
	migrationOutput, err := bm.psql(ctx, conn, scratch, "\n", "SELECT id FROM migrations ORDER BY id")
	if err != nil {
		return report, fmt.Errorf("read restored migration IDs: %w", err)
	}
	for _, id := range strings.Split(strings.TrimSpace(string(migrationOutput)), "\n") {
		if id = strings.TrimSpace(id); id != "" {
			report.MigrationIDs = append(report.MigrationIDs, id)
		}
	}
	if len(report.MigrationIDs) == 0 {
		return report, errors.New("restored scratch database has no migration history")
	}
	report.AuditHeadID, report.AuditHeadHash, err = bm.verifyScratchAuditChain(ctx, conn, scratch)
	if err != nil {
		return report, err
	}
	return report, nil
}

func sha256File(path string) (string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hash.Sum(nil)), size, nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".atomic-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err == nil {
		return nil
	}
	// Windows does not replace an existing destination with os.Rename. Keep a
	// rollback copy so metadata updates never destroy the previous sidecar.
	previous := path + ".old"
	_ = os.Remove(previous)
	if err := os.Rename(path, previous); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Rename(previous, path)
		return err
	}
	_ = os.Remove(previous)
	return nil
}

func writeBackupSidecar(path string, meta backupSidecar) error {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data, 0600)
}

func cloneCounts(in map[string]int64) map[string]int64 {
	out := make(map[string]int64, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func cloneHashes(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func migrationFingerprint(ids []string) string {
	ordered := append([]string(nil), ids...)
	sort.Strings(ordered)
	hash := sha256.Sum256([]byte(strings.Join(ordered, "\x00")))
	return hex.EncodeToString(hash[:])
}

func (bm *BackupManager) setCheckpoint(snapshot, snapshotSHA string, meta backupSidecar, report RestoreReport) {
	conn, err := bm.postgresConnection()
	if err != nil {
		bm.noteRestoreResult(err)
		return
	}
	verified := time.Now().UTC()
	if parsed, err := time.Parse(time.RFC3339Nano, meta.RestoredAt); err == nil {
		verified = parsed
	} else if parsed, err := time.Parse(time.RFC3339Nano, meta.CompletedAt); err == nil {
		verified = parsed
	}
	checkpoint := &RestoreCheckpoint{
		Version:              1,
		DrillID:              "restore-" + snapshotSHA[:min(12, len(snapshotSHA))],
		Snapshot:             snapshot,
		SnapshotSHA256:       snapshotSHA,
		KeyID:                meta.KeyID,
		DBDriver:             "postgres",
		Database:             conn.config.Database,
		ScratchDatabase:      report.ScratchDatabase,
		ServerVersion:        meta.ServerVersion,
		MigrationFingerprint: migrationFingerprint(report.MigrationIDs),
		VerifiedAt:           verified,
		Tables:               cloneCounts(report.Tables),
		ContentSHA256:        cloneHashes(report.ContentSHA256),
		AuditHeadID:          report.AuditHeadID,
		AuditHeadHash:        report.AuditHeadHash,
	}
	if report.ServerVersion != "" {
		checkpoint.ServerVersion = report.ServerVersion
	}
	bm.mu.Lock()
	bm.checkpoint = checkpoint
	bm.mu.Unlock()
}

func validRestoreReport(meta backupSidecar, report *RestoreReport) bool {
	if report == nil || report.ScratchDatabase == "" || len(report.ContentSHA256) < len(backupCountTables) {
		return false
	}
	for _, table := range backupCountTables {
		if _, ok := report.Tables[table]; !ok {
			return false
		}
		if report.ContentSHA256[table] == "" {
			return false
		}
		if count, ok := meta.RowCounts[table]; !ok || report.Tables[table] != count {
			return false
		}
	}
	return len(report.MigrationIDs) > 0
}

func (bm *BackupManager) loadRestoreCheckpoint() error {
	entries, err := os.ReadDir(bm.backupDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var newest backupSidecar
	var newestPath, newestSHA string
	var newestAt time.Time
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".fbk.meta.json") {
			continue
		}
		metaPath := filepath.Join(bm.backupDir, entry.Name())
		data, err := os.ReadFile(metaPath)
		if err != nil {
			continue
		}
		var meta backupSidecar
		if err := json.Unmarshal(data, &meta); err != nil || meta.Format != postgresBackupFormat || meta.DBDriver != "postgres" ||
			meta.KeyID != bm.keyID || !validRestoreReport(meta, meta.RestoreReport) {
			continue
		}
		backupPath := strings.TrimSuffix(metaPath, ".meta.json")
		digest, size, err := sha256File(backupPath)
		if err != nil || meta.SHA256 != digest || meta.SizeBytes != size {
			continue
		}
		verified := meta.RestoredAt
		if verified == "" {
			verified = meta.CompletedAt
		}
		at, err := time.Parse(time.RFC3339Nano, verified)
		if err != nil || (!newestAt.IsZero() && !at.After(newestAt)) {
			continue
		}
		newest, newestPath, newestSHA, newestAt = meta, backupPath, digest, at
	}
	if newestAt.IsZero() {
		return nil
	}
	bm.setCheckpoint(filepath.Base(newestPath), newestSHA, newest, *newest.RestoreReport)
	return nil
}

func (bm *BackupManager) postgresRestoreReadiness(now time.Time) (bool, string, float64) {
	bm.mu.Lock()
	checkpoint := bm.checkpoint
	var copyCheckpoint RestoreCheckpoint
	if checkpoint != nil {
		copyCheckpoint = *checkpoint
	}
	bm.mu.Unlock()
	if checkpoint == nil {
		return false, "no successful PostgreSQL scratch restore checkpoint", 0
	}
	age := now.Sub(copyCheckpoint.VerifiedAt)
	if age < 0 {
		age = 0
	}
	if age > postgresRestoreMaxAge {
		return false, "latest successful PostgreSQL scratch restore is older than 8 days", age.Seconds()
	}
	return true, "ok", age.Seconds()
}
