package server

import (
	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/server/middleware"
)

func (s *Server) registerIntegrationRoutes(auth *gin.RouterGroup) {
	bhRead := auth.Group("/")
	bhRead.Use(middleware.RequirePermission(db.PermIntelRead))
	{
		bhRead.GET("/bloodhound/list", s.handleBloodHoundList)
		bhRead.GET("/bloodhound/status", s.handleBloodHoundStatus)
		bhRead.GET("/bloodhound/:id/download", s.handleBloodHoundDownload)
	}
	bhWrite := auth.Group("/")
	bhWrite.Use(middleware.RequirePermission(db.PermIntelWrite))
	{
		bhWrite.POST("/bloodhound/collect", s.handleBloodHoundCollect)
		bhWrite.DELETE("/bloodhound/:id", s.handleBloodHoundDelete)
		bhWrite.POST("/bloodhound/upload", s.handleBloodHoundUpload)
		bhWrite.POST("/bloodhound/result", s.handleBloodHoundResult)
	}

	opsecRead := auth.Group("/")
	opsecRead.Use(middleware.RequirePermission(db.PermOpsecRead))
	{
		opsecRead.GET("/opsec/history", s.handleOpsecHistory)
	}
	opsecWrite := auth.Group("/")
	opsecWrite.Use(middleware.RequirePermission(db.PermOpsecWrite))
	{
		opsecWrite.POST("/opsec/rules", s.handleOpsecRuleCreate)
		opsecWrite.DELETE("/opsec/rules/:name", s.handleOpsecRuleDelete)
	}

	intelRead := auth.Group("/")
	intelRead.Use(middleware.RequirePermission(db.PermIntelRead))
	{
		intelRead.GET("/cloud/:agentId/results", s.handleCloudResults)
	}
	intelWrite := auth.Group("/")
	intelWrite.Use(middleware.RequirePermission(db.PermIntelWrite))
	{
		intelWrite.POST("/cloud/steal", s.handleCloudSteal)
	}

	integrationRead := auth.Group("/")
	integrationRead.Use(middleware.RequirePermission(db.PermSettingsRead))
	{
		integrationRead.GET("/integrations", s.handleIntegrationsList)
		integrationRead.GET("/rportfwd/status", s.handleRPortFwdGlobalStatus)
	}
	integrationWrite := auth.Group("/")
	integrationWrite.Use(middleware.RequirePermission(db.PermSettingsWrite))
	{
		integrationWrite.POST("/integrations", s.handleIntegrationsCreate)
		integrationWrite.PUT("/integrations/:id", s.handleIntegrationsUpdate)
		integrationWrite.POST("/integrations/:id/toggle", s.handleIntegrationsToggle)
		integrationWrite.DELETE("/integrations/:id", s.handleIntegrationsDelete)
	}

	linkWrite := auth.Group("/")
	linkWrite.Use(middleware.RequirePermission(db.PermAgentsWrite))
	{
		linkWrite.POST("/agents/:id/link", s.handleLinkAgent)
		linkWrite.POST("/agents/:id/unlink", s.handleUnlinkAgent)
	}

	// Remote desktop: screens + input relay. Gate with the same
	// agents.read/write permissions as the rest of the agent surface —
	// previously these three routes only ran AuthRequired (any logged-in
	// session, including viewers) with no tenant check in the handlers.
	rdRead := auth.Group("/")
	rdRead.Use(middleware.RequirePermission(db.PermAgentsRead))
	{
		rdRead.GET("/ws/remote-desktop", s.handleRDWebSocket)
	}
	rdWrite := auth.Group("/")
	rdWrite.Use(middleware.RequirePermission(db.PermAgentsWrite))
	{
		rdWrite.POST("/rd/:id/screenshot", s.handleRDAPIScreenshot)
		// Live WebRTC signaling + input. The handler re-checks the operator
		// role/session ownership before upgrading; media itself is P2P/TURN.
		// Keep the operator-plane middleware here as well so CIDR/mTLS policy
		// applies to the live stream, not just the dashboard socket.
		rdWrite.GET("/ws/rd/operator", s.operatorPlaneGuard(), s.handleRDWebRTCSignal)
	}
}

// registerAPIKeyRoutes registers API key management routes (admin only).

func (s *Server) registerAPIKeyRoutes(auth *gin.RouterGroup) {
	apiKeys := auth.Group("/")
	apiKeys.Use(middleware.RequirePermission(db.PermSettingsWrite))
	{
		apiKeys.GET("/api/api-keys", s.handleListAPIKeys)
		apiKeys.POST("/api/api-keys", s.handleCreateAPIKey)
		apiKeys.DELETE("/api/api-keys/:id", s.handleRevokeAPIKey)
		apiKeys.POST("/api/api-keys/:id/rotate", s.handleRotateAPIKey)
	}
}
