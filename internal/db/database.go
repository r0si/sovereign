package db

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/glebarez/sqlite"

	"github.com/r0si/zshell/internal/config"
)

// lockAwareLogger wraps a GORM logger so database errors are surfaced
// through slog even when GORM runs in Silent mode, where statement errors
// would otherwise be swallowed.
type lockAwareLogger struct {
	logger.Interface
}

// Trace intercepts statement execution errors before the wrapped logger
// applies its (possibly Silent) log level filter.
func (l lockAwareLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	if err != nil {
		// A missing row is not a statement failure: First on an optional row
		// (kill_switches, server_configs, ...) returns gorm.ErrRecordNotFound,
		// and logging that as an ERROR made an empty fresh database look
		// broken on every boot.
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			sql, rows := fc()
			slog.Error("Database statement error", "error", err, "sql", sql, "rows", rows)
		}
	}
	l.Interface.Trace(ctx, begin, fc, err)
}

// Error surfaces errors reported through the logger's Error path.
func (l lockAwareLogger) Error(ctx context.Context, msg string, data ...interface{}) {
	for _, d := range data {
		if e, ok := d.(error); ok {
			slog.Error(msg, "error", e)
			return
		}
	}
	l.Interface.Error(ctx, msg, data...)
}

// execMigration runs a migration SQL statement. Duplicate column/index errors are
// expected during migrations and are ignored; every other failure is RECORDED so the
// runner can refuse to mark the migration applied (see migration_failures.go).
func execMigration(db *gorm.DB, sql, label string) {
	err := db.Exec(sql).Error
	if err == nil || isMigrationIgnorable(err) {
		return
	}
	// Schema migrations run BEFORE AutoMigrate, so an ALTER for a table that this
	// installation does not have yet is expected on a legacy upgrade: AutoMigrate creates
	// the table from the model, columns included. Skip those, but keep recording a
	// "no such table" for a table that DOES exist, which is the mis-ordered DDL the
	// classification was written for.
	if strings.Contains(err.Error(), "does not exist") || strings.Contains(err.Error(), "no such table") {
		if table := migrationTargetTable(sql); table != "" && !db.Migrator().HasTable(table) {
			slog.Debug("Migration targets a table AutoMigrate will create", "label", label, "table", table)
			return
		}
	}
	noteMigrationFailure(label, err)
}

// migrationTargetTable extracts the table a migration statement refers to, so the
// "not created yet" case can be told apart from a genuine ordering bug.
func migrationTargetTable(sql string) string {
	up := strings.ToUpper(strings.TrimSpace(sql))
	for _, marker := range []string{"ALTER TABLE ", " ON ", " INTO ", " FROM "} {
		if i := strings.Index(up, marker); i >= 0 {
			rest := strings.TrimSpace(sql[i+len(marker):])
			if f := strings.Fields(rest); len(f) > 0 {
				name := strings.Trim(f[0], "`\"[];,")
				// "ON tasks(status)" -> "tasks": an index or column list must not leak into
				// the table name.
				if j := strings.IndexAny(name, "(;,"); j > 0 {
					name = name[:j]
				}
				if name != "" && !strings.HasPrefix(strings.ToUpper(name), "SELECT") {
					return name
				}
			}
		}
	}
	return ""
}

func isMigrationIgnorable(err error) bool {
	s := err.Error()
	// "does not exist" is deliberately NOT ignorable: swallowing it masked
	// genuinely mis-ordered DDL and let broken migrations "pass".
	for _, kw := range []string{"already exists", "duplicate column", "duplicate key"} {
		if strings.Contains(s, kw) {
			return true
		}
	}
	return false
}

// autoIncrementPrimaryKey returns the SQLite auto-incrementing integer
// primary-key clause.
func autoIncrementPrimaryKey(_ *gorm.DB) string {
	return "INTEGER PRIMARY KEY AUTOINCREMENT"
}

