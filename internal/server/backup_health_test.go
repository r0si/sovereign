package server

import (
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	promtestutil "github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/r0si/sovereign/internal/config"
	"github.com/r0si/sovereign/internal/testutil"
)

func backupTestManager(t *testing.T) *BackupManager {
	t.Helper()
	ginSetTestMode(t)
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "sovereign.db")
	database := testutil.SetupTestDB(t)
	bm, err := NewBackupManager(database, dbPath, filepath.Join(dir, "backups"), testStorageKeyHex)
	if err != nil {
		t.Fatalf("NewBackupManager: %v", err)
	}
	return bm
}

// TestBackupRetentionIsConfigurable proves retention is an operator decision
// instead of a hard-coded 7, and that the manager prunes to the configured
// count (sidecars included).
func TestBackupRetentionIsConfigurable(t *testing.T) {
	bm := backupTestManager(t)
	if got := bm.Health().Retain; got != defaultBackupRetention {
		t.Fatalf("default retain = %d, want %d", got, defaultBackupRetention)
	}
	bm.SetRetention(3)
	if got := bm.Health().Retain; got != 3 {
		t.Fatalf("retain = %d, want 3", got)
	}
	// Nonsense values must not wipe the policy.
	bm.SetRetention(0)
	bm.SetRetention(-5)
	if got := bm.Health().Retain; got != 3 {
		t.Fatalf("invalid SetRetention changed policy: %d", got)
	}

	// Plant 5 snapshots; cleanup must keep the newest 3.
	for i := 1; i <= 5; i++ {
		name := filepath.Join(bm.backupDir, backupNameForTest(i))
		if err := os.WriteFile(name, []byte("x"), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		if err := os.WriteFile(name+".meta.json", []byte("{}"), 0o600); err != nil {
			t.Fatalf("write sidecar: %v", err)
		}
		age := time.Duration(6-i) * time.Hour
		stamp := time.Now().Add(-age)
		if err := os.Chtimes(name, stamp, stamp); err != nil {
			t.Fatalf("chtimes: %v", err)
		}
	}
	bm.cleanupOldBackups()

	var kept []string
	entries, err := os.ReadDir(bm.backupDir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".fbk" {
			kept = append(kept, e.Name())
		}
	}
	if len(kept) != 3 {
		t.Fatalf("kept %d snapshots, want 3: %v", len(kept), kept)
	}
	// The newest snapshot must survive.
	if _, err := os.Stat(filepath.Join(bm.backupDir, backupNameForTest(5))); err != nil {
		t.Fatalf("newest snapshot pruned: %v", err)
	}
	// Pruned sidecars must go with their snapshot.
	if _, err := os.Stat(filepath.Join(bm.backupDir, backupNameForTest(1))); !os.IsNotExist(err) {
		t.Fatalf("oldest snapshot survived cleanup: %v", err)
	}
}

func backupNameForTest(i int) string {
	return "sovereign_backup_2026010" + string(rune('0'+i)) + "_000000.fbk"
}

// TestBackupHealthTracksResults proves freshness state is recorded for both
// outcomes, which is what the Prometheus gauge and /api/v1/health report.
func TestBackupHealthTracksResults(t *testing.T) {
	bm := backupTestManager(t)

	if h := bm.Health(); !h.LastSuccess.IsZero() || h.AgeSeconds != 0 || !h.NeverSucceeded || h.Ready || h.ManagerUp {
		t.Fatalf("fresh manager reported a healthy or successful backup: %+v", h)
	}

	bm.noteBackupResult(errors.New("backup failed"))
	h := bm.Health()
	if h.LastFailure.IsZero() || h.LastError == "" {
		t.Fatalf("failure not recorded: %+v", h)
	}
	if !h.LastSuccess.IsZero() {
		t.Fatal("failure must not mark a success")
	}
	if !h.NeverSucceeded || h.Ready {
		t.Fatalf("failed first backup reported healthy: %+v", h)
	}

	bm.noteBackupResult(nil)
	h = bm.Health()
	if h.LastSuccess.IsZero() {
		t.Fatal("success not recorded")
	}
	if h.LastError != "" {
		t.Fatalf("success left a stale error: %q", h.LastError)
	}
	if h.AgeSeconds < 0 || h.AgeSeconds > 5 {
		t.Fatalf("age = %v, want a small non-negative value", h.AgeSeconds)
	}
}

// TestAPIHealthReportsBackupFreshness proves the health endpoint surfaces the
// backup state (and says so plainly when backups are unavailable).
func TestAPIHealthReportsBackupFreshness(t *testing.T) {
	ginSetTestMode(t)
	cfg := config.DefaultConfig()
	cfg.Server.OfflineThreshold = 60
	s := &Server{db: testutil.SetupTestDB(t), cfg: cfg}
	s.backupManager = backupTestManager(t)
	s.backupManager.noteBackupResult(nil)
	s.backupManager.noteRestoreResult(errors.New("scratch restore failed"))

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	s.apiHealth(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var body struct {
		Backup map[string]any `json:"backup"`
	}
	unmarshalData(t, w.Body.Bytes(), &body)
	for _, key := range []string{
		"age_seconds", "retain", "never_succeeded", "manager_up", "ready",
		"warnings", "probed_at", "last_restore_failure",
	} {
		if _, ok := body.Backup[key]; !ok {
			t.Fatalf("health response lacks backup.%s: %s", key, w.Body.String())
		}
	}
	if got := body.Backup["never_succeeded"]; got != false {
		t.Fatalf("successful backup never_succeeded = %v", got)
	}
	if got := body.Backup["ready"]; got != false {
		t.Fatalf("stopped manager ready = %v, want false", got)
	}
	if got := body.Backup["last_restore_failure"]; got == nil || got == "" {
		t.Fatalf("restore failure timestamp missing: %v", body.Backup)
	}

	// No manager must fail closed with the same explicit health contract.
	s2 := &Server{db: testutil.SetupTestDB(t), cfg: cfg}
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	s2.apiHealth(c2)
	var body2 struct {
		Backup map[string]any `json:"backup"`
	}
	unmarshalData(t, w2.Body.Bytes(), &body2)
	if enabled, ok := body2.Backup["enabled"].(bool); !ok || enabled {
		t.Fatalf("expected backup.enabled=false, got %v", body2.Backup)
	}
	for key, want := range map[string]any{
		"never_succeeded": true,
		"manager_up":      false,
		"ready":           false,
	} {
		if got := body2.Backup[key]; got != want {
			t.Errorf("unavailable backup.%s = %v, want %v", key, got, want)
		}
	}
	if warnings, ok := body2.Backup["warnings"].([]any); !ok || len(warnings) == 0 {
		t.Fatalf("unavailable backup has no warnings: %v", body2.Backup)
	}
}

// TestBackupMetricsExposeFreshness proves the gauges exist and carry values
// (Prometheus collectors are the operator's monitoring contract).
func TestBackupMetricsExposeFreshness(t *testing.T) {
	ginSetTestMode(t)
	cfg := config.DefaultConfig()
	cfg.Server.OfflineThreshold = 60
	s := &Server{db: testutil.SetupTestDB(t), cfg: cfg}
	s.metrics = NewMetricsCollector(s)
	s.backupManager = backupTestManager(t)
	s.backupManager.setResultObserver(s.observeBackupResult)
	s.backupManager.noteBackupResult(nil)
	// Age the last success so the gauge carries a clearly non-zero value
	// instead of a sub-millisecond delta.
	s.backupManager.mu.Lock()
	s.backupManager.lastSuccess = time.Now().Add(-30 * time.Minute)
	s.backupManager.running = true
	s.backupManager.mu.Unlock()

	s.updateMetricsFromDB()
	age := promtestutil.ToFloat64(s.metrics.BackupAgeSeconds)
	if age < 1700 || age > 1900 {
		t.Fatalf("backup age gauge = %v, want ~1800s", age)
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupSuccessTotal); got != 1 {
		t.Fatalf("success counter = %v, want 1", got)
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupNeverSucceeded); got != 0 {
		t.Fatalf("never_succeeded = %v, want 0", got)
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupManagerUp); got != 1 {
		t.Fatalf("manager_up = %v, want 1", got)
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupReadyStatus); got != 1 {
		t.Fatalf("ready_status = %v, want 1", got)
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupLastSuccessTimestamp); got <= 0 {
		t.Fatalf("last_success timestamp = %v, want a Unix timestamp", got)
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupProbeTimestamp); got <= 0 {
		t.Fatalf("probe timestamp = %v, want a Unix timestamp", got)
	}
}

func TestBackupMetricsNeverSucceededIsUnhealthy(t *testing.T) {
	ginSetTestMode(t)
	cfg := config.DefaultConfig()
	cfg.Server.OfflineThreshold = 60
	s := &Server{db: testutil.SetupTestDB(t), cfg: cfg}
	s.metrics = NewMetricsCollector(s)
	s.backupManager = backupTestManager(t)
	s.backupManager.setResultObserver(s.observeBackupResult)

	s.updateMetricsFromDB()
	if age := promtestutil.ToFloat64(s.metrics.BackupAgeSeconds); !math.IsInf(age, 1) {
		t.Fatalf("never-succeeded backup age = %v, want +Inf", age)
	}
	for name, value := range map[string]float64{
		"never_succeeded": promtestutil.ToFloat64(s.metrics.BackupNeverSucceeded),
		"manager_up":      promtestutil.ToFloat64(s.metrics.BackupManagerUp),
		"ready_status":    promtestutil.ToFloat64(s.metrics.BackupReadyStatus),
	} {
		want := 1.0
		if name != "never_succeeded" {
			want = 0
		}
		if value != want {
			t.Errorf("%s = %v, want %v", name, value, want)
		}
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupReadyWarnings); got == 0 {
		t.Fatal("unhealthy backup exported no readiness warnings")
	}
}

func TestBackupMetricsExpositionNeverSucceeded(t *testing.T) {
	s := &Server{}
	s.metrics = NewMetricsCollector(s)
	s.updateBackupMetrics(time.Now())
	reg := prometheus.NewRegistry()
	s.metrics.Register(reg)
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather backup metrics: %v", err)
	}
	gauges := make(map[string]float64)
	for _, family := range families {
		if len(family.GetMetric()) == 1 && family.GetMetric()[0].Gauge != nil {
			gauges[family.GetName()] = family.GetMetric()[0].Gauge.GetValue()
		}
	}
	if age := gauges["sovereign_backup_age_seconds"]; !math.IsInf(age, 1) {
		t.Fatalf("exported never-succeeded age = %v, want +Inf", age)
	}
	for name, want := range map[string]float64{
		"sovereign_backup_never_succeeded":                1,
		"sovereign_backup_manager_up":                     0,
		"sovereign_backup_ready_status":                   0,
		"sovereign_backup_last_success_timestamp_seconds": 0,
	} {
		if got, ok := gauges[name]; !ok || got != want {
			t.Errorf("exported %s = %v (present=%v), want %v", name, got, ok, want)
		}
	}
	if got := gauges["sovereign_backup_ready_warnings"]; got == 0 {
		t.Fatal("exported unhealthy backup has no readiness warnings")
	}
	if got := gauges["sovereign_backup_probe_timestamp_seconds"]; got <= 0 {
		t.Fatalf("exported probe timestamp = %v, want a Unix timestamp", got)
	}
}

func TestScheduledBackupFailureCountedOnce(t *testing.T) {
	ginSetTestMode(t)
	cfg := config.DefaultConfig()
	cfg.Server.OfflineThreshold = 60
	s := &Server{db: testutil.SetupTestDB(t), cfg: cfg}
	s.metrics = NewMetricsCollector(s)
	bm := backupTestManager(t)
	s.backupManager = bm
	bm.setResultObserver(s.observeBackupResult)
	// Use the scheduled execution path without Start's immediate run racing
	// the exact counter assertions. First prove a prior success is healthy.
	bm.mu.Lock()
	bm.running = true
	bm.mu.Unlock()
	if err := bm.PerformBackup(); err != nil {
		t.Fatalf("initial scheduled backup: %v", err)
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupReadyStatus); got != 1 {
		t.Fatalf("successful scheduled backup ready_status = %v, want 1", got)
	}
	// Point backupDir at a regular file so VACUUM INTO fails deterministically.
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0600); err != nil {
		t.Fatalf("create blocker file: %v", err)
	}
	bm.mu.Lock()
	bm.backupDir = blocker
	bm.mu.Unlock()

	if err := bm.PerformBackup(); err == nil {
		t.Fatal("scheduled backup unexpectedly succeeded")
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupFailuresTotal); got != 1 {
		t.Fatalf("scheduled failure counter = %v, want 1", got)
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupSuccessTotal); got != 1 {
		t.Fatalf("scheduled failure changed success counter to %v, want 1", got)
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupReadyStatus); got != 0 {
		t.Fatalf("failed scheduled backup ready_status = %v, want 0", got)
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupReadyWarnings); got == 0 {
		t.Fatal("failed scheduled backup exported no readiness warnings")
	}
	s.updateMetricsFromDB()
	if got := promtestutil.ToFloat64(s.metrics.BackupFailuresTotal); got != 1 {
		t.Fatalf("metrics refresh double-counted failure: %v", got)
	}
}

