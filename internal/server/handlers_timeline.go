package server

import (
	"fmt"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
)

// TimelineEvent represents a unified timeline event
type TimelineEvent struct {
	ID        uint      `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	Type      string    `json:"type"` // audit, task, login, logout
	User      string    `json:"user"`
	Action    string    `json:"action"`
	Details   string    `json:"details"`
	AgentID   string    `json:"agent_id,omitempty"`
	AgentName string    `json:"agent_name,omitempty"`
	IP        string    `json:"ip,omitempty"`
	Success   bool      `json:"success"`
}

// handleTimelinePage renders the action timeline page
func (s *Server) handleTimelinePage(c *gin.Context) {
	stats := s.getNavStats(c)

	// Get filter parameters
	filterType := c.Query("type")
	filterUser := c.Query("user")
	filterAgent := c.Query("agent")

	data := gin.H{
		"Title":       "Sovereign - Action Timeline",
		"ActiveNav":   "timeline",
		"Stats":       stats,
		"FilterType":  filterType,
		"FilterUser":  filterUser,
		"FilterAgent": filterAgent,
	}
	s.renderPageOrJSON(c, data)
}

// handleTimelineData returns timeline events as JSON
func (s *Server) handleTimelineData(c *gin.Context) {
	events, err := s.buildTimelineEvents(c, c.Query("type"), c.Query("user"), c.Query("agent"), c.Query("from"), c.Query("to"))
	if err != nil {
		handleQueryError(c, err, "Failed to query timeline")
		return
	}
	respond(c, gin.H{
		"events": events,
		"total":  len(events),
	})
}

// buildTimelineEvents returns unified timeline events (audit logs + tasks)
// filtered by type/user/agent/date range, contained to the caller's tenant.
// Legacy operators keep the global view. Any failed feed or hostname lookup
// aborts the whole timeline rather than presenting partial history as complete.
func (s *Server) buildTimelineEvents(c *gin.Context, filterType, filterUser, filterAgent, dateFrom, dateTo string) ([]TimelineEvent, error) {
	limit := 200

	// Get audit logs
	var auditLogs []struct {
		ID        uint
		Timestamp time.Time
		User      string
		Action    string
		Details   string
		AgentID   string
		IP        string
		Success   bool
	}

	query := s.auditTenantScope(s.db.Table("audit_logs"), c).
		Select("id, created_at as timestamp, \"user\", action, details, agent_id, ip, success")

	if filterType != "" && filterType != "audit" {
		// Skip audit logs if filtering by other types
	} else {
		if filterUser != "" {
			query = query.Where("\"user\" LIKE ? ESCAPE '\\'", "%"+escapeLike(filterUser)+"%")
		}
		if filterAgent != "" {
			query = query.Where("agent_id LIKE ? ESCAPE '\\'", "%"+escapeLike(filterAgent)+"%")
		}
		if dateFrom != "" {
			query = query.Where("created_at >= ?", dateFrom)
		}
		if dateTo != "" {
			query = query.Where("created_at <= ?", dateTo)
		}
	}

	if err := query.Order("created_at desc").Limit(limit).Find(&auditLogs).Error; err != nil {
		return nil, fmt.Errorf("query timeline audit logs: %w", err)
	}

	// Get tasks
	// Dest is db.Task so Task.AfterFind decrypts Result/Error. A bare struct
	// scan left "FC2ENC:..." in the timeline's Details field whenever loot
	// encryption was on.
	var tasks []db.Task

	taskQuery := s.tenantScope(s.db.Table("tasks"), c).
		Select("id, created_at, agent_id, type, command, result, status")

	if filterType == "" || filterType == "task" {
		if filterAgent != "" {
			taskQuery = taskQuery.Where("agent_id LIKE ? ESCAPE '\\'", "%"+escapeLike(filterAgent)+"%")
		}
		if dateFrom != "" {
			taskQuery = taskQuery.Where("created_at >= ?", dateFrom)
		}
		if dateTo != "" {
			taskQuery = taskQuery.Where("created_at <= ?", dateTo)
		}
		if err := taskQuery.Order("created_at desc").Limit(limit).Find(&tasks).Error; err != nil {
			return nil, fmt.Errorf("query timeline tasks: %w", err)
		}
	}

	// Build unified timeline
	events := make([]TimelineEvent, 0)

	// Batch-load agent hostnames to avoid N+1 queries
	agentIDs := make(map[string]bool)
	for _, log := range auditLogs {
		if log.AgentID != "" {
			agentIDs[log.AgentID] = true
		}
	}
	for _, task := range tasks {
		if task.AgentID != "" {
			agentIDs[task.AgentID] = true
		}
	}
	agentNames := make(map[string]string)
	if len(agentIDs) > 0 {
		ids := make([]string, 0, len(agentIDs))
		for id := range agentIDs {
			ids = append(ids, id)
		}
		var agents []struct {
			ID       string
			Hostname string
		}
		if err := s.tenantScope(s.db.Table("implants"), c).
			Select("id, hostname").Where("id IN ?", ids).Find(&agents).Error; err != nil {
			return nil, fmt.Errorf("query timeline agent hostnames: %w", err)
		}
		for _, a := range agents {
			agentNames[a.ID] = a.Hostname
		}
	}

	// Add audit logs
	for _, log := range auditLogs {
		agentName := agentNames[log.AgentID]

		events = append(events, TimelineEvent{
			ID:        log.ID,
			Timestamp: log.Timestamp,
			Type:      "audit",
			User:      log.User,
			Action:    log.Action,
			Details:   log.Details,
			AgentID:   log.AgentID,
			AgentName: agentName,
			IP:        log.IP,
			Success:   log.Success,
		})
	}

	// Add tasks
	for _, task := range tasks {
		agentName := agentNames[task.AgentID]

		statusIcon := "[OK]"
		switch task.Status {
		case "failed", "error":
			statusIcon = "[FAIL]"
		case "pending":
			statusIcon = "[...]"
		}

		events = append(events, TimelineEvent{
			ID:        task.ID,
			Timestamp: task.CreatedAt,
			Type:      "task",
			Action:    fmt.Sprintf("[%s] %s %s", statusIcon, task.Type, task.Command),
			Details:   task.Result,
			AgentID:   task.AgentID,
			AgentName: agentName,
			Success:   task.Status == "completed",
		})
	}

	return events, nil
}

// handleTimelineExport exports timeline as CSV