// withMigrationTx wraps a data-migration body in one transaction. gormigrate
// runs with UseTransaction:false, so a mid-loop failure previously persisted
// half the rows without recording the migration ID; the next startup replayed
// the step, hit duplicate-key errors on the already-inserted rows, and the
// server could never boot.
func withMigrationTx(tx *gorm.DB, fn func(*gorm.DB) error) error {
	t := tx.Begin()
	if t.Error != nil {
		return t.Error
	}
	if err := fn(t); err != nil {
		_ = t.Rollback()
		return err
	}
	return t.Commit().Error
}

// IsSQLiteLockError reports whether err is a SQLite lock-contention failure.
// It covers both the extended messages ("database is locked") and the short
// SQLITE_BUSY variants drivers surface, so callers share one matcher instead
// of each hand-rolling substring checks that miss half the cases.
func IsSQLiteLockError(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "database is locked") ||
		strings.Contains(s, "database table is locked") ||
		strings.Contains(s, "SQLITE_BUSY") ||
		strings.Contains(s, "database is busy")
}

// migrationRowExists gives data migrations rerun idempotency: rows imported
// by an earlier partially-committed attempt are skipped instead of crashing
// on primary-key conflicts. Uses the GORM-escaped identifier for SQLite.
func migrationRowExists(tx *gorm.DB, table, column, value string) bool {
	var count int64
	tx.Table(table).Where(tx.Statement.Quote(column)+" = ?", value).Count(&count)
	return count > 0
}

// LogGeneratedPassword controls whether the first-boot admin banner prints the
// credentials in plaintext. It is process-wide because it is read from config
// before the DB is opened, and only matters during that one first seed.
var LogGeneratedPassword = true

// SetLogGeneratedPassword overrides the first-boot banner behaviour. Call it
// before InitDB/InitDBWithDriver. Defaults to true.
func SetLogGeneratedPassword(v bool) { LogGeneratedPassword = v }

