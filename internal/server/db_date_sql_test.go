package server

import (
	"strings"
	"testing"

	"github.com/r0si/sovereign/internal/testutil"
	"gorm.io/gorm"
)

func sqliteGorm(t *testing.T) *gorm.DB {
	t.Helper()
	return testutil.SetupTestDB(t)
}

func TestDayAgoHourBucketSelectSQLite(t *testing.T) {
	sl := dayAgoHourBucketSelect(sqliteGorm(t), "created_at")
	if !strings.Contains(sl, "julianday") || !strings.Contains(sl, "strftime('%H'") {
		t.Errorf("sqlite day/hour select drifted from the historical expression: %s", sl)
	}
}

func TestDayStringSelectExprSQLite(t *testing.T) {
	sl := dayStringSelectExpr(sqliteGorm(t), "created_at")
	if !strings.Contains(sl, "strftime('%Y-%m-%d', created_at)") {
		t.Errorf("sqlite day string drifted: %s", sl)
	}
}

func TestSecondsSinceExprSQLite(t *testing.T) {
	sl := secondsSinceExpr(sqliteGorm(t), "?", "created_at")
	if !strings.Contains(sl, "strftime('%s', ?)") || !strings.Contains(sl, "strftime('%s', created_at)") {
		t.Errorf("sqlite seconds-since drifted from the historical expression: %s", sl)
	}
}
