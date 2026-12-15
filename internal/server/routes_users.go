package server

import (
	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/server/middleware"
)

func (s *Server) registerUserRoutes(auth *gin.RouterGroup) {
	admin := auth.Group("/")
	admin.Use(middleware.RequireAdmin())
	{
		admin.GET("/docs", s.handleDocsPage)
		admin.GET("/api/saved-views", s.handleListSavedViews)
		admin.POST("/api/saved-views", s.handleCreateSavedView)
		admin.DELETE("/api/saved-views/:id", s.handleDeleteSavedView)
		admin.GET("/api/docs", s.handleAPIDocsRedirect)
		admin.GET("/api/docs/", s.handleAPIDocs)
		admin.GET("/api/docs/openapi.yaml", s.handleAPIDocsYAML)
		admin.GET("/tokens", s.handleGlobalTokensPage)
		admin.GET("/socks/sessions", s.handleGetSocksSessions)

		admin.GET("/ai", s.handleAIPage)
		admin.POST("/ai/chat", s.handleAIChat) // compatibility endpoint
		admin.GET("/ai/sessions", s.handleAISessionsList)
		admin.POST("/ai/sessions", s.handleAISessionsCreate)
		admin.GET("/ai/sessions/:id/messages", s.handleAISessionsGet)
		admin.POST("/ai/sessions/:id/messages", s.handleAISessionsMessages)
		admin.POST("/ai/sessions/:id/branch", s.handleAISessionBranch)
		admin.PUT("/ai/sessions/:id", s.handleAISessionsUpdate)
		admin.DELETE("/ai/sessions/:id", s.handleAISessionsDelete)

		admin.POST("/api/ai/runs", s.handleAIRunsCreate)
		admin.GET("/api/ai/runs", s.handleAIRunsList)
		admin.GET("/api/ai/runs/:id", s.handleAIRunsGet)
		admin.GET("/api/ai/runs/:id/events", s.handleAIRunEvents)
		admin.POST("/api/ai/runs/:id/cancel", s.handleAIRunCancel)
		admin.GET("/api/ai/intents", s.handleAIIntentsList)
		admin.POST("/api/ai/intents/:id/approve", s.handleAIIntentApprove)
		admin.POST("/api/ai/intents/:id/reject", s.handleAIIntentReject)
		admin.GET("/api/ai/profiles", s.handleAIProfilesList)
		admin.GET("/api/ai/sessions/:id/attachments", s.handleAIAttachmentsList)
		admin.POST("/api/ai/sessions/:id/attachments", s.handleAIAttachmentsUpload)
		admin.DELETE("/api/ai/attachments/:attachmentID", s.handleAIAttachmentDelete)
		admin.GET("/api/ai/knowledge/collections", s.handleAIKnowledgeCollectionsList)
		admin.POST("/api/ai/knowledge/collections", s.handleAIKnowledgeCollectionCreate)
		admin.DELETE("/api/ai/knowledge/collections/:collectionID", s.handleAIKnowledgeCollectionDelete)
		admin.GET("/api/ai/knowledge/collections/:collectionID/sources", s.handleAIKnowledgeSourcesList)
		admin.DELETE("/api/ai/knowledge/collections/:collectionID/sources/:sourceID", s.handleAIKnowledgeSourceDelete)
		admin.POST("/api/ai/knowledge/collections/:collectionID/attachments/:attachmentID", s.handleAIKnowledgePromoteAttachment)
		admin.POST("/api/ai/knowledge/search", s.handleAIKnowledgeSearch)

		admin.POST("/ai/config", s.handleAIConfig)
		admin.POST("/api/ai/profiles", s.handleAIProfileCreate)
		admin.PUT("/api/ai/profiles/:id", s.handleAIProfileUpdate)
		admin.DELETE("/api/ai/profiles/:id", s.handleAIProfileDelete)
		admin.POST("/api/ai/profiles/:id/test", s.handleAIProfileTest)
	}
}

// registerCampaignRoutes registers campaigns, notifications, redirectors, and collab routes.