func TestScheduledBackupSuccessCountedOnce(t *testing.T) {
	ginSetTestMode(t)
	cfg := config.DefaultConfig()
	cfg.Server.OfflineThreshold = 60
	s := &Server{db: testutil.SetupTestDB(t), cfg: cfg}
	s.metrics = NewMetricsCollector(s)
	bm := backupTestManager(t)
	s.backupManager = bm
	bm.setResultObserver(s.observeBackupResult)
	// Use the scheduled execution path without Start's immediate run racing
	// the exact counter assertion.
	bm.mu.Lock()
	bm.running = true
	bm.mu.Unlock()

	if err := bm.PerformBackup(); err != nil {
		t.Fatalf("scheduled backup: %v", err)
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupSuccessTotal); got != 1 {
		t.Fatalf("scheduled success counter = %v, want 1", got)
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupFailuresTotal); got != 0 {
		t.Fatalf("scheduled success incremented failure counter to %v", got)
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupReadyStatus); got != 1 {
		t.Fatalf("successful scheduled backup ready_status = %v, want 1", got)
	}
	s.updateMetricsFromDB()
	if got := promtestutil.ToFloat64(s.metrics.BackupSuccessTotal); got != 1 {
		t.Fatalf("metrics refresh double-counted scheduled success: %v", got)
	}
}

