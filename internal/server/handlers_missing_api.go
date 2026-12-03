package server

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/pkg/protocol"
	"gorm.io/gorm"
)

func (s *Server) handleAPISettings(c *gin.Context) {
	// Gather DB stats
	var totalAgents, onlineAgents int64
	if err := s.db.Model(&db.Implant{}).Count(&totalAgents).Error; err != nil {
		slog.Error("Failed to count agents", "err", err)
	}
	if err := s.db.Model(&db.Implant{}).Where("last_seen > ?", time.Now().Add(-s.offlineThreshold())).Count(&onlineAgents).Error; err != nil {
		slog.Error("Failed to count online agents", "err", err)
	}

	var totalListeners, totalCreds, totalTokens, totalAudits int64
	if err := s.db.Model(&db.Listener{}).Count(&totalListeners).Error; err != nil {
		slog.Error("Failed to count listeners", "err", err)
	}
	if err := s.db.Model(&db.CredentialEntry{}).Count(&totalCreds).Error; err != nil {
		slog.Error("Failed to count credentials", "err", err)
	}
	if err := s.db.Model(&db.TokenEntry{}).Count(&totalTokens).Error; err != nil {
		slog.Error("Failed to count tokens", "err", err)
	}
	if err := s.db.Model(&db.AuditLog{}).Count(&totalAudits).Error; err != nil {
		slog.Error("Failed to count audit logs", "err", err)
	}

	// Agents that speak a protocol version the server would refuse: they
	// never check in, so this is where the operator finds out.
	var outdatedProtocolAgents int64
	if err := s.db.Model(&db.Implant{}).
		Where("protocol_version > 0 AND protocol_version <> ?", protocol.CurrentProtocolVersion).
		Count(&outdatedProtocolAgents).Error; err != nil {
		slog.Error("Failed to count agents on an outdated protocol", "err", err)
	}

	var dbSize int64
	s.configMu.RLock()
	dbPath := s.cfg.Database.Path
	// One snapshot: every field below is mutated by the settings save
	// handlers (or the config reloader) under the write lock, so reading
	// them here unlocked was a data race and could pair a torn mix of old
	// and new values in one response.
	cfgSnap := struct {
		port, offlineThreshold, sessionMaxAge, cleanupRetention int
		host, tcpAddr, logLevel                                 string
		tlsEnabled, tcpEnabled                                  bool
		defaultInterval, defaultJitter                          int
		defaultSkipTLS                                          bool
		defaultUA                                               string
		beaconRandomization                                     string
		maxRandomIntervalMs                                     int
	}{
		port:             s.cfg.Server.Port,
		host:             s.cfg.Server.Host,
		tlsEnabled:       s.cfg.Server.TLSEnabled,
		tcpEnabled:       s.cfg.Server.TCPEnabled,
		tcpAddr:          s.cfg.Server.TCPAddr,
		logLevel:         s.cfg.Logging.Level,
		offlineThreshold: s.cfg.Server.OfflineThreshold,
		sessionMaxAge:    s.cfg.Server.SessionMaxAgeHours,
		cleanupRetention: s.cfg.Server.CleanupRetentionDays,
		defaultInterval:  s.cfg.Implant.DefaultInterval,
		defaultJitter:    s.cfg.Implant.DefaultJitter,
		defaultSkipTLS:   s.cfg.Implant.DefaultSkipTLS,
		defaultUA:        s.cfg.Implant.DefaultUA,
		// Fleet-default heartbeat timing randomization, kept consistent with the
		// primary Settings GET (handleSettingsPage) so the two agent-default
		// surfaces do not disagree.
		beaconRandomization: s.cfg.Implant.BeaconRandomization,
		maxRandomIntervalMs: s.cfg.Implant.MaxRandomIntervalMs,
	}
	s.configMu.RUnlock()
	if fi, err := os.Stat(dbPath); err == nil {
		dbSize = fi.Size()
	}

	uptime := time.Since(s.startTime)
	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	respond(c, gin.H{
		"server": gin.H{
			"port":                     cfgSnap.port,
			"host":                     cfgSnap.host,
			"tls_enabled":              cfgSnap.tlsEnabled,
			"tcp_enabled":              cfgSnap.tcpEnabled,
			"tcp_addr":                 cfgSnap.tcpAddr,
			"log_level":                cfgSnap.logLevel,
			"offline_threshold":        cfgSnap.offlineThreshold,
			"session_max_age":          cfgSnap.sessionMaxAge,
			"cleanup_retention":        cfgSnap.cleanupRetention,
			"total_agents":             totalAgents,
			"online_agents":            onlineAgents,
			"total_listeners":          totalListeners,
			"total_credentials":        totalCreds,
			"total_tokens":             totalTokens,
			"total_audits":             totalAudits,
			"database_size":            dbSize,
			"database_path":            "***",
			"data_dir":                 "***",
			"uptime":                   uptime.String(),
			"go_version":               runtime.Version(),
			"goos":                     runtime.GOOS,
			"goarch":                   runtime.GOARCH,
			"goroutines":               runtime.NumGoroutine(),
			"alloc_mem":                int64(m.Alloc),
			"total_alloc_mem":          int64(m.TotalAlloc),
			"num_cpu":                  runtime.NumCPU(),
			"protocol_version":         protocol.CurrentProtocolVersion,
			"protocol_compat_window":   s.protocolCompatWindow(),
			"protocol_outdated_agents": outdatedProtocolAgents,
		},
		"agent": gin.H{
			"default_interval":       cfgSnap.defaultInterval,
			"default_jitter":         cfgSnap.defaultJitter,
			"default_skip_tls":       cfgSnap.defaultSkipTLS,
			"default_ua":             cfgSnap.defaultUA,
			"beacon_randomization":   cfgSnap.beaconRandomization,
			"max_random_interval_ms": cfgSnap.maxRandomIntervalMs,
		},
	})
}

