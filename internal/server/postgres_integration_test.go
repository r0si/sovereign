package server

import (
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/dbtest"
	"github.com/r0si/sovereign/internal/server/middleware"
	"gorm.io/gorm"
)

func TestPostgresIntegrationTenantScopeIsolatesRows(t *testing.T) {
	database, _ := dbtest.Open(t)
	rows := []db.Implant{
		{ID: "tenant-one-agent", TenantID: 1, Hostname: "same-host"},
		{ID: "tenant-two-agent", TenantID: 2, Hostname: "same-host"},
	}
	if err := database.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}

	s := &Server{db: database}
	for _, tc := range []struct {
		tenant uint
		want   string
	}{
		{tenant: 1, want: "tenant-one-agent"},
		{tenant: 2, want: "tenant-two-agent"},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set(middleware.TenantIDContextKey, tc.tenant)
		var got []db.Implant
		if err := s.tenantScope(database.Model(&db.Implant{}), c).Find(&got).Error; err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].ID != tc.want || got[0].TenantID != tc.tenant {
			t.Fatalf("tenant %d received %+v, want only %s", tc.tenant, got, tc.want)
		}
	}
}

func TestPostgresIntegrationTransactionRollbackLeavesNoPartialRows(t *testing.T) {
	database, _ := dbtest.Open(t)
	wantErr := errors.New("force rollback")
	err := database.Transaction(func(tx *gorm.DB) error {
		// Keep the foreign key active: create the parent in the same transaction
		// so this test reaches the deliberate rollback instead of failing early.
		if err := tx.Create(&db.Implant{ID: "agent-a", TenantID: 1}).Error; err != nil {
			return err
		}
		if err := tx.Create(&db.Task{TenantID: 1, AgentID: "agent-a", Type: "shell", Command: "true", Status: "pending"}).Error; err != nil {
			return err
		}
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("transaction error = %v, want %v", err, wantErr)
	}
	var count int64
	if err := database.Model(&db.Task{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("rolled-back transaction left %d task rows", count)
	}
	if err := database.Model(&db.Implant{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("rolled-back transaction left %d agent rows", count)
	}
}

func TestPostgresIntegrationRestoreReadinessRequiresFreshCheckpoint(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name       string
		checkpoint *RestoreCheckpoint
		wantOK     bool
	}{
		{name: "missing"},
		{name: "fresh", checkpoint: &RestoreCheckpoint{VerifiedAt: now.Add(-time.Hour)}, wantOK: true},
		{name: "expired", checkpoint: &RestoreCheckpoint{VerifiedAt: now.Add(-9 * 24 * time.Hour)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manager := &BackupManager{checkpoint: tc.checkpoint}
			ok, reason, _ := manager.postgresRestoreReadiness(now)
			if ok != tc.wantOK {
				t.Fatalf("readiness = %v (%s), want %v", ok, reason, tc.wantOK)
			}
		})
	}
}
