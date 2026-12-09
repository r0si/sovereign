package server

import (
	"log/slog"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/server/middleware"
)

func (s *Server) handleDashboard(c *gin.Context) {
	offlineCutoff := time.Now().Add(-s.offlineThreshold())
	todayStart := time.Now().AddDate(0, 0, -1)

	type dashCounts struct {
		TotalAgents    int64
		OnlineAgents   int64
		TodayTasks     int64
		PendingTasks   int64
		FailedTasks    int64
		TotalTasks     int64
		TotalCreds     int64
		TotalTokens    int64
		TotalAudits    int64
		TotalSocks     int64
		TotalListeners int64
	}

	var counts dashCounts
	tid := s.currentTenantID(c)
	// Multi-tenant scoping: subqueries filter by tenant when the operator is
	// tenant-scoped; a tid of 0 (legacy/unscoped) matches every row via the
	// second placeholder, preserving pre-multi-tenant counts.
	// Checked: a broken statement here used to leave every counter at 0 and look
	// like an empty fleet instead of a query error.
	if err := s.db.Raw(`
		SELECT
			(SELECT COUNT(*) FROM implants WHERE (tenant_id = ? OR ? = 0) AND deleted_at IS NULL) AS total_agents,
			(SELECT COUNT(*) FROM implants WHERE last_seen > ? AND (tenant_id = ? OR ? = 0) AND deleted_at IS NULL) AS online_agents,
			(SELECT COUNT(*) FROM tasks WHERE created_at >= ? AND (tenant_id = ? OR ? = 0)) AS today_tasks,
			(SELECT COUNT(*) FROM tasks WHERE status = 'pending' AND (tenant_id = ? OR ? = 0)) AS pending_tasks,
			(SELECT COUNT(*) FROM tasks WHERE status = 'failed' AND (tenant_id = ? OR ? = 0)) AS failed_tasks,
			(SELECT COUNT(*) FROM tasks WHERE (tenant_id = ? OR ? = 0)) AS total_tasks,
			(SELECT COUNT(*) FROM credential_entries WHERE (tenant_id = ? OR ? = 0)) AS total_creds,
			(SELECT COUNT(*) FROM token_entries WHERE (? = 0 OR agent_id IN (SELECT id FROM implants WHERE tenant_id = ?))) AS total_tokens,
			(SELECT COUNT(*) FROM audit_logs WHERE (tenant_id = ? OR ? = 0)) AS total_audits,
			(SELECT COUNT(*) FROM socks_sessions WHERE (? = 0 OR agent_id IN (SELECT id FROM implants WHERE tenant_id = ?))) AS total_socks,
			(SELECT COUNT(*) FROM listeners WHERE (tenant_id = ? OR ? = 0)) AS total_listeners
	`, tid, tid, offlineCutoff, tid, tid, todayStart, tid, tid, tid, tid, tid, tid, tid, tid,
		tid, tid, tid, tid, tid, tid, tid, tid, tid, tid).Scan(&counts).Error; err != nil {
		slog.Error("Dashboard: failed to count fleet totals", "err", err)
	}

	// Online agent list (recently active) - optimized with SELECT
	var recentAgents []db.Implant
	if err := s.tenantScope(s.db.Select("id", "hostname", "ip", "os", "arch", "last_seen"), c).
		Where("last_seen > ?", offlineCutoff).
		Order("last_seen desc").Limit(10).Find(&recentAgents).Error; err != nil {
		slog.Error("Dashboard: failed to query recent agents", "err", err)
	}

	// Recent tasks are full records only for tasks.read holders. Redacted
	// callers still receive the fixed status/time summary and fleet totals.
	canViewTasks := middleware.HasPermission(c, db.PermTasksRead)
	var recentTasks []db.Task
	recentTasksQuery := s.tenantScope(s.db, c).
		Where("type NOT IN ?", []string{"screen_stream_start", "screen_stream_stop", "ls"})
	if canViewTasks {
		recentTasksQuery = recentTasksQuery.Preload("Agent")
	} else {
		recentTasksQuery = recentTasksQuery.Select("id, status, created_at, updated_at")
	}
	if err := recentTasksQuery.Order("created_at desc").Limit(DashboardRecentTasks).Find(&recentTasks).Error; err != nil {
		slog.Error("Dashboard: failed to query recent tasks", "err", err)
	}

	stats := s.getNavStats(c)
	data := gin.H{
		"Title":          "Sovereign - Dashboard",
		"ActiveNav":      "dashboard",
		"TotalAgents":    counts.TotalAgents,
		"OnlineAgents":   counts.OnlineAgents,
		"TotalTasks":     counts.TotalTasks,
		"RecentTasks":    tasksForOperator(c, recentTasks),
		"TotalCreds":     counts.TotalCreds,
		"TotalTokens":    counts.TotalTokens,
		"TotalAudits":    counts.TotalAudits,
		"TotalSocks":     counts.TotalSocks,
		"TotalListeners": counts.TotalListeners,
		"RecentAgents":   recentAgents,
	}
	if canViewTasks {
		data["TodayTasks"] = counts.TodayTasks
		data["PendingTasks"] = counts.PendingTasks
		data["FailedTasks"] = counts.FailedTasks
	}
	if !canViewTasks {
		data["TasksRedacted"] = true
	}
	for k, v := range stats {
		data[k] = v
	}
	if !canViewTasks {
		delete(data, "pending_count")
	}

	s.renderPageOrJSON(c, data)
}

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

func detectLanguage(c *gin.Context) string {
	if lang, err := c.Cookie("sovereign_lang"); err == nil && lang != "" {
		if IsLanguageSupported(lang) {
			return lang
		}
	}

	acceptLang := c.GetHeader("Accept-Language")
	if acceptLang != "" {
		parts := strings.Split(acceptLang, ",")
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if idx := strings.Index(part, ";"); idx > 0 {
				part = part[:idx]
			}
			part = strings.TrimSpace(part)
			if len(part) >= 2 {
				langCode := part[:2]
				if IsLanguageSupported(langCode) {
					return langCode
				}
			}
		}
	}

	return DefaultLanguage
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

	currentLang := detectLanguage(c)
	data["current_lang"] = currentLang
	langInfo, _ := GetLanguageInfo(currentLang)
	data["current_lang_info"] = langInfo
	data["is_rtl"] = langInfo.RTL

	// locales_json used to carry the whole server-side dictionary (~190 KB) on
	// every page response for the old server-rendered templates. The console is
	// a React SPA with its own i18n fragments and never read this key, so it is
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
