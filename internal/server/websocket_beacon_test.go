package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// wsTestServer exposes only the beacon websocket route on a real listener, so
// the handler and both pumps run for real.
func wsTestServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	s := mustTenantServer(t)
	// The write pump selects on s.ctx; a nil context panics.
	if s.ctx == nil {
		s.ctx = context.Background()
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.ctx = ctx
	// Initialize before serving: sleeping after Dial does not synchronize a
	// test's direct hub reads with the handler's lazy initialization.
	s.wsHubOnce.Do(func() { s.wsHub = NewWebSocketHub() })
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/ws/beacon", s.handleWebSocketBeacon)
	var requests sync.WaitGroup
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		defer requests.Done()
		engine.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		srv.Close()
		// Close does not wait for hijacked handlers. They must finish adding
		// pumps before waiting for those pumps, and before DB fixture cleanup.
		requests.Wait()
		cancel()
		s.wg.Wait()
	})
	return s, srv
}

func wsURL(srv *httptest.Server, agentID string) string {
	base := "ws" + strings.TrimPrefix(srv.URL, "http")
	if agentID == "" {
		return base + "/ws/beacon"
	}
	return base + "/ws/beacon?agent_id=" + agentID
}

const testAgentUUID = "11111111-2222-3333-4444-555555555555"

// TestWebSocketBeaconRejectsInvalidAgentID pins the query validation: a
// malformed id closes the socket with a protocol error instead of being
// processed.
func TestWebSocketBeaconRejectsInvalidAgentID(t *testing.T) {
	_, srv := wsTestServer(t)
	conn, _, err := websocket.DefaultDialer.Dial(wsURL(srv, "not-a-uuid"), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, _, readErr := conn.ReadMessage()
	var closeErr *websocket.CloseError
	if !asWebsocketClose(readErr, &closeErr) {
		t.Fatalf("expected a close frame, got %v", readErr)
	}
	if closeErr.Code != websocket.CloseProtocolError {
		t.Fatalf("close code = %d, want %d", closeErr.Code, websocket.CloseProtocolError)
	}
}

// TestWebSocketBeaconRejectsGarbageFrame proves an unauthenticated frame is
// dropped without claiming a hub identity or tearing the provisional socket down.
func TestWebSocketBeaconRejectsGarbageFrame(t *testing.T) {
	s, srv := wsTestServer(t)
	conn, _, err := websocket.DefaultDialer.Dial(wsURL(srv, testAgentUUID), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	if err := conn.WriteMessage(websocket.TextMessage, []byte("this is not a beacon envelope")); err != nil {
		t.Fatalf("write garbage: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if beacon := s.wsHub.Get(testAgentUUID); beacon != nil {
		t.Fatal("unauthenticated connection claimed a hub identity")
	}
	_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "bye"))
	if err := conn.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

// TestWebSocketBeaconRejectsDuplicateConnection pins exclusivity after the
// first authenticated frame, including a connection that started under a
// different provisional query id.
func TestWebSocketBeaconRejectsDuplicateConnection(t *testing.T) {
	s, srv := wsTestServer(t)
	agent := v3TestAgent(t, s, testAgentUUID)
	first, _, err := websocket.DefaultDialer.Dial(wsURL(srv, testAgentUUID), nil)
	if err != nil {
		t.Fatalf("first dial: %v", err)
	}
	defer first.Close()
	if err := first.WriteMessage(websocket.BinaryMessage, []byte(agent.registerFrame())); err != nil {
		t.Fatal(err)
	}
	if _, _, err := first.ReadMessage(); err != nil {
		t.Fatalf("first registration response: %v", err)
	}

	second, _, err := websocket.DefaultDialer.Dial(wsURL(srv, "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"), nil)
	if err != nil {
		t.Fatalf("second dial: %v", err)
	}
	defer second.Close()
	if err := second.WriteMessage(websocket.BinaryMessage, []byte(agent.registerFrame())); err != nil {
		t.Fatal(err)
	}
	_ = second.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, _, readErr := second.ReadMessage()
	var closeErr *websocket.CloseError
	if !asWebsocketClose(readErr, &closeErr) {
		t.Fatalf("expected the duplicate to be closed, got %v", readErr)
	}
	if closeErr.Code != websocket.ClosePolicyViolation {
		t.Fatalf("close code = %d, want %d", closeErr.Code, websocket.ClosePolicyViolation)
	}
}

func TestWebSocketBeaconUnauthenticatedConnectionCannotOccupyAgentID(t *testing.T) {
	s, srv := wsTestServer(t)
	agent := v3TestAgent(t, s, testAgentUUID)
	first, _, err := websocket.DefaultDialer.Dial(wsURL(srv, testAgentUUID), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if err := first.WriteMessage(websocket.BinaryMessage, []byte(agent.registerFrame())); err != nil {
		t.Fatal(err)
	}
	if _, _, err := first.ReadMessage(); err != nil {
		t.Fatal(err)
	}
	registered := s.wsHub.Get(testAgentUUID)
	if registered == nil {
		t.Fatal("authenticated connection was not registered")
	}

	provisional, _, err := websocket.DefaultDialer.Dial(wsURL(srv, testAgentUUID), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer provisional.Close()
	time.Sleep(50 * time.Millisecond)
	if got := s.wsHub.Get(testAgentUUID); got != registered {
		t.Fatal("unauthenticated connection replaced or occupied the agent id")
	}
}

// asWebsocketClose reports whether err is a websocket close error.
func asWebsocketClose(err error, out **websocket.CloseError) bool {
	if err == nil {
		return false
	}
	ce, ok := err.(*websocket.CloseError)
	if !ok {
		return false
	}
	*out = ce
	return true
}

var _ = http.StatusOK
