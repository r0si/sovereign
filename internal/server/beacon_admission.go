package server

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

// beaconAdmission bounds how many beacon requests are inside the handler at once.
//
// The beacon rate limiter counts arrivals per window; it does not bound work in progress.
// A burst therefore turned into a pile of goroutines each holding a database connection,
// and the console, /ready and the audit writer queued behind them — the same shape the
// one-connection pool used to cause, only with the pool wide enough to hide it from the
// server and not from PostgreSQL.
//
// Shedding with 503 + Retry-After is safe here because the implant treats 429/503 as
// transient: it requeues the frame's results, keeps its ECDH session (only 400 resets it)
// and raises its backoff floor from the header (agent_transport.go). So the request is
// not lost, it comes back later - which is the behaviour an overloaded server wants.
func (s *Server) beaconAdmission() gin.HandlerFunc {
	if s.beaconInFlight == nil {
		return func(c *gin.Context) { c.Next() }
	}
	wait := s.beaconInFlightWait
	if wait < 0 {
		wait = 0
	}
	return func(c *gin.Context) {
		select {
		case s.beaconInFlight <- struct{}{}:
			defer func() { <-s.beaconInFlight }()
			c.Next()
			return
		default:
		}
		// Full: give a short burst a chance to drain before shedding. A timer rather than
		// a blocking send so a client that hangs up does not leave a sender behind.
		deadline := time.NewTimer(wait)
		defer deadline.Stop()
		select {
		case s.beaconInFlight <- struct{}{}:
			defer func() { <-s.beaconInFlight }()
			c.Next()
		case <-deadline.C:
			if s.metrics != nil && s.metrics.BeaconShedTotal != nil {
				s.metrics.BeaconShedTotal.Add(1)
			}
			// One second is short enough that a beacon retries inside its own sleep
			// window and long enough that a thundering herd spreads out.
			c.Header("Retry-After", "1")
			respondError(c, http.StatusServiceUnavailable, "beacon plane saturated; retry after the Retry-After interval")
			c.Abort()
		case <-c.Request.Context().Done():
			c.Abort()
		}
	}
}

// beaconInFlightLimitFromConfig builds the semaphore from the live config. Nil means the
// operator disabled the cap (rate_limit.beacon.max_in_flight: 0).
func beaconInFlightLimitFromConfig(maxInFlight int) chan struct{} {
	if maxInFlight <= 0 {
		return nil
	}
	if maxInFlight > 1024 {
		maxInFlight = 1024
	}
	return make(chan struct{}, maxInFlight)
}

// retryAfterSeconds is the value written into the header, kept parseable for clients that
// read it as a number.
func retryAfterSeconds(d time.Duration) string {
	secs := int(d / time.Second)
	if secs < 1 {
		secs = 1
	}
	return strconv.Itoa(secs)
}
