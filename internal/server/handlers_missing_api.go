package server

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
	"gorm.io/gorm"
)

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
