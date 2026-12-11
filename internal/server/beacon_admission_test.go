package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// admissionRouter wires one handler behind the admission middleware, so the test measures
// the middleware and nothing else.
func admissionRouter(s *Server, handler gin.HandlerFunc) *gin.Engine {
	router := gin.New()
	router.POST("/beacon", s.beaconAdmission(), handler)
	return router
}

// TestBeaconAdmissionBoundsInFlight is the property the cap exists for: the number of
// requests inside the handler never exceeds the configured size, even when more arrive.
func TestBeaconAdmissionBoundsInFlight(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := &Server{beaconInFlight: make(chan struct{}, 3), beaconInFlightWait: 2 * time.Second}

	var mu sync.Mutex
	inHandler, peak := 0, 0
	release := make(chan struct{})
	handler := func(c *gin.Context) {
		mu.Lock()
		inHandler++
		if inHandler > peak {
			peak = inHandler
		}
		mu.Unlock()
		<-release
		mu.Lock()
		inHandler--
		mu.Unlock()
		c.Status(http.StatusOK)
	}
	router := admissionRouter(s, handler)

	const total = 12
	var wg sync.WaitGroup
	codes := make([]int, total)
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/beacon", strings.NewReader("{}")))
			codes[idx] = w.Code
		}(i)
	}

	// Let the three slots fill, then release everything and let the rest drain.
	time.Sleep(120 * time.Millisecond)
	close(release)
	wg.Wait()

	mu.Lock()
	observedPeak := peak
	mu.Unlock()
	if observedPeak > 3 {
		t.Fatalf("peak in-flight handlers = %d, want <= 3", observedPeak)
	}
	if observedPeak == 0 {
		t.Fatal("no request reached the handler; the test measured nothing")
	}
	for i, code := range codes {
		if code != http.StatusOK {
			t.Fatalf("request %d = %d, want 200 (3 slots + 2s wait are enough for 12 short requests)", i, code)
		}
	}
}

// TestBeaconAdmissionShedsWithRetryAfter pins the overload answer: when every slot stays
// occupied past the wait, the request is refused with 503 + Retry-After instead of
// queueing forever. The implant treats 503 as transient and requeues, so this is a delay,
// not a lost result.
func TestBeaconAdmissionShedsWithRetryAfter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := &Server{beaconInFlight: make(chan struct{}, 1), beaconInFlightWait: 50 * time.Millisecond}

	release := make(chan struct{})
	handler := func(c *gin.Context) {
		<-release
		c.Status(http.StatusOK)
	}
	router := admissionRouter(s, handler)

	done := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/beacon", strings.NewReader("{}")))
		done <- w.Code
	}()
	// Wait until the single slot is taken.
	time.Sleep(60 * time.Millisecond)

	w := httptest.NewRecorder()
	start := time.Now()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/beacon", strings.NewReader("{}")))
	elapsed := time.Since(start)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("overflowing request = %d, want 503", w.Code)
	}
	if got := w.Header().Get("Retry-After"); got != "1" {
		t.Fatalf("Retry-After = %q, want \"1\"", got)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("shed decision took %s; it must not block on the occupied slot", elapsed)
	}
	close(release)
	if code := <-done; code != http.StatusOK {
		t.Fatalf("the admitted request = %d, want 200", code)
	}
}

// TestBeaconAdmissionDisabledMeansNoCap keeps the opt-out honest: max_in_flight 0 must
// pass requests straight through rather than building a zero-slot semaphore that refuses
// everything.
func TestBeaconAdmissionDisabledMeansNoCap(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := &Server{beaconInFlight: beaconInFlightLimitFromConfig(0), beaconInFlightWait: 0}
	if s.beaconInFlight != nil {
		t.Fatal("max_in_flight 0 must produce a nil semaphore")
	}
	router := admissionRouter(s, func(c *gin.Context) { c.Status(http.StatusOK) })
	for i := 0; i < 5; i++ {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/beacon", strings.NewReader("{}")))
		if w.Code != http.StatusOK {
			t.Fatalf("request %d = %d with the cap disabled, want 200", i, w.Code)
		}
	}
}