func TestBackupManagerInitializationFailureVisible(t *testing.T) {
	ginSetTestMode(t)
	cfg := config.DefaultConfig()
	cfg.Server.OfflineThreshold = 60
	s := &Server{db: testutil.SetupTestDB(t), cfg: cfg}
	s.metrics = NewMetricsCollector(s)
	if _, err := NewBackupManager(s.db, "", t.TempDir(), ""); err == nil {
		t.Fatal("missing backup key unexpectedly initialized a manager")
	}
	// Mirrors InitOptimizations' constructor-failure path, where no manager
	// object exists to carry health state.
	s.noteBackupManagerFailure()
	if got := promtestutil.ToFloat64(s.metrics.BackupManagerFailuresTotal); got != 1 {
		t.Fatalf("manager initialization failure counter = %v, want 1", got)
	}
	if age := promtestutil.ToFloat64(s.metrics.BackupAgeSeconds); !math.IsInf(age, 1) {
		t.Fatalf("uninitialized manager backup age = %v, want +Inf", age)
	}
	for name, value := range map[string]float64{
		"never_succeeded": promtestutil.ToFloat64(s.metrics.BackupNeverSucceeded),
		"manager_up":      promtestutil.ToFloat64(s.metrics.BackupManagerUp),
		"ready_status":    promtestutil.ToFloat64(s.metrics.BackupReadyStatus),
	} {
		want := 1.0
		if name != "never_succeeded" {
			want = 0
		}
		if value != want {
			t.Errorf("%s = %v, want %v", name, value, want)
		}
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupReadyWarnings); got == 0 {
		t.Fatal("uninitialized manager exported no readiness warnings")
	}
}

