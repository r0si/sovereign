package server

import (
	"time"

	"github.com/r0si/sovereign/internal/server/middleware"
)

func (s *Server) registerPublicRoutes() {
	// Login endpoints sit on the operator plane: the IP allowlist and mTLS
	// gates apply before any credential processing. Beacon, payload,
	// health routes below stay world-reachable by design.
	// The login rate limiter bounds request volume per IP; the failure
	// lockout inside handleLogin still governs bad-password attempts.
	//
	// A beacon-only instance (server.console_enabled: false) registers none of the
	// operator-plane entries here: a redirector's backend must not answer a login
	// page, a language setter or the console's WebSocket.
	if s.consoleEnabled() {
		loginRateLimiter := middleware.NewRateLimiter(s.ctx, LoginRequestRate, LoginRateWindow)
		s.router.GET("/login", s.operatorPlaneGuard(), s.handleLoginPage)
		s.router.POST("/login", s.operatorPlaneGuard(), loginRateLimiter.Limit(), middleware.RequestBodyLimit(MaxJSONBodySize), s.handleLogin)
		s.router.POST("/api/login", s.operatorPlaneGuard(), loginRateLimiter.Limit(), middleware.RequestBodyLimit(MaxJSONBodySize), s.handleLogin)
		s.router.GET("/lang/set", s.handleSetLanguage)
		langRateLimiter := middleware.NewRateLimiter(s.ctx, 10, time.Minute)
		s.router.POST("/lang/set", middleware.RequestBodyLimit(MaxJSONBodySize), langRateLimiter.Limit(), s.handleSetLanguage)
		// The console's fan-out socket and the operator remote-desktop socket.
		operatorWSRateLimiter := middleware.NewRateLimiter(s.ctx, 10, time.Minute)
		s.router.GET("/ws", operatorWSRateLimiter.Limit(), s.handleWebSocket)
		s.router.GET("/ws/operator", operatorWSRateLimiter.Limit(), s.operatorPlaneGuard(), s.handleOperatorWS)
	}
	healthRateLimiter := middleware.NewRateLimiter(s.ctx, 30, time.Minute)
	s.router.GET("/health", healthRateLimiter.Limit(), s.handleHealthCheck)
	s.router.GET("/ready", healthRateLimiter.Limit(), s.handleReadyCheck)
	// Public download paths are world-reachable by design (implants fetch
	// them) but must not be hammerable into disk/CPU exhaustion.
	downloadRateLimiter := middleware.NewRateLimiter(s.ctx, PublicDownloadRate, time.Minute)
	s.router.GET("/payloads/:id/:filename", downloadRateLimiter.Limit(), s.handleServePayload)
	// The lazy stager fetches its encrypted stage-2 through a signed, single-use
	// URL, so this shares the public download budget rather than the operator plane.
	s.router.GET("/stage/:token", downloadRateLimiter.Limit(), s.handleServeStage)

	// WebSocket endpoints: auth handled inside the handler (via cookie/query token)
	// to avoid redirect loops and support cookie-less connections. The operator
	// sockets were registered with the operator plane above; these three carry
	// implants, so they exist on a beacon-only instance too.
	wsRateLimiter := middleware.NewRateLimiter(s.ctx, 10, time.Minute)
	s.router.GET("/ws/beacon", wsRateLimiter.Limit(), s.handleWebSocketBeacon)
	s.router.GET("/ws/rd/agent", wsRateLimiter.Limit(), s.handleRDWebRTCAgent)
	s.router.GET("/extc2/ws", wsRateLimiter.Limit(), s.handleExternalC2WebSocket)

}

// registerAgentRoutes registers dashboard and agent CRUD routes.