// InitDBWithDriver initializes the pure-Go SQLite database at fallbackPath.
// The driver parameter accepts "" or "sqlite" (retained for caller compatibility).
func InitDBWithDriver(driver, _ string, fallbackPath string, logLevel slog.Level, _ int, _ int, _ time.Duration, defaultPassword ...string) (*gorm.DB, error) {
	gormConfig := &gorm.Config{
		Logger: lockAwareLogger{Interface: logger.Default.LogMode(logger.Silent)},
	}
	if logLevel == slog.LevelDebug {
		gormConfig.Logger = lockAwareLogger{Interface: logger.Default.LogMode(logger.Info)}
	}

	if driver != "" && driver != "sqlite" {
		return nil, fmt.Errorf("unsupported database driver %q: only sqlite is supported", driver)
	}

	if strings.TrimSpace(fallbackPath) == "" {
		fallbackPath = filepath.Join("data", "db", "zshell.db") // check:runtime-paths-ok default SQLite path when caller leaves fallbackPath empty
	}
	if err := os.MkdirAll(filepath.Dir(fallbackPath), 0700); err != nil {
		return nil, err
	}
	if err := ApplyPendingRestore(fallbackPath); err != nil {
		return nil, fmt.Errorf("apply pending database restore: %w", err)
	}
	db, err := gorm.Open(sqlite.Open(sqliteDSN(fallbackPath)), gormConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to open SQLite database: %w", err)
	}
	slog.Info("Database initialized (SQLite)", "path", fallbackPath)

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get underlying DB: %w", err)
	}
	sqlDB.SetMaxOpenConns(SQLiteMaxOpenConns)
	sqlDB.SetMaxIdleConns(SQLiteMaxIdleConns)
	sqlDB.SetConnMaxLifetime(SQLiteConnMaxLifetime)
	sqlDB.SetConnMaxIdleTime(SQLiteConnMaxIdleTime)

	// An existing SQLite file keeps its old auto_vacuum mode until a VACUUM
	// rewrites the database. The PRAGMA alone only affects new databases.
	ensureIncrementalAutoVacuum(db)

	// Apply gormigrate schema migrations FIRST. They must run before AutoMigrate
	// so table renames (e.g. agents -> implants) operate on the pre-existing
	// schema; running AutoMigrate first would create the new table and silently
	// strand the old table's data.
	if err := runSchemaMigrations(db); err != nil {
		return nil, fmt.Errorf("schema migration failed: %w", err)
	}

	// Auto-migrate all models (creates any tables/columns still missing on
	// fresh installs and after historical migrations)
	if err := db.AutoMigrate(&Implant{}, &Task{}, &AuditLog{}, &Listener{}, &TokenEntry{}, &SocksSession{}, &CredentialEntry{}, &User{}, &BuildLog{}, &NetworkHost{}, &CommandTemplate{}, &BOFFile{}, &ServerConfig{}, &WebhookConfig{}, &Plugin{}, &PluginReview{}, &PluginDependency{}, &PluginUpdateStatus{}, &AutomationRule{}, &AlertRule{}, &Alert{}, &SystemMetric{}, &GeneratedReport{}, &Campaign{}, &MeshPeer{}, &BloodHoundResult{}, &OpsecHistory{}, &OpsecRule{}, &CircuitBreakerConfig{}, &CircuitBreakerEvent{}, &CustomRole{}, &AgentTag{}, &AgentTagAssignment{}, &AutoTagRule{}, &Notification{}, &AgentGroup{}, &AgentGroupAssignment{}, &StagerToken{}, &Redirector{}, &AgentLock{}, &CloudCred{}, &AIChatSession{}, &AIChatMessage{}, &AIProviderProfile{}, &AIChatRun{}, &AIChatRunEvent{}, &AIExecutionIntent{}, &AIAttachment{}, &AIKnowledgeCollection{}, &AIKnowledgeSource{}, &AIKnowledgeChunk{}, &ExtC2Channel{}, &AgentStatusEvent{}, &SIEMRule{}, &UserSession{}, &PasswordHistory{}, &APIKey{}, &Script{}, &RegSecret{}, &KillSwitch{}, &Tenant{}, &CredentialUsage{}, &CommandMacro{}, &MacroRun{}, &NotificationRoute{}, &SavedView{}, &OneShotTask{}, &Engagement{}, &PlaybookRun{}, &LoginGeo{}, &FileTransfer{}, &FileTransferChunk{}, &AgentRelease{}, &AgentRollout{}, &AgentRolloutAssignment{}); err != nil {
		return nil, err
	}

	// Apply index migrations LAST, once every table/column they target is
	// guaranteed to exist on all upgrade paths.
	if err := runIndexMigrations(db); err != nil {
		return nil, fmt.Errorf("index migration failed: %w", err)
	}

	// Multi-tenant bootstrap: ensure a default tenant exists and backfill any
	// legacy (tenant_id = 0) rows so every asset is owned by a tenant. New
	// tenants are created on operator registration.
	if err := ensureDefaultTenant(db); err != nil {
		return nil, fmt.Errorf("default tenant bootstrap failed: %w", err)
	}

	// The DSN already carries these around pooled connections; these execs
	// make the live connection's settings explicit and are also relied on
	// by tests that open a path without pragmas.
	execPragma(db, "PRAGMA foreign_keys = ON;", "pragma_foreign_keys")
	execPragma(db, "PRAGMA journal_mode = WAL;", "pragma_wal")
	execPragma(db, "PRAGMA journal_size_limit = 67108864;", "pragma_journal_limit")
	execPragma(db, "PRAGMA cache_size = -2000;", "pragma_cache")
	execPragma(db, "PRAGMA temp_store = MEMORY;", "pragma_temp_store")
	execPragma(db, "PRAGMA synchronous = NORMAL;", "pragma_sync")
	execPragma(db, "PRAGMA busy_timeout = 5000;", "pragma_busy_timeout")
	execPragma(db, "PRAGMA mmap_size = 268435456;", "pragma_mmap")
	execPragma(db, "PRAGMA auto_vacuum = INCREMENTAL;", "pragma_auto_vacuum")

	// Backfill credential dedup keys for rows predating the column. Idempotent
	// by data state: it stops as soon as no empty key remains, so a fresh
	// DB costs one bounded probe.
	backfillCredentialDedupKeys(db)

	// Seed default admin user if none exist
	var userCount int64
	if err := db.Model(&User{}).Count(&userCount).Error; err != nil {
		return nil, fmt.Errorf("failed to check for existing users: %w", err)
	}
	if userCount == 0 {
		// The bootstrap credentials are admin/admin by project policy, and that
		// pair is permanent: no random password, no forced rotation. A deployment
		// that wants something else sets auth.default_password (the config guard
		// still refuses a weak value other than this default).
		adminPass := config.DefaultAdminPassword
		if len(defaultPassword) > 0 && defaultPassword[0] != "" {
			adminPass = defaultPassword[0]
		}
		defaultAdminHash, err := bcrypt.GenerateFromPassword([]byte(adminPass), bcrypt.DefaultCost)
		if err != nil {
			slog.Error("Failed to hash default admin password", "err", err)
		} else {
			db.Create(&User{
				Username:     config.DefaultAdminUser,
				PasswordHash: string(defaultAdminHash),
				Role:         "admin",
				IsActive:     true,
			})
			shown := adminPass
			if !LogGeneratedPassword {
				shown = "(redacted — set auth.log_generated_password: true to print it)"
			}
			slog.Warn("╔═════════════════════════════════════════════════════════╗")
			slog.Warn("║  DEFAULT ADMIN CREDENTIALS (project default, kept as-is) ║")
			slog.Warn(fmt.Sprintf("║  Username: %-12s Password: %-22s║", config.DefaultAdminUser, shown))
			slog.Warn("║  Override with auth.default_password, or reset later     ║")
			slog.Warn("║  with cmd/reset-password -force.                        ║")
			slog.Warn("║  Set auth.log_generated_password: false to redact.       ║")
			slog.Warn("╚══════════════════════════════════════════════════════════╝")
		}
	}

	return db, nil
}

