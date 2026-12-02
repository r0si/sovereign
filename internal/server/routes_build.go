package server

import (
	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/server/middleware"
)

func (s *Server) registerGenerateRoutes(auth *gin.RouterGroup) {
	genRead := auth.Group("/")
	genRead.Use(middleware.RequirePermission(db.PermAgentsRead))
	{
		genRead.GET("/generate", s.handleGeneratePage)
		genRead.GET("/api/generate/profiles", s.handleListProfiles)
		genRead.GET("/api/generate/modules", s.handleAgentModules)
		genRead.GET("/generate/builds", s.handleBuildList)
		genRead.GET("/generate/builds/:id", s.handleBuildStatus)
		genRead.GET("/generate/builds/:id/download", s.handleBuildDownload)
		genRead.GET("/api/builds/effectiveness", s.handleBuildEffectiveness)
		// Why builds failed, grouped by cause: an environment problem and a code problem send an operator to different places.
		genRead.GET("/api/stats/builds/failures", s.handleBuildFailureStats)
		// Build cache observability: hit rate, entry count, disk usage.
		genRead.GET("/api/builds/cache/stats", s.handleBuildCacheStats)
		// What the SERVER needs in order to build, checked as the server's own user: these environment failures otherwise surface only
		// as a failed compile.
		genRead.GET("/api/generate/toolchain", s.handleBuildToolchain)
	}
	genWrite := auth.Group("/")
	genWrite.Use(middleware.RequirePermission(db.PermAgentsWrite))
	{
		// Operators can clear the cache when disk is tight or after a toolchain upgrade.
		genWrite.POST("/api/builds/cache/clear", s.handleBuildCacheClear)
		genWrite.POST("/api/generate/profile", s.handleSaveProfile)
		genWrite.POST("/api/generate/profile/import", s.handleImportProfile)
		genWrite.POST("/api/generate/profile/import-text", s.handleImportProfileText)
		genWrite.POST("/api/generate/profile/validate", s.handleValidateProfile)
		genWrite.DELETE("/api/generate/profile/:name", s.handleDeleteProfile)
		genWrite.POST("/generate/exe", s.handleGenerateEXE)
		genWrite.POST("/generate/dll", s.handleGenerateDLL)
		genWrite.POST("/generate/ps1", s.handleGeneratePS1)
		genWrite.POST("/generate/linux", s.handleGenerateLinux)
		genWrite.POST("/generate/macos", s.handleGenerateMacOS)
		genWrite.POST("/generate/stager", s.handleGenerateStager)
		genWrite.POST("/generate/stager_linux", s.handleGenerateStagerLinux)
		genWrite.POST("/generate/one-liner", s.handleGenerateOneLiner)
		genWrite.POST("/generate/donut", s.handleGenerateDonut)
		genWrite.POST("/generate/shellcode", s.handleGenerateShellcode)
		genWrite.POST("/generate/delivery", s.handleGenerateDelivery)
	}
}

// registerListenerRoutes registers listener CRUD routes.

func (s *Server) registerListenerRoutes(auth *gin.RouterGroup) {
	listenersRead := auth.Group("/")
	listenersRead.Use(middleware.RequirePermission(db.PermListenersRead))
	{
		listenersRead.GET("/listeners", s.handleListenersPage)
		listenersRead.GET("/listeners/:id", s.handleListenerDetail)
		listenersRead.GET("/api/listeners", s.handleListListeners)
		listenersRead.GET("/api/listeners/:id", s.handleAPIGetListener)
	}
	listenersWrite := auth.Group("/")
	listenersWrite.Use(middleware.RequirePermission(db.PermListenersWrite))
	{
		listenersWrite.POST("/api/listeners", s.handleCreateListener)
		listenersWrite.PUT("/api/listeners/:id", s.handleUpdateListener)
		listenersWrite.POST("/api/listeners/:id/enable", s.handleEnableListener)
		listenersWrite.POST("/api/listeners/:id/disable", s.handleDisableListener)
	}
	listenersDelete := auth.Group("/")
	listenersDelete.Use(middleware.RequirePermission(db.PermListenersDelete))
	{
		listenersDelete.DELETE("/api/listeners/:id", s.handleDeleteListener)
	}
}

// registerReconRoutes registers pivoting, topology, loot, scanner, toolkit, timeline, report, lateral, templates, audit routes.