func (s *Server) handleAPIMeshTopology(c *gin.Context) {
	visible, ok := s.visibleAgentIDSubquery(c)
	if !ok {
		respond(c, gin.H{"nodes": []gin.H{}, "edges": []gin.H{}})
		return
	}
	var peers []db.MeshPeer
	query := s.db.Where("agent_id IN (?)", visible).
		Where("peer_id IN (?)", visible)
	if err := query.Limit(500).Find(&peers).Error; err != nil {
		// An empty 200 here draws a topology with no peers at all.
		handleQueryError(c, err, "Failed to query mesh peers")
		return
	}
	type topoNode struct {
		ID        string `json:"id"`
		Label     string `json:"label"`
		PeerCount int    `json:"peer_count"`
		P2PMode   string `json:"p2p_mode"`
	}
	nodeMap := make(map[string]*topoNode)
	var edges [][2]string
	for _, p := range peers {
		if _, ok := nodeMap[p.AgentID]; !ok {
			nodeMap[p.AgentID] = &topoNode{ID: p.AgentID, Label: p.AgentID, P2PMode: "relay"}
		}
		if _, ok := nodeMap[p.PeerID]; !ok {
			nodeMap[p.PeerID] = &topoNode{ID: p.PeerID, Label: p.PeerID, P2PMode: "relay"}
		}
		edges = append(edges, [2]string{p.AgentID, p.PeerID})
	}
	nodes := make([]topoNode, 0, len(nodeMap))
	for _, n := range nodeMap {
		nodes = append(nodes, *n)
	}
	type topoEdge struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	edgeList := make([]topoEdge, 0, len(edges))
	for _, e := range edges {
		edgeList = append(edgeList, topoEdge{From: e[0], To: e[1]})
	}
	respond(c, gin.H{"nodes": nodes, "edges": edgeList})
}

func (s *Server) handleAPITranslationsStats(c *gin.Context) {
	stats := GetTranslationStats()
	missing := make(map[string][]string)
	for lang := range SupportedLanguages {
		missing[lang] = GetMissingTranslations(lang)
	}
	allKeys := GetAllTranslationKeys()
	respond(c, gin.H{
		"stats":      stats,
		"total_keys": len(allKeys),
		"missing":    missing,
	})
}

