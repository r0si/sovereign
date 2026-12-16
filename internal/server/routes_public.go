package server

import (
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/server/middleware"
)

// Public routes are split by plane, because the planes can be served by different
// engines (server.console_listen) or by one (the default). The operator entries must
// never land on the beacon engine: that is the port a redirector points at.
//
// registerOperatorPublicRoutes registers the API login endpoint and the console's own
// WebSockets. The login endpoint sits on the operator plane: the IP allowlist and mTLS
// gates apply before any credential processing. There is no browser UI served here;
// the Windows desktop client is the only console.
func (s *Server) registerOperatorPublicRoutes(engine *gin.Engine) {
	// The single-exe desktop has no account and no password: the login route
	// is not registered at all in that mode.
	if !s.noAccountAuth {
		loginRateLimiter := middleware.NewRateLimiter(s.ctx, LoginRequestRate, LoginRateWindow)
		engine.POST("/api/login", s.operatorPlaneGuard(), loginRateLimiter.Limit(), middleware.RequestBodyLimit(MaxJSONBodySize), s.handleLogin)
	}
	operatorWSRateLimiter := middleware.NewRateLimiter(s.ctx, 10, time.Minute)
	engine.GET("/ws", operatorWSRateLimiter.Limit(), s.handleWebSocket)
	engine.GET("/ws/operator", operatorWSRateLimiter.Limit(), s.operatorPlaneGuard(), s.handleOperatorWS)
}

// registerBeaconPublicRoutes registers what implants need: health/readiness for
// orchestrators, the payload and stager downloads, and the implant-facing WebSockets.
// These stay world-reachable by design, so they are also the routes that survive
// server.console_enabled: false.
func (s *Server) registerBeaconPublicRoutes(engine *gin.Engine) {
	healthRateLimiter := middleware.NewRateLimiter(s.ctx, 30, time.Minute)
	engine.GET("/health", healthRateLimiter.Limit(), s.handleHealthCheck)
	engine.GET("/ready", healthRateLimiter.Limit(), s.handleReadyCheck)
	// Public download paths are world-reachable by design (implants fetch
	// them) but must not be hammerable into disk/CPU exhaustion.
	downloadRateLimiter := middleware.NewRateLimiter(s.ctx, PublicDownloadRate, time.Minute)
	engine.GET("/payloads/:id/:filename", downloadRateLimiter.Limit(), s.handleServePayload)
	// The lazy stager fetches its encrypted stage-2 through a signed, single-use
	// URL, so this shares the public download budget rather than the operator plane.
	engine.GET("/stage/:token", downloadRateLimiter.Limit(), s.handleServeStage)

	// WebSocket endpoints: auth handled inside the handler (via cookie/query token)
	// to avoid redirect loops and support cookie-less connections.
	wsRateLimiter := middleware.NewRateLimiter(s.ctx, 10, time.Minute)
	engine.GET("/ws/beacon", wsRateLimiter.Limit(), s.handleWebSocketBeacon)
	engine.GET("/ws/rd/agent", wsRateLimiter.Limit(), s.handleRDWebRTCAgent)
	engine.GET("/extc2/ws", wsRateLimiter.Limit(), s.handleExternalC2WebSocket)
}

// The two halves above are registered by SetupRoutes: one engine when the planes share
// a listener, two when server.console_listen splits them.