func ensureIncrementalAutoVacuum(database *gorm.DB) {
	var mode int
	if err := database.Raw("PRAGMA auto_vacuum").Scan(&mode).Error; err != nil {
		slog.Warn("SQLite auto_vacuum probe failed", "err", err)
		return
	}
	if mode == 2 {
		return
	}
	// VACUUM cannot run inside a transaction and rewrites the whole file; this
	// only executes once for databases created before incremental mode.
	if err := database.Exec("PRAGMA auto_vacuum = INCREMENTAL").Error; err != nil {
		slog.Warn("SQLite auto_vacuum enable failed", "err", err)
		return
	}
	if err := database.Exec("VACUUM").Error; err != nil {
		slog.Warn("SQLite auto_vacuum conversion VACUUM failed", "err", err)
	}
}

// sqliteDSN appends connection-level pragmas so every pooled connection
// inherits foreign-key enforcement, the busy timeout and the performance
// settings. A DSN that already names _pragma is left untouched.
func sqliteDSN(path string) string {
	if strings.Contains(path, "_pragma=") {
		return path
	}
	pragmas := fmt.Sprintf(
		"_txlock=immediate&_pragma=foreign_keys(1)&_pragma=busy_timeout(%d)&_pragma=synchronous(NORMAL)&_pragma=auto_vacuum(INCREMENTAL)&_pragma=journal_mode(WAL)&_pragma=journal_size_limit(67108864)&_pragma=cache_size(-2000)&_pragma=temp_store(MEMORY)&_pragma=mmap_size(268435456)",
		SQLiteBusyTimeoutMS,
	)
	if strings.Contains(path, "?") {
		return path + "&" + pragmas
	}
	return path + "?" + pragmas
}

