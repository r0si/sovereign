package server

import (
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/server/middleware"
)

func (s *Server) registerMiscRoutes(auth *gin.RouterGroup) {
	auth.GET("/api/update-check", s.handleUpdateCheck)
	auth.GET("/api/update-check/version", s.handleCheckVersion)
	// Refresh forces an outbound GitHub API call and rewrites the server's
	// update state, so it needs a write permission: a viewer used to be able
	// to trigger unlimited egress with it. Reading the status stays open to
	// every authenticated operator.
	auth.POST("/api/update-check/refresh",
		middleware.RequirePermission(db.PermSettingsWrite), s.handleRefreshUpdateCheck)
	auth.GET("/api/update-progress", s.handleUpdateProgress)

	auth.POST("/api/update-check/hot-update", middleware.RequireRole(db.RoleAdmin), s.globalAdminOnly(), s.handleHotUpdate)

	miscWrite := auth.Group("/")
	miscWrite.Use(middleware.RequirePermission(db.PermAgentsWrite))
	{
		miscWrite.POST("/api/agents/:id/profile-rotate", s.handleProfileRotate)
	}

	// Screenshots sit on the operator engine (blob path) rather than the auth group,
	// so they must re-apply the operator-plane guard and a dedicated rate limit —
	// AuthRequired alone left CIDR/mTLS allowlist and per-user budget bypassed. The
	// operator engine is the console listener when the planes are split.
	screenshotRate := middleware.NewRateLimiter(s.ctx, 120, time.Minute)
	s.operatorEngine().GET("/screenshots/:agent_id/:filename",
		s.operatorPlaneGuard(),
		s.operatorAuth(),
		middleware.RequirePermission(db.PermAgentsRead),
		screenshotRate.Limit(),
		s.handleServeScreenshot)
}

// registerAutomationRoutes registers automation rules and BOF repository routes.

func (s *Server) registerAutomationRoutes(auth *gin.RouterGroup) {
	autoRead := auth.Group("/")
	autoRead.Use(middleware.RequirePermission(db.PermAutomationRead))
	{
		autoRead.GET("/api/webhooks", s.handleListWebhooks)
		autoRead.GET("/api/bof/repos", s.handleBOFRepoIndex)
	}

	autoWrite := auth.Group("/")
	autoWrite.Use(middleware.RequirePermission(db.PermAutomationWrite))
	{
		autoWrite.POST("/api/webhooks", s.handleCreateWebhook)
		autoWrite.DELETE("/api/webhooks/:id", s.handleDeleteWebhook)
		autoWrite.POST("/api/webhooks/test", s.handleTestWebhook)
		autoWrite.POST("/api/bof/repos/import", s.handleBOFRepoImport)
		// A fixed rule must be clearable, or the readiness warning never goes
		// away (the counters are in memory and only grow).
		autoWrite.POST("/api/automation/action-stats/reset", s.handleResetAutomationActionStats)
	}
}

// The diagnostics budget, stated once so the limiter and the capabilities document cannot disagree about it.
//
// A client that knows the ceiling can back off before it gets a 429, which is the difference between a polite integration
// and one that spends its first minute being throttled.
const (
	diagnosticRateLimitRequests = 120
	diagnosticRateLimitWindow   = time.Minute
)
