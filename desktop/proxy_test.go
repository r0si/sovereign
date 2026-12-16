package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestProxy_NoTargetReturns503(t *testing.T) {
	p := NewProxy()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents", nil)
	req.Header.Set(proxyTokenHeader, p.Token())
	p.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid json response: %v", err)
	}
	if body["error"] != "no teamserver connected" {
		t.Fatalf("error = %q, want %q", body["error"], "no teamserver connected")
	}
}

func TestProxy_RequiresCapabilityToken(t *testing.T) {
	p := NewProxy()
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/agents", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("request without token = %d, want 401", rec.Code)
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents", nil)
	req.Header.Set(proxyTokenHeader, "wrong")
	p.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("request with wrong token = %d, want 401", rec.Code)
	}
}

func TestProxy_RewritesSetCookieForLoopback(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Add("Set-Cookie", "sovereign_session=abc123; Path=/; Domain=vps.example.com; HttpOnly; Secure; SameSite=None")
		w.Header().Add("Set-Cookie", "sovereign_csrf=tok456; Path=/; Secure; SameSite=Strict")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer upstream.Close()

	p := NewProxy()
	if err := p.SetTarget(upstream.URL, nil); err != nil {
		t.Fatalf("SetTarget: %v", err)
	}
	proxySrv := httptest.NewServer(p)
	defer proxySrv.Close()

	req, err := http.NewRequest(http.MethodGet, proxySrv.URL+"/api/login", nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	req.Header.Set(proxyTokenHeader, p.Token())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()

	cookies := resp.Header.Values("Set-Cookie")
	if len(cookies) != 2 {
		t.Fatalf("expected 2 Set-Cookie headers, got %d: %v", len(cookies), cookies)
	}
	joined := strings.ToLower(strings.Join(cookies, "\n"))
	if strings.Contains(joined, "domain=") {
		t.Fatalf("Domain attribute was not stripped: %v", cookies)
	}
	if strings.Contains(joined, "secure") {
		t.Fatalf("Secure attribute was not stripped: %v", cookies)
	}
	if !strings.Contains(joined, "httponly") {
		t.Fatalf("HttpOnly attribute must be preserved: %v", cookies)
	}
	if strings.Contains(joined, "samesite=none") {
		t.Fatalf("SameSite=None must be downgraded for loopback: %v", cookies)
	}
}

func TestProxy_ProxiesWebSocket(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		mt, msg, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_ = conn.WriteMessage(mt, append([]byte("echo:"), msg...))
	}))
	defer upstream.Close()

	p := NewProxy()
	if err := p.SetTarget(upstream.URL, nil); err != nil {
		t.Fatalf("SetTarget: %v", err)
	}
	proxySrv := httptest.NewServer(p)
	defer proxySrv.Close()

	wsURL := "ws" + strings.TrimPrefix(proxySrv.URL, "http") + "/ws?desktop_token=" + p.Token()
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial proxy ws: %v", err)
	}
	defer conn.Close()

	if err := conn.WriteMessage(websocket.TextMessage, []byte("ping")); err != nil {
		t.Fatalf("write: %v", err)
	}
	_, got, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(got) != "echo:ping" {
		t.Fatalf("got %q, want %q", string(got), "echo:ping")
	}
}