func (s *Server) handleAPITimelineData(c *gin.Context) {
	type timelineEntry struct {
		ID        uint      `json:"id"`
		Timestamp time.Time `json:"timestamp"`
		Type      string    `json:"type"`
		User      string    `json:"user"`
		Action    string    `json:"action"`
		Details   string    `json:"details"`
		AgentID   string    `json:"agent_id"`
		IP        string    `json:"ip"`
		Success   bool      `json:"success"`
	}

	events := make([]timelineEntry, 0)

	// Audit logs
	var auditLogs []struct {
		ID        uint
		CreatedAt time.Time
		User      string
		Action    string
		Details   string
		AgentID   string
		IP        string
		Success   bool
	}
	if err := s.auditTenantScope(s.db.Table("audit_logs"), c).
		Select("id, created_at, \"user\", action, details, agent_id, ip, success").
		Order("created_at DESC").Limit(200).Find(&auditLogs).Error; err != nil {
		// The timeline merges two feeds; dropping one silently would show
		// a partial history as if it were complete.
		handleQueryError(c, err, "Failed to query audit logs for timeline")
		return
	}
	for _, l := range auditLogs {
		events = append(events, timelineEntry{
			ID: l.ID, Timestamp: l.CreatedAt, Type: "audit",
			User: l.User, Action: l.Action, Details: l.Details,
			AgentID: l.AgentID, IP: l.IP, Success: l.Success,
		})
	}

	// Recent tasks
	// Dest is db.Task so Task.AfterFind decrypts Command for the
	// SensitiveTaskTypes; the bare struct rendered an "FC2ENC:..." blob as the
	// event's action text.
	var tasks []db.Task
	if err := s.tenantScope(s.db.Table("tasks"), c).
		Select("id, created_at, agent_id, type, command, status").
		Order("created_at DESC").Limit(200).Find(&tasks).Error; err != nil {
		handleQueryError(c, err, "Failed to query tasks for timeline")
		return
	}
	for _, t := range tasks {
		events = append(events, timelineEntry{
			ID: t.ID, Timestamp: t.CreatedAt, Type: "task",
			Action:  fmt.Sprintf("[%s] %s %s", t.Status, t.Type, t.Command),
			AgentID: t.AgentID, Success: t.Status == "completed",
		})
	}

	respond(c, gin.H{"events": events, "total": len(events)})
}

// buildChainEntries loads the agent parent/child relations for the chain
// topology views. A failed read returns an error so callers answer 500
// instead of drawing an empty topology that reads as "no agents".
func (s *Server) buildChainEntries(c *gin.Context) ([]gin.H, error) {
	var agents []db.Implant
	if err := s.tenantScope(s.db, c).
		Select("id, hostname, parent_agent_id").
		Order("last_seen desc").Limit(5000).Find(&agents).Error; err != nil {
		return nil, err
	}
	entries := make([]gin.H, 0, len(agents))
	for _, a := range agents {
		entries = append(entries, gin.H{
			"id":        a.ID,
			"hostname":  a.Hostname,
			"parent_id": a.ParentAgentID,
		})
	}
	return entries, nil
}

// respondChainEntries answers a chain-topology request, mapping a failed
// relation load to a 500 (never an empty topology).
func (s *Server) respondChainEntries(c *gin.Context, key string) {
	entries, err := s.buildChainEntries(c)
	if err != nil {
		handleQueryError(c, err, "Failed to build chain entries")
		return
	}
	respond(c, gin.H{key: entries})
}

func (s *Server) handleAPIChainGraph(c *gin.Context) {
	s.respondChainEntries(c, "nodes")
}

func (s *Server) handleAPIChainList(c *gin.Context) {
	s.respondChainEntries(c, "chains")
}

