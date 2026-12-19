package server

import (
	"github.com/gin-gonic/gin"
	"github.com/r0si/zshell/internal/db"
	"github.com/r0si/zshell/internal/server/middleware"
)

func (s *Server) registerTaskRoutes(auth *gin.RouterGroup) {
	tasksRead := auth.Group("/")
	tasksRead.Use(middleware.RequirePermission(db.PermTasksRead))
	{
		tasksRead.GET("/tasks", s.handleTaskHistory)
		// The shared protocol registry, for console discovery and automation.
		tasksRead.GET("/api/tasks/specs", s.handleTaskSpecs)
		tasksRead.GET("/tasks/export", s.handleExportTasks)
		// What the download surface accepts, derived from the code that enforces it.
		tasksRead.GET("/api/exports/capabilities", s.handleExportCapabilities)
		// Why tasks fail, grouped by reason, type or agent.
		tasksRead.GET("/api/stats/tasks/failures", s.handleTaskFailureStats)
		// The same normalisation, across tasks and notifications: what shape of failure dominates right now.
		tasksRead.GET("/api/stats/failures/signatures", s.handleFailureSignatures)
		// Which beacon is backed up - a queue question, not a failure question.
		tasksRead.GET("/api/stats/tasks/queue", s.handleTaskQueueStats)
		tasksRead.GET("/tasks/:taskId", s.handleGetTaskStatus)
		// The same task, streamed: one SSE connection instead of a polling loop, so
		// automation stops re-inventing "poll until it stops changing".
		tasksRead.GET("/tasks/:taskId/stream", s.handleTaskStream)
		// A file is what an operator wants for a large result; the JSON detail stays for the UI.
		tasksRead.GET("/tasks/:taskId/output", s.handleDownloadTaskOutput)
		tasksRead.POST("/tasks/batch-status", s.handleBatchTaskStatus)
	}

	tasksWrite := auth.Group("/")
	tasksWrite.Use(middleware.RequirePermission(db.PermAgentsWrite))
	{
		tasksWrite.POST("/tasks/:taskId/approve", s.handleApproveTask)
		tasksWrite.POST("/tasks/:taskId/reject", s.handleRejectTask)
		// Re-run only the failures that share one shape: after fixing a link, "the timeouts" is the useful set.
		tasksWrite.POST("/tasks/rerun-by-signature", s.handleRerunBySignature)
		// Side-effect-free dry run: runs the creation gates and reports every
		// check (RoE, OPSEC, capability, kill-switch, window, approval) without
		// queuing a task. POST because it carries a proposed command body.
		tasksWrite.POST("/api/tasks/preflight", s.handlePreflightTask)
	}

	auth.POST("/logout", s.handleLogout)
}

// registerCredentialRoutes registers credential management routes.

func (s *Server) registerCredentialRoutes(auth *gin.RouterGroup) {
	credsRead := auth.Group("/")
	credsRead.Use(middleware.RequirePermission(db.PermCredsRead))
	{
		credsRead.GET("/credentials", s.handleCredentialsPage)
		credsRead.GET("/credentials/options", s.handleCredentialOptions)
		credsRead.GET("/api/credentials/options", s.handleCredentialOptions)
		credsRead.GET("/credentials/:cred_id", s.handleGetCredential)
	}
	credsWrite := auth.Group("/")
	credsWrite.Use(middleware.RequirePermission(db.PermCredsWrite))
	{
		credsWrite.POST("/credentials/add", s.handleAddCredential)
		credsWrite.PUT("/credentials/:cred_id", s.handleUpdateCredential)
		credsWrite.POST("/credentials/batch/tags", s.handleBatchAddTags)
		credsWrite.POST("/credentials/batch/verify", s.handleBatchVerifyCredentials)
		credsWrite.POST("/credentials/:cred_id/confirm", s.handleToggleConfirmed)
		credsWrite.POST("/credentials/:cred_id/usage", s.apiRecordUsage)
	}
	credsDelete := auth.Group("/")
	credsDelete.Use(middleware.RequirePermission(db.PermCredsDelete))
	{
		credsDelete.DELETE("/credentials/:cred_id", s.handleDeleteCredential)
	}
}

// registerUserRoutes registers documentation, AI, WebSocket, tokens, user management, SOCKS sessions, and scripting routes.