func TestBackupManagerStartFailureVisibleInMetrics(t *testing.T) {
	ginSetTestMode(t)
	cfg := config.DefaultConfig()
	cfg.Server.OfflineThreshold = 60
	s := &Server{db: testutil.SetupTestDB(t), cfg: cfg}
	s.metrics = NewMetricsCollector(s)
	s.backupManager = backupTestManager(t)
	if err := s.backupManager.Start("not-a-schedule"); err == nil {
		t.Fatal("invalid schedule unexpectedly started")
	}
	s.noteBackupManagerFailure()
	s.updateMetricsFromDB()
	if got := promtestutil.ToFloat64(s.metrics.BackupManagerFailuresTotal); got != 1 {
		t.Fatalf("manager failure counter = %v, want 1", got)
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupManagerUp); got != 0 {
		t.Fatalf("failed manager_up = %v, want 0", got)
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupReadyStatus); got != 0 {
		t.Fatalf("failed manager ready_status = %v, want 0", got)
	}
}

func TestRestoreFailureTimestampIndependent(t *testing.T) {
	bm := backupTestManager(t)
	previousRestore := time.Now().Add(-time.Hour).UTC()
	bm.mu.Lock()
	bm.lastRestore = previousRestore
	bm.mu.Unlock()
	bm.noteRestoreResult(errors.New("scratch restore failed"))
	h := bm.Health()
	if h.LastRestoreFailure.IsZero() {
		t.Fatal("restore failure timestamp was not recorded")
	}
	if !h.LastRestoreFailure.After(previousRestore) {
		t.Fatalf("restore failure timestamp %v is not later than previous restore %v", h.LastRestoreFailure, previousRestore)
	}
	if !h.LastRestore.Equal(previousRestore) {
		t.Fatalf("failed restore changed last successful restore: got %v want %v", h.LastRestore, previousRestore)
	}
	if h.LastRestoreError != "scratch restore failed" {
		t.Fatalf("restore error = %q", h.LastRestoreError)
	}
	failureAt := h.LastRestoreFailure
	bm.noteRestoreResult(nil)
	h = bm.Health()
	if !h.LastRestore.After(previousRestore) {
		t.Fatalf("successful restore did not advance last_restore: %v", h.LastRestore)
	}
	if !h.LastRestoreFailure.Equal(failureAt) {
		t.Fatalf("later success changed historical failure timestamp: got %v want %v", h.LastRestoreFailure, failureAt)
	}
	if h.LastRestoreError != "" {
		t.Fatalf("successful restore left stale error %q", h.LastRestoreError)
	}
}

func TestManualBackupFailureCountedOnce(t *testing.T) {
	ginSetTestMode(t)
	d := testutil.SetupTestDB(t)
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "sovereign.db")
	if err := os.WriteFile(dbPath, []byte("placeholder"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	cfg.Database.Path = dbPath
	cfg.Server.DataDir = tmp
	s := &Server{db: d, cfg: cfg}
	s.metrics = NewMetricsCollector(s)
	bm, err := NewBackupManager(d, dbPath, filepath.Join(tmp, "backups"), testStorageKeyHex)
	if err != nil {
		t.Fatal(err)
	}
	blocker := filepath.Join(tmp, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	bm.backupDir = blocker
	s.backupManager = bm
	bm.setResultObserver(s.observeBackupResult)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/admin/backup", nil)
	c.Set("user_role", "admin")
	s.handleDBBackup(c)
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "failed to create backup") {
		t.Fatalf("manual backup status=%d body=%s", w.Code, w.Body.String())
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupFailuresTotal); got != 1 {
		t.Fatalf("manual failure counter = %v, want 1", got)
	}
	if got := promtestutil.ToFloat64(s.metrics.BackupSuccessTotal); got != 0 {
		t.Fatalf("manual failure incremented success counter to %v", got)
	}
}