func (s *Server) handleDownloadBuild(c *gin.Context) {
	id := c.Param("id")
	var logEntry db.BuildLog
	if err := s.tenantScope(s.db, c).First(&logEntry, "id = ?", id).Error; err != nil {
		respondError(c, http.StatusNotFound, "build not found")
		return
	}
	if logEntry.OutputPath == "" {
		respondError(c, http.StatusNotFound, "no artifact available")
		return
	}
	if _, err := os.Stat(logEntry.OutputPath); os.IsNotExist(err) {
		respondError(c, http.StatusNotFound, "artifact file not found on disk")
		return
	}
	// serveFileSafe performs the canonical containment and symlink checks. Do
	// not duplicate them with a raw string-prefix test here: paths such as
	// "implants-evil" share the prefix of the real directory and make that
	// check misleading, while the helper already handles all path boundaries.
	serveFileSafe(c, logEntry.OutputPath, s.implantDataDir(), logEntry.Filename)
}

func (s *Server) handleConfigReload(c *gin.Context) {
	if s.configReloader == nil {
		respondError(c, http.StatusServiceUnavailable, "config reloader not initialized")
		return
	}

	if err := s.configReloader.Reload(); err != nil {
		slog.Error("Config reload failed", "err", err)
		respondError(c, http.StatusInternalServerError, sanitizeError(err, "Config reload"))
		return
	}

	s.LogAuditRecord(c, "config_reload", "system", "", "Configuration reloaded from disk", true, nil)
	respond(c, gin.H{"message": "configuration reloaded"})
}

func (s *Server) handleSettingsMaintenancePurge(c *gin.Context) {
	if !s.requireGlobalAdmin(c) {
		return
	}
	retentionDays := s.cleanupRetentionDays()
	cutoff := time.Now().AddDate(0, 0, -retentionDays)

	type purgeResult struct {
		Table string `json:"table"`
		Count int64  `json:"count"`
	}
	var results []purgeResult

	tables := []struct {
		name string
		col  string
	}{
		{"build_logs", "created_at"},
		{"tasks", "created_at"},
		{"chat_messages", "created_at"},
		// NOTE: audit_logs / opsec_history / circuit_breaker_events are
		// deliberately NOT purgable here. Forensic timelines are governed
		// solely by server.audit_retention_days (floor 90d) in the automatic
		// cleanup; a one-click UI purge must never erase the tamper chain.
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		for _, table := range tables {
			var count int64
			if err := tx.Table(table.name).Where(table.col+" < ?", cutoff).Count(&count).Error; err != nil {
				return fmt.Errorf("count %s: %w", table.name, err)
			}
			if count == 0 {
				continue
			}
			result := tx.Table(table.name).Where(table.col+" < ?", cutoff).Delete(nil)
			if result.Error != nil {
				return fmt.Errorf("delete %s: %w", table.name, result.Error)
			}
			if result.RowsAffected != count {
				return fmt.Errorf("delete %s: removed %d of %d rows", table.name, result.RowsAffected, count)
			}
			results = append(results, purgeResult{Table: table.name, Count: count})
		}
		return nil
	})
	if err != nil {
		slog.Error("Failed to purge maintenance data", "error", err)
		respondError(c, http.StatusInternalServerError, "failed to purge maintenance data")
		return
	}

	s.LogAuditRecord(c, "maintenance_purge", "system", "", fmt.Sprintf("Purged data older than %d days (forensic tables excluded)", retentionDays), true, nil)
	respond(c, gin.H{"retention_days": retentionDays, "purged": results, "excluded": []string{"audit_logs", "opsec_history", "circuit_breaker_events"}})
}

// ── Agent Chain ──────────────────────────────────────────────────────

func (s *Server) handleAgentChainGet(c *gin.Context) {
	s.respondChainEntries(c, "chain")
}

