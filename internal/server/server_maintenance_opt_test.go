package server

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestTaskTypesCacheEvictsWhenAllEntriesAreFresh(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := newAgentTestServer(t)
	now := time.Now()
	s.taskTypesCache = make(map[uint]taskTypesCacheEntry, taskTypesCacheMaxTenants)
	for id := uint(1); id <= taskTypesCacheMaxTenants; id++ {
		s.taskTypesCache[id] = taskTypesCacheEntry{at: now, types: []string{"shell"}}
	}
	s.cachedTaskTypes(taskTypesCtx(taskTypesCacheMaxTenants + 1))
	if len(s.taskTypesCache) != taskTypesCacheMaxTenants {
		t.Fatalf("task type cache grew to %d entries, cap %d", len(s.taskTypesCache), taskTypesCacheMaxTenants)
	}
	if _, ok := s.taskTypesCache[taskTypesCacheMaxTenants+1]; !ok {
		t.Fatal("new tenant was not admitted after eviction")
	}
}

func TestNavStatsCacheEvictsWhenAllEntriesAreFresh(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := newAgentTestServer(t)
	now := time.Now()
	s.navStatsCache = make(map[uint]navStatsEntry, navStatsCacheMaxEntries)
	for id := uint(1); id <= navStatsCacheMaxEntries; id++ {
		s.navStatsCache[id] = navStatsEntry{at: now, stats: gin.H{"online_count": int64(0)}}
	}
	s.getNavStats(taskTypesCtx(navStatsCacheMaxEntries + 1))
	if len(s.navStatsCache) != navStatsCacheMaxEntries {
		t.Fatalf("nav stats cache grew to %d entries, cap %d", len(s.navStatsCache), navStatsCacheMaxEntries)
	}
	if _, ok := s.navStatsCache[navStatsCacheMaxEntries+1]; !ok {
		t.Fatal("new tenant was not admitted after eviction")
	}
}

func TestCleanOldFilesRemovesEmptyDirectoriesWithoutExtraWalk(t *testing.T) {
	root := t.TempDir()
	oldDir := filepath.Join(root, "old")
	keepDir := filepath.Join(root, "keep")
	if err := os.MkdirAll(oldDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(keepDir, 0700); err != nil {
		t.Fatal(err)
	}
	oldFile := filepath.Join(oldDir, "stale.bin")
	keepFile := filepath.Join(keepDir, "current.bin")
	if err := os.WriteFile(oldFile, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keepFile, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	cutoff := time.Now().Add(-time.Hour)
	oldTime := cutoff.Add(-time.Hour)
	if err := os.Chtimes(oldFile, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	(&Server{}).cleanOldFiles(root, cutoff)
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Fatalf("empty stale directory remains: %v", err)
	}
	if got, err := os.ReadFile(keepFile); err != nil || string(got) != "new" {
		t.Fatalf("current file changed: %q %v", got, err)
	}
}
