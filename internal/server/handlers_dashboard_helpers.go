package server

import (
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/server/middleware"
)

// --- Shared nav stats helper with caching (optimization #2) ---
const navStatsCacheTTL = 30 * time.Second
const navStatsCacheMaxEntries = 512

// navStatsEntry is a single cached nav-stats snapshot for one tenant.
type navStatsEntry struct {
	at    time.Time
	stats gin.H
}

func (s *Server) getNavStats(c *gin.Context) gin.H {
	tid := s.currentTenantID(c)
	s.navStatsCacheMu.RLock()
	if e, ok := s.navStatsCache[tid]; ok && time.Since(e.at) < navStatsCacheTTL {
		stats := e.stats
		s.navStatsCacheMu.RUnlock()
		return stats
	}
	s.navStatsCacheMu.RUnlock()

	offlineCutoff := time.Now().Add(-s.offlineThreshold())
	staleCutoff := time.Now().Add(-s.staleThreshold())

	var online, stale, offlineAgents, listenerCount, pendingTasks int64
	type agentStats struct {
		Online  int64
		Stale   int64
		Offline int64
	}
	var as agentStats
	// Scoped by tenant like every other list; unscoped operators (tid=0) see
	// the global fleet via the second placeholder.
	s.db.Raw(`
		SELECT
			COALESCE(SUM(CASE WHEN last_seen > ? THEN 1 ELSE 0 END), 0) as online,
			COALESCE(SUM(CASE WHEN last_seen > ? AND last_seen <= ? THEN 1 ELSE 0 END), 0) as stale,
			COALESCE(SUM(CASE WHEN last_seen <= ? THEN 1 ELSE 0 END), 0) as offline
		FROM implants WHERE (tenant_id = ? OR ? = 0) AND deleted_at IS NULL`, offlineCutoff, offlineCutoff, staleCutoff, offlineCutoff, tid, tid,
	).Scan(&as)
	online = as.Online
	stale = as.Stale
	offlineAgents = as.Offline
	// Tenant-scoped like the agent and task counts above: the nav badge is fleet
	// metadata, and an unscoped count showed a tenant operator how many enabled
	// listeners the OTHER tenants run (the dashboard's own TotalListeners is
	// scoped, so the two numbers disagreed on the same page).
	if err := s.tenantScope(s.db.Model(&db.Listener{}), c).Where("enabled = ?", true).Count(&listenerCount).Error; err != nil {
		slog.Error("Failed to count listeners", "err", err)
	}
	if tid != 0 {
		if err := s.db.Model(&db.Task{}).Where("status IN ? AND tenant_id = ?", []string{"pending", TaskStatusPendingApproval, "running"}, tid).Count(&pendingTasks).Error; err != nil {
			slog.Error("Failed to count pending tasks", "err", err)
		}
	} else {
		if err := s.db.Model(&db.Task{}).Where("status IN ?", []string{"pending", TaskStatusPendingApproval, "running"}).Count(&pendingTasks).Error; err != nil {
			slog.Error("Failed to count pending tasks", "err", err)
		}
	}

	onlineUsers := int64(len(s.getOnlineUsersForTenant(tid)))

	newCache := gin.H{
		"online_count":   online,
		"stale_count":    stale,
		"offline_count":  offlineAgents,
		"listener_count": listenerCount,
		"pending_count":  pendingTasks,
		"online_users":   onlineUsers,
	}

	s.navStatsCacheMu.Lock()
	if s.navStatsCache == nil {
		s.navStatsCache = make(map[uint]navStatsEntry)
	}
	now := time.Now()
	for id, entry := range s.navStatsCache {
		if now.Sub(entry.at) >= navStatsCacheTTL {
			delete(s.navStatsCache, id)
		}
	}
	for len(s.navStatsCache) >= navStatsCacheMaxEntries {
		var oldestID uint
		var oldestAt time.Time
		first := true
		for id, entry := range s.navStatsCache {
			if first || entry.at.Before(oldestAt) {
				oldestID, oldestAt, first = id, entry.at, false
			}
		}
		delete(s.navStatsCache, oldestID)
	}
	s.navStatsCache[tid] = navStatsEntry{at: now, stats: newCache}
	s.navStatsCacheMu.Unlock()
	return newCache
}

// addUserToData injects user display info into gin.H from context
func (s *Server) addUserToData(c *gin.Context, data gin.H) {
	if user, ok := c.Get("user"); ok {
		data["user_display_name"] = user
	} else {
		data["user_display_name"] = "Operator"
	}
	if role, ok := c.Get("user_role"); ok {
		data["user_role"] = role
	} else {
		data["user_role"] = "operator"
	}
	data["server_version"] = ServerVersion

	// The desktop console localizes itself in the frontend bundle; page responses
	// carry no server-side language dictionary or language metadata.
	//
	// locales_json used to carry the whole server-side dictionary (~190 KB) on
	// every page response for the old server-rendered templates. The desktop
	// console is a React app with its own i18n fragments and never read this key, so it is
	// gone: see the response_bytes metric in BenchmarkTaskList.
	// online_users is a count in page payloads; the live list travels over the
	// WebSocket. A handler that merged getNavStats already provided the number —
	// keep it. The old code unconditionally replaced it with an empty array, so
	// every page reported "0 online" even when operators were connected.
	if _, ok := data["online_users"]; !ok {
		tenantID := uint(0)
		if value, exists := c.Get(middleware.TenantIDContextKey); exists {
			tenantID, _ = value.(uint)
		}
		data["online_users"] = int64(len(s.getOnlineUsersForTenant(tenantID)))
	}
	if _, ok := data["search_query"]; !ok {
		data["search_query"] = ""
	}
}