func (s *Server) handleAgentChainSet(c *gin.Context) {
	// The agent comes from the PATH param (:id) — the UI and OpenAPI spec
	// never send a body agent_id, so the body-only read 400'd every call
	// (feature dead end-to-end). The body may still carry parent_id.
	var req struct {
		ParentID string `json:"parent_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "invalid request")
		return
	}
	agentID := c.Param("id")
	if agentID == "" {
		respondError(c, http.StatusBadRequest, "agent_id is required")
		return
	}
	if _, ok := s.getAgentOrFail(c, agentID); !ok {
		return
	}
	if agentID == req.ParentID {
		respondError(c, http.StatusBadRequest, "agent cannot be its own parent")
		return
	}
	// Ancestor-cycle guard: walking parent_agent_id from the new parent must
	// never reach the child, or proxy chains loop forever.
	if req.ParentID != "" {
		seen := map[string]bool{agentID: true}
		cur := req.ParentID
		for depth := 0; cur != "" && depth < 64; depth++ {
			if seen[cur] {
				respondError(c, http.StatusBadRequest, "chain cycle detected: parent already routes through this agent")
				return
			}
			seen[cur] = true
			parent, ok := s.getAgentOrFail(c, cur)
			if !ok {
				return
			}
			cur = parent.ParentAgentID
		}
	}
	if err := s.tenantScope(s.db.Model(&db.Implant{}), c).Where("id = ?", agentID).Update("parent_agent_id", req.ParentID).Error; err != nil {
		respondError(c, http.StatusInternalServerError, sanitizeError(err, "Update agent chain"))
		return
	}
	s.LogAuditRecord(c, "agent_chain_set", "agents", agentID, fmt.Sprintf("Parent set to %s", req.ParentID), true, nil)
	respond(c, gin.H{})
}

func (s *Server) handleAgentChainClear(c *gin.Context) {
	// Path param is the source of truth (see handleAgentChainSet).
	agentID := c.Param("id")
	if agentID == "" {
		respondError(c, http.StatusBadRequest, "agent_id is required")
		return
	}
	if _, ok := s.getAgentOrFail(c, agentID); !ok {
		return
	}
	if err := s.tenantScope(s.db.Model(&db.Implant{}), c).Where("id = ?", agentID).Update("parent_agent_id", "").Error; err != nil {
		respondError(c, http.StatusInternalServerError, sanitizeError(err, "Clear agent chain"))
		return
	}
	s.LogAuditRecord(c, "agent_chain_clear", "agents", agentID, "Chain cleared", true, nil)
	respond(c, gin.H{})
}

// ── Mesh Route ───────────────────────────────────────────────────────

func (s *Server) handleMeshRoute(c *gin.Context) {
	// :agentId path param (the UI posts to /mesh/route/<id> with a body;
	// the old c.Query read made this endpoint an unconditional 400).
	agentID := c.Param("agentId")
	if agentID == "" {
		respondError(c, http.StatusBadRequest, "agent_id is required")
		return
	}
	if _, ok := s.getAgentOrFail(c, agentID); !ok {
		return
	}
	var req struct {
		ParentID string `json:"parent_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "invalid request")
		return
	}
	if req.ParentID != "" && req.ParentID != agentID {
		if _, ok := s.getAgentOrFail(c, req.ParentID); !ok {
			return
		}
		// Persist the requested mesh route on the implant record.
		if err := s.tenantScope(s.db.Model(&db.Implant{}), c).Where("id = ?", agentID).
			Update("parent_id", req.ParentID).Error; err != nil {
			respondError(c, http.StatusInternalServerError, sanitizeError(err, "Set mesh route"))
			return
		}
		s.LogAuditRecord(c, "mesh_route_set", "agents", agentID, fmt.Sprintf("Mesh parent set to %s", req.ParentID), true, nil)
	}
	visible, ok := s.visibleAgentIDSubquery(c)
	if !ok {
		respond(c, gin.H{"peers": []db.MeshPeer{}})
		return
	}
	var peers []db.MeshPeer
	query := s.db.Where("(agent_id = ? OR peer_id = ?)", agentID, agentID).
		Where("agent_id IN (?)", visible).
		Where("peer_id IN (?)", visible)
	if err := query.Limit(500).Find(&peers).Error; err != nil {
		// An empty 200 here reads as "this agent has no mesh peers".
		handleQueryError(c, err, "Failed to query mesh route")
		return
	}
	respond(c, gin.H{"peers": peers})
}