// VerifySQLiteFile opens a SQLite file read-mostly and runs integrity checks
// without touching the live database: PRAGMA integrity_check must report ok
// and the schema must contain at least one table. Used to vet a restore
// candidate BEFORE it replaces the live DB.
func VerifySQLiteFile(path string) error {
	gdb, err := gorm.Open(sqlite.Open(path+"?mode=ro"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return fmt.Errorf("open candidate: %w", err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		return fmt.Errorf("pool candidate: %w", err)
	}
	defer sqlDB.Close()
	var result string
	if err := gdb.Raw("PRAGMA integrity_check").Scan(&result).Error; err != nil {
		return fmt.Errorf("integrity_check failed: %w", err)
	}
	if result != "ok" {
		return fmt.Errorf("integrity_check reports corruption: %.120s", result)
	}
	var tables int64
	if err := gdb.Table("sqlite_master").Where("type = 'table'").Count(&tables).Error; err != nil {
		return fmt.Errorf("schema census failed: %w", err)
	}
	if tables == 0 {
		return fmt.Errorf("candidate has no tables")
	}
	return nil
}

// DefaultTenantName is the name of the bootstrap tenant all legacy assets are
// assigned to.
const DefaultTenantName = "default"

// ensureDefaultTenant creates the singleton "default" tenant and backfills any
// legacy (tenant_id = 0) rows so a fresh or upgraded deployment is fully
// tenant-scoped. Returns the default tenant ID.
func ensureDefaultTenant(db *gorm.DB) error {
	var t Tenant
	if err := db.Where("name = ?", "default").FirstOrCreate(&t, Tenant{Name: "default"}).Error; err != nil {
		return err
	}
	backfill := func(model interface{}, idCol string) {
		if err := db.Model(model).Where("tenant_id = ? OR tenant_id IS NULL", 0).Update("tenant_id", t.ID).Error; err != nil {
			slog.Warn("Tenant backfill partial", "model", idCol, "err", err)
		}
	}
	backfill(&User{}, "users")
	backfill(&Implant{}, "implants")
	backfill(&Task{}, "tasks")
	// Credential ownership follows its source implant when possible. Manual and
	// orphaned legacy rows fall back to the default tenant below.
	if err := db.Exec(`UPDATE credential_entries
		SET tenant_id = COALESCE((SELECT tenant_id FROM implants WHERE implants.id = credential_entries.agent_id), 0)
		WHERE tenant_id = 0 OR tenant_id IS NULL`).Error; err != nil {
		slog.Warn("Credential tenant backfill partial", "err", err)
	}
	backfill(&CredentialEntry{}, "credential_entries")
	slog.Info("Default tenant ensured", "tenant_id", t.ID)
	return nil
}

// backfillCredentialDedupKeys fills DedupKey on credential rows predating the
// column. Keys digest the plaintext identity, so pages select the encrypted
// columns and let AfterFind decrypt them; the Update keeps a dedup_key = ”
// guard so an interrupted backfill is safe to re-run.
func backfillCredentialDedupKeys(db *gorm.DB) {
	const pageSize = 500
	for {
		var rows []CredentialEntry
		if err := db.Select("id, agent_id, domain, username, password, hash, source").
			Where("dedup_key = ''").
			Order("id ASC").Limit(pageSize).Find(&rows).Error; err != nil {
			slog.Warn("Credential dedup-key backfill failed", "err", err)
			return
		}
		if len(rows) == 0 {
			return
		}
		if err := db.Transaction(func(tx *gorm.DB) error {
			for i := range rows {
				key := ComputeCredDedupKey(rows[i].AgentID, rows[i].Domain, rows[i].Username, rows[i].Password, rows[i].Hash)
				if err := tx.Model(&CredentialEntry{}).
					Where("id = ? AND dedup_key = ''", rows[i].ID).
					Update("dedup_key", key).Error; err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			slog.Warn("Credential dedup-key backfill aborted, will retry on next start", "err", err)
			return
		}
	}
}

// MigrateOldRoles migrates "operator"/"viewer"/"guest" to "user"
func MigrateOldRoles(db *gorm.DB) {
	result := db.Model(&User{}).Where("role IN ?", []string{"operator", "viewer", "guest"}).Update("role", RoleUser)
	if result.RowsAffected > 0 {
		slog.Info("Migrated old roles to 'user'", "count", result.RowsAffected)
	}
}

// redactString masks a secret entirely; no plaintext fragments are ever
// allowed into logs or startup output. Used for secrets the operator has
// already seen elsewhere — the first-boot admin banner deliberately does NOT
// go through this, because it is the only place that credential is shown.
func redactString(s string) string {
	if s == "" {
		return ""
	}
	return strings.Repeat("*", len(s))
}
