package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	forgecrypto "github.com/r0si/zshell/internal/crypto"
	"github.com/r0si/zshell/internal/db"
)

// TestRDWebRTCMessageRelay drives the operator chat path: the message reaches
// the agent bounded and sanitized, an oversized one is refused without being
// forwarded, the dialog rate limit bites, and the agent's delivery report
// comes back to the operator.
func TestRDWebRTCMessageRelay(t *testing.T) {
	s := mustTenantServer(t)
	s.wsUpgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	if err := s.db.Create(&db.Implant{ID: "rd-msg", TenantID: 1, Hostname: "msg", Status: "online"}).Error; err != nil {
		t.Fatal(err)
	}
	s.cfg.WebRTC.Enabled = true
	sess, token, err := s.webRTCHub().createSession("rd-msg", 7, 1, webrtcStartOptions{}, 10*time.Minute)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	defer sess.end("test")

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/probe", func(c *gin.Context) {
		c.Set("user_role", db.RoleAdmin)
		c.Set("user_id", uint(7))
		s.handleRDWebRTCSignal(c)
	})
	engine.GET("/agent", s.handleRDWebRTCAgent)
	srv := httptest.NewServer(engine)
	defer srv.Close()

	agentPeer, _, err := websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(srv.URL, "http")+"/agent?session="+sess.ID+"&token="+token+"&agent=rd-msg", nil)
	if err != nil {
		t.Fatalf("dial agent: %v", err)
	}
	defer agentPeer.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/probe?session="+sess.ID, nil)
	if err != nil {
		t.Fatalf("dial operator: %v", err)
	}
	defer conn.Close()
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("opening frame: %v", err)
	}

	send := func(payload string) {
		t.Helper()
		if err := conn.WriteMessage(websocket.TextMessage, []byte(payload)); err != nil {
			t.Fatalf("operator write: %v", err)
		}
	}
	readJSON := func(c *websocket.Conn, wantType string, timeout time.Duration) map[string]any {
		t.Helper()
		deadline := time.Now().Add(timeout)
		for {
			_ = c.SetReadDeadline(deadline)
			_, raw, err := c.ReadMessage()
			if err != nil {
				t.Fatalf("read %s: %v", wantType, err)
			}
			var frame map[string]any
			if err := json.Unmarshal(raw, &frame); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if frame["type"] == wantType {
				return frame
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %s frame (last: %s)", wantType, raw)
			}
		}
	}

	send(`{"type":"message","title":"Notice","text":"please check the ticket"}`)
	frame := readJSON(agentPeer, "message", 3*time.Second)
	if frame["text"] != "please check the ticket" || frame["title"] != "Notice" {
		t.Fatalf("relayed message = %+v", frame)
	}

	// The agent reports the dialog outcome; the operator sees it.
	if err := agentPeer.WriteMessage(websocket.TextMessage,
		[]byte(`{"type":"message_status","status":"shown"}`)); err != nil {
		t.Fatalf("agent write: %v", err)
	}
	status := readJSON(conn, "message_status", 3*time.Second)
	if status["status"] != "shown" {
		t.Fatalf("message status = %+v", status)
	}

	// Oversized text is refused before the agent sees a dialog.
	big := strings.Repeat("a", MaxWebRTCMessageBytes+1)
	send(fmt.Sprintf(`{"type":"message","text":%q}`, big))
	rejected := readJSON(conn, "message_status", 3*time.Second)
	if !strings.Contains(fmt.Sprint(rejected["reason"]), "exceeds") {
		t.Fatalf("oversize refusal = %+v", rejected)
	}
	// Fill the rest of the window, then the next dialog is refused.
	for i := 1; i < MaxRemoteMessagesPerWindow; i++ {
		send(`{"type":"message","text":"ok"}`)
	}
	send(`{"type":"message","text":"one too many"}`)
	limited := readJSON(conn, "message_status", 3*time.Second)
	if !strings.Contains(fmt.Sprint(limited["reason"]), "rate limit") {
		t.Fatalf("rate-limit refusal = %+v", limited)
	}
}

// TestRDWebRTCKeyFeedRelay drives the live keystroke channel: the toggle
// reaches the agent, a keystroke delta reaches the operator, an oversized frame
// is dropped rather than relayed, and disabling reaches the agent.
func TestRDWebRTCKeyFeedRelay(t *testing.T) {
	s := mustTenantServer(t)
	s.wsUpgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	if err := s.db.Create(&db.Implant{ID: "rd-keys", TenantID: 1, Hostname: "keys", Status: "online"}).Error; err != nil {
		t.Fatal(err)
	}
	s.cfg.WebRTC.Enabled = true
	sess, token, err := s.webRTCHub().createSession("rd-keys", 7, 1, webrtcStartOptions{}, 10*time.Minute)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	defer sess.end("test")

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/probe", func(c *gin.Context) {
		c.Set("user_role", db.RoleAdmin)
		c.Set("user_id", uint(7))
		s.handleRDWebRTCSignal(c)
	})
	engine.GET("/agent", s.handleRDWebRTCAgent)
	srv := httptest.NewServer(engine)
	defer srv.Close()

	agentPeer, _, err := websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(srv.URL, "http")+"/agent?session="+sess.ID+"&token="+token+"&agent=rd-keys", nil)
	if err != nil {
		t.Fatalf("dial agent: %v", err)
	}
	defer agentPeer.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/probe?session="+sess.ID, nil)
	if err != nil {
		t.Fatalf("dial operator: %v", err)
	}
	defer conn.Close()
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("opening frame: %v", err)
	}

	send := func(payload string) {
		t.Helper()
		if err := conn.WriteMessage(websocket.TextMessage, []byte(payload)); err != nil {
			t.Fatalf("operator write: %v", err)
		}
	}
	readJSON := func(c *websocket.Conn, wantType string, timeout time.Duration) map[string]any {
		t.Helper()
		deadline := time.Now().Add(timeout)
		for {
			_ = c.SetReadDeadline(deadline)
			_, raw, err := c.ReadMessage()
			if err != nil {
				t.Fatalf("read %s: %v", wantType, err)
			}
			var frame map[string]any
			if err := json.Unmarshal(raw, &frame); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if frame["type"] == wantType {
				return frame
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %s frame (last: %s)", wantType, raw)
			}
		}
	}

	send(`{"type":"keys","enabled":true}`)
	on := readJSON(agentPeer, "keys", 3*time.Second)
	if on["enabled"] != true {
		t.Fatalf("enable frame = %+v", on)
	}

	if err := agentPeer.WriteMessage(websocket.TextMessage, []byte(`{"type":"keys","text":"whoami\r"}`)); err != nil {
		t.Fatalf("agent write: %v", err)
	}
	delta := readJSON(conn, "keys", 3*time.Second)
	if delta["text"] != "whoami\r" {
		t.Fatalf("keystroke delta = %+v", delta)
	}

	// A frame beyond the keystroke bound is not relayed.
	huge := fmt.Sprintf(`{"type":"keys","text":%q}`, strings.Repeat("k", MaxWebRTCKeysFrameBytes))
	if err := agentPeer.WriteMessage(websocket.TextMessage, []byte(huge)); err != nil {
		t.Fatalf("agent write huge: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(400 * time.Millisecond))
	if _, raw, err := conn.ReadMessage(); err == nil {
		t.Fatalf("an oversized keystroke frame was relayed: %d bytes", len(raw))
	}

	send(`{"type":"keys","enabled":false}`)
	off := readJSON(agentPeer, "keys", 3*time.Second)
	if off["enabled"] != false {
		t.Fatalf("disable frame = %+v", off)
	}
}

// TestRDWebRTCDifferentialToggle drives the live change-only mode switch: the
// operator's toggle reaches the agent, the agent's confirmation reaches the
// operator, and a missing flag is refused.
func TestRDWebRTCDifferentialToggle(t *testing.T) {
	s := mustTenantServer(t)
	s.wsUpgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	if err := s.db.Create(&db.Implant{ID: "rd-diff", TenantID: 1, Hostname: "diff", Status: "online"}).Error; err != nil {
		t.Fatal(err)
	}
	s.cfg.WebRTC.Enabled = true
	sess, token, err := s.webRTCHub().createSession("rd-diff", 7, 1, webrtcStartOptions{Differential: true}, 10*time.Minute)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	defer sess.end("test")

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/probe", func(c *gin.Context) {
		c.Set("user_role", db.RoleAdmin)
		c.Set("user_id", uint(7))
		c.Set("user", "alice")
		s.handleRDWebRTCSignal(c)
	})
	engine.GET("/agent", s.handleRDWebRTCAgent)
	srv := httptest.NewServer(engine)
	defer srv.Close()

	agentPeer, _, err := websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(srv.URL, "http")+"/agent?session="+sess.ID+"&token="+token+"&agent=rd-diff", nil)
	if err != nil {
		t.Fatalf("dial agent: %v", err)
	}
	defer agentPeer.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/probe?session="+sess.ID, nil)
	if err != nil {
		t.Fatalf("dial operator: %v", err)
	}
	defer conn.Close()
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("opening frame: %v", err)
	}

	send := func(payload string) {
		t.Helper()
		if err := conn.WriteMessage(websocket.TextMessage, []byte(payload)); err != nil {
			t.Fatalf("operator write: %v", err)
		}
	}
	readJSON := func(c *websocket.Conn, wantType string, timeout time.Duration) map[string]any {
		t.Helper()
		deadline := time.Now().Add(timeout)
		for {
			_ = c.SetReadDeadline(deadline)
			_, raw, err := c.ReadMessage()
			if err != nil {
				t.Fatalf("read %s: %v", wantType, err)
			}
			var frame map[string]any
			if err := json.Unmarshal(raw, &frame); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if frame["type"] == wantType {
				return frame
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %s frame (last: %s)", wantType, raw)
			}
		}
	}

	send(`{"type":"differential","enabled":true}`)
	on := readJSON(agentPeer, "differential", 3*time.Second)
	if on["enabled"] != true {
		t.Fatalf("differential toggle = %+v", on)
	}

	// The agent's confirmation reaches the operator.
	if err := agentPeer.WriteMessage(websocket.TextMessage,
		[]byte(`{"type":"differential","enabled":true}`)); err != nil {
		t.Fatalf("agent write: %v", err)
	}
	confirmed := readJSON(conn, "differential", 3*time.Second)
	if confirmed["enabled"] != true {
		t.Fatalf("confirmation = %+v", confirmed)
	}

	// A toggle without the flag is refused instead of restarting the pipeline.
	send(`{"type":"differential"}`)
	rejected := readJSON(conn, "differential", 3*time.Second)
	if !strings.Contains(fmt.Sprint(rejected["reason"]), "enabled") {
		t.Fatalf("missing-flag refusal = %+v", rejected)
	}
}

// TestWebRTCStartCarriesDifferential proves the start request's change-only
// flag survives into the encrypted task payload the agent reads.
func TestWebRTCStartCarriesDifferential(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := mustTenantServer(t)
	s.wsUpgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	s.cfg.WebRTC.Enabled = true
	s.cfg.WebRTC.TurnAddr = "127.0.0.1:0"
	s.cfg.WebRTC.PublicIP = "127.0.0.1"
	forgecrypto.InitLootEncryption(testStorageKeyHex)
	agent := db.Implant{ID: "rd-diff-start", TenantID: 1, Hostname: "diff", Status: "online", LastSeen: time.Now()}
	if err := s.db.Create(&agent).Error; err != nil {
		t.Fatalf("seed agent: %v", err)
	}

	engine := gin.New()
	engine.POST("/api/agents/:id/webrtc/start", func(c *gin.Context) {
		c.Set("user_role", db.RoleAdmin)
		c.Set("user_id", uint(7))
		s.handleWebRTCStart(c)
	})
	req := httptest.NewRequest(http.MethodPost, "/api/agents/rd-diff-start/webrtc/start",
		strings.NewReader(`{"width":1280,"height":720,"fps":30,"differential":true}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("start = %d: %s", w.Code, w.Body.String())
	}
	t.Cleanup(func() {
		if sess := s.webRTCHub().byAgentSession("rd-diff-start"); sess != nil {
			sess.end("test")
		}
	})

	var task db.Task
	if err := s.db.Where("agent_id = ? AND type = ?", "rd-diff-start", "screen_webrtc_start").First(&task).Error; err != nil {
		t.Fatalf("load start task: %v", err)
	}
	var payload struct {
		Settings struct {
			Differential bool `json:"differential"`
		} `json:"settings"`
	}
	if err := json.Unmarshal([]byte(task.Data), &payload); err != nil {
		t.Fatalf("task data: %v (%s)", err, task.Data)
	}
	if !payload.Settings.Differential {
		t.Fatal("differential flag did not survive into the agent payload")
	}
}

// TestWebRTCStartCarriesAudio proves the audio flag survives start → task
// payload, and that the toggle is relayed with a missing flag refused.
func TestWebRTCStartCarriesAudio(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := mustTenantServer(t)
	s.wsUpgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	s.cfg.WebRTC.Enabled = true
	s.cfg.WebRTC.TurnAddr = "127.0.0.1:0"
	s.cfg.WebRTC.PublicIP = "127.0.0.1"
	forgecrypto.InitLootEncryption(testStorageKeyHex)
	agent := db.Implant{ID: "rd-audio-start", TenantID: 1, Hostname: "audio", Status: "online", LastSeen: time.Now()}
	if err := s.db.Create(&agent).Error; err != nil {
		t.Fatalf("seed agent: %v", err)
	}

	engine := gin.New()
	engine.POST("/api/agents/:id/webrtc/start", func(c *gin.Context) {
		c.Set("user_role", db.RoleAdmin)
		c.Set("user_id", uint(7))
		s.handleWebRTCStart(c)
	})
	req := httptest.NewRequest(http.MethodPost, "/api/agents/rd-audio-start/webrtc/start",
		strings.NewReader(`{"width":1280,"height":720,"fps":30,"audio":true,"audio_mode":"speaker","audio_device":1,"audio_quality":"high"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("start = %d: %s", w.Code, w.Body.String())
	}
	t.Cleanup(func() {
		if sess := s.webRTCHub().byAgentSession("rd-audio-start"); sess != nil {
			sess.end("test")
		}
	})

	var task db.Task
	if err := s.db.Where("agent_id = ? AND type = ?", "rd-audio-start", "screen_webrtc_start").First(&task).Error; err != nil {
		t.Fatalf("load start task: %v", err)
	}
	var payload struct {
		Settings struct {
			Audio        bool   `json:"audio"`
			AudioMode    string `json:"audio_mode"`
			AudioDevice  int    `json:"audio_device"`
			AudioQuality string `json:"audio_quality"`
		} `json:"settings"`
	}
	if err := json.Unmarshal([]byte(task.Data), &payload); err != nil {
		t.Fatalf("task data: %v (%s)", err, task.Data)
	}
	if !payload.Settings.Audio {
		t.Fatal("audio flag did not survive into the agent payload")
	}
	if payload.Settings.AudioMode != "speaker" || payload.Settings.AudioDevice != 1 || payload.Settings.AudioQuality != "high" {
		t.Fatalf("audio source did not survive: mode=%q device=%d quality=%q",
			payload.Settings.AudioMode, payload.Settings.AudioDevice, payload.Settings.AudioQuality)
	}

	// Invalid source selections are refused before a task is issued.
	session := s.webRTCHub().byAgentSession("rd-audio-start")
	if session != nil {
		session.end("test")
	}
	for _, body := range []string{
		`{"width":1280,"height":720,"audio":true,"audio_mode":"line"}`,
		`{"width":1280,"height":720,"audio":true,"audio_device":99}`,
		`{"width":1280,"height":720,"audio":true,"audio_quality":"lossless"}`,
	} {
		bad := httptest.NewRequest(http.MethodPost, "/api/agents/rd-audio-start/webrtc/start", strings.NewReader(body))
		bad.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, bad)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %s = %d, want 400", body, rec.Code)
		}
	}
}

// TestRDWebRTCAudioToggle drives the live audio switch: the request reaches the
// agent, the agent's confirmation reaches the operator, and a missing flag is
// refused instead of starting a capture process.
func TestRDWebRTCAudioToggle(t *testing.T) {
	s := mustTenantServer(t)
	s.wsUpgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	if err := s.db.Create(&db.Implant{ID: "rd-audio", TenantID: 1, Hostname: "audio", Status: "online"}).Error; err != nil {
		t.Fatal(err)
	}
	s.cfg.WebRTC.Enabled = true
	sess, token, err := s.webRTCHub().createSession("rd-audio", 7, 1, webrtcStartOptions{Audio: true}, 10*time.Minute)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	defer sess.end("test")

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/probe", func(c *gin.Context) {
		c.Set("user_role", db.RoleAdmin)
		c.Set("user_id", uint(7))
		c.Set("user", "alice")
		s.handleRDWebRTCSignal(c)
	})
	engine.GET("/agent", s.handleRDWebRTCAgent)
	srv := httptest.NewServer(engine)
	defer srv.Close()

	agentPeer, _, err := websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(srv.URL, "http")+"/agent?session="+sess.ID+"&token="+token+"&agent=rd-audio", nil)
	if err != nil {
		t.Fatalf("dial agent: %v", err)
	}
	defer agentPeer.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/probe?session="+sess.ID, nil)
	if err != nil {
		t.Fatalf("dial operator: %v", err)
	}
	defer conn.Close()
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("opening frame: %v", err)
	}

	send := func(payload string) {
		t.Helper()
		if err := conn.WriteMessage(websocket.TextMessage, []byte(payload)); err != nil {
			t.Fatalf("operator write: %v", err)
		}
	}
	readJSON := func(c *websocket.Conn, wantType string, timeout time.Duration) map[string]any {
		t.Helper()
		deadline := time.Now().Add(timeout)
		for {
			_ = c.SetReadDeadline(deadline)
			_, raw, err := c.ReadMessage()
			if err != nil {
				t.Fatalf("read %s: %v", wantType, err)
			}
			var frame map[string]any
			if err := json.Unmarshal(raw, &frame); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if frame["type"] == wantType {
				return frame
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %s frame (last: %s)", wantType, raw)
			}
		}
	}

	send(`{"type":"audio","enabled":true,"mode":"speaker","device":1,"quality":"high"}`)
	on := readJSON(agentPeer, "audio", 3*time.Second)
	if on["enabled"] != true || on["mode"] != "speaker" || on["device"] != float64(1) || on["quality"] != "high" {
		t.Fatalf("audio toggle = %+v", on)
	}
	if err := agentPeer.WriteMessage(websocket.TextMessage, []byte(`{"type":"audio","enabled":true,"mode":"speaker","device":1,"source":"alsa_output.pci-0000_00_1f.3.analog-stereo.monitor"}`)); err != nil {
		t.Fatalf("agent write: %v", err)
	}
	if confirmed := readJSON(conn, "audio", 3*time.Second); confirmed["enabled"] != true ||
		confirmed["source"] != "alsa_output.pci-0000_00_1f.3.analog-stereo.monitor" {
		// The resolved PulseAudio source must reach the operator: "speaker" on
		// Linux means a specific .monitor source, not just a mode flag.
		t.Fatalf("confirmation = %+v", confirmed)
	}
	send(`{"type":"audio"}`)
	if rejected := readJSON(conn, "audio", 3*time.Second); !strings.Contains(fmt.Sprint(rejected["reason"]), "enabled") {
		t.Fatalf("missing-flag refusal = %+v", rejected)
	}
	// An invalid source is refused instead of starting a capture on a guess.
	send(`{"type":"audio","enabled":true,"mode":"line"}`)
	if rejected := readJSON(conn, "audio", 3*time.Second); !strings.Contains(fmt.Sprint(rejected["reason"]), "mode") {
		t.Fatalf("mode refusal = %+v", rejected)
	}
	send(`{"type":"audio","enabled":true,"device":99}`)
	if rejected := readJSON(conn, "audio", 3*time.Second); !strings.Contains(fmt.Sprint(rejected["reason"]), "device") {
		t.Fatalf("device refusal = %+v", rejected)
	}
}

// TestRDWebRTCClipboardHistoryRelay drives the history path: the bounded list
// request reaches the agent, the preview list reaches the operator, one full
// value can be fetched by index, and out-of-range/oversized frames are refused.
func TestRDWebRTCClipboardHistoryRelay(t *testing.T) {
	s := mustTenantServer(t)
	s.wsUpgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	if err := s.db.Create(&db.Implant{ID: "rd-chist", TenantID: 1, Hostname: "hist", Status: "online"}).Error; err != nil {
		t.Fatal(err)
	}
	s.cfg.WebRTC.Enabled = true
	sess, token, err := s.webRTCHub().createSession("rd-chist", 7, 1, webrtcStartOptions{}, 10*time.Minute)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	defer sess.end("test")

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/probe", func(c *gin.Context) {
		c.Set("user_role", db.RoleAdmin)
		c.Set("user_id", uint(7))
		c.Set("user", "alice")
		s.handleRDWebRTCSignal(c)
	})
	engine.GET("/agent", s.handleRDWebRTCAgent)
	srv := httptest.NewServer(engine)
	defer srv.Close()

	agentPeer, _, err := websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(srv.URL, "http")+"/agent?session="+sess.ID+"&token="+token+"&agent=rd-chist", nil)
	if err != nil {
		t.Fatalf("dial agent: %v", err)
	}
	defer agentPeer.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/probe?session="+sess.ID, nil)
	if err != nil {
		t.Fatalf("dial operator: %v", err)
	}
	defer conn.Close()
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("opening frame: %v", err)
	}

	send := func(payload string) {
		t.Helper()
		if err := conn.WriteMessage(websocket.TextMessage, []byte(payload)); err != nil {
			t.Fatalf("operator write: %v", err)
		}
	}
	readJSON := func(c *websocket.Conn, wantType string, timeout time.Duration) map[string]any {
		t.Helper()
		deadline := time.Now().Add(timeout)
		for {
			_ = c.SetReadDeadline(deadline)
			_, raw, err := c.ReadMessage()
			if err != nil {
				t.Fatalf("read %s: %v", wantType, err)
			}
			var frame map[string]any
			if err := json.Unmarshal(raw, &frame); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if frame["type"] == wantType {
				return frame
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %s frame (last: %s)", wantType, raw)
			}
		}
	}

	send(`{"type":"clipboard_history","limit":5}`)
	req := readJSON(agentPeer, "clipboard_history", 3*time.Second)
	if req["limit"] != float64(5) {
		t.Fatalf("relayed limit = %+v", req["limit"])
	}

	// The agent answers with previews; the operator sees the list.
	if err := agentPeer.WriteMessage(websocket.TextMessage,
		[]byte(`{"type":"clipboard_history","items":[{"index":0,"preview":"first","bytes":5,"at":"2026-11-16T00:00:00Z"}],"total":1}`)); err != nil {
		t.Fatalf("agent write: %v", err)
	}
	list := readJSON(conn, "clipboard_history", 3*time.Second)
	items, _ := list["items"].([]any)
	if len(items) != 1 || list["total"] != float64(1) {
		t.Fatalf("history list = %+v", list)
	}

	// One full value by index: requested from the agent, then relayed back.
	send(`{"type":"clipboard_history_get","index":0}`)
	get := readJSON(agentPeer, "clipboard_history_get", 3*time.Second)
	if get["index"] != float64(0) {
		t.Fatalf("relayed index = %+v", get["index"])
	}
	if err := agentPeer.WriteMessage(websocket.TextMessage,
		[]byte(`{"type":"clipboard","text":"remembered value","source":"history"}`)); err != nil {
		t.Fatalf("agent write value: %v", err)
	}
	value := readJSON(conn, "clipboard", 3*time.Second)
	if value["text"] != "remembered value" || value["source"] != "history" {
		t.Fatalf("history value = %+v", value)
	}

	// Out-of-range limit/index are refused before the agent sees anything.
	send(`{"type":"clipboard_history","limit":99}`)
	if rej := readJSON(conn, "clipboard_error", 3*time.Second); !strings.Contains(fmt.Sprint(rej["reason"]), "1-20") {
		t.Fatalf("limit refusal = %+v", rej)
	}
	send(`{"type":"clipboard_history_get","index":20}`)
	if rej := readJSON(conn, "clipboard_error", 3*time.Second); !strings.Contains(fmt.Sprint(rej["reason"]), "0-19") {
		t.Fatalf("index refusal = %+v", rej)
	}

	// An oversized "history" frame from the agent is not relayed.
	huge := fmt.Sprintf(`{"type":"clipboard_history","items":[{"index":0,"preview":%q}]}`,
		strings.Repeat("p", MaxClipboardHistoryFrameBytes))
	if err := agentPeer.WriteMessage(websocket.TextMessage, []byte(huge)); err != nil {
		t.Fatalf("agent write huge: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(400 * time.Millisecond))
	if _, raw, err := conn.ReadMessage(); err == nil {
		t.Fatalf("an oversized history frame was relayed: %d bytes", len(raw))
	}
}

// TestRDWebRTCRegionRelay drives the change-only tile mode: the start option
// reaches the task payload, the live toggle reaches the agent, a tiles frame
// reaches the operator, and an oversized one is dropped.
func TestRDWebRTCRegionRelay(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := mustTenantServer(t)
	s.wsUpgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	s.cfg.WebRTC.Enabled = true
	s.cfg.WebRTC.TurnAddr = "127.0.0.1:0"
	s.cfg.WebRTC.PublicIP = "127.0.0.1"
	forgecrypto.InitLootEncryption(testStorageKeyHex)
	agent := db.Implant{ID: "rd-region", TenantID: 1, Hostname: "region", Status: "online", LastSeen: time.Now()}
	if err := s.db.Create(&agent).Error; err != nil {
		t.Fatalf("seed agent: %v", err)
	}

	engine := gin.New()
	engine.POST("/api/agents/:id/webrtc/start", func(c *gin.Context) {
		c.Set("user_role", db.RoleAdmin)
		c.Set("user_id", uint(7))
		s.handleWebRTCStart(c)
	})
	engine.GET("/agent", s.handleRDWebRTCAgent)
	engine.GET("/probe", func(c *gin.Context) {
		c.Set("user_role", db.RoleAdmin)
		c.Set("user_id", uint(7))
		c.Set("user", "alice")
		s.handleRDWebRTCSignal(c)
	})
	srv := httptest.NewServer(engine)
	defer srv.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/agents/rd-region/webrtc/start",
		strings.NewReader(`{"width":1280,"height":720,"fps":30,"region":true}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("start = %d: %s", w.Code, w.Body.String())
	}
	t.Cleanup(func() {
		if sess := s.webRTCHub().byAgentSession("rd-region"); sess != nil {
			sess.end("test")
		}
	})

	var task db.Task
	if err := s.db.Where("agent_id = ? AND type = ?", "rd-region", "screen_webrtc_start").First(&task).Error; err != nil {
		t.Fatalf("load start task: %v", err)
	}
	var payload struct {
		Settings struct {
			Region bool `json:"region"`
		} `json:"settings"`
	}
	if err := json.Unmarshal([]byte(task.Data), &payload); err != nil {
		t.Fatalf("task data: %v", err)
	}
	if !payload.Settings.Region {
		t.Fatal("region flag did not survive into the agent payload")
	}

	sess := s.webRTCHub().byAgentSession("rd-region")
	token := ""
	// The start response carries the session id; the token is only in the task
	// payload, so read it from there for the agent dial.
	var startData struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal([]byte(task.Data), &startData); err != nil {
		t.Fatalf("task token: %v", err)
	}
	token = startData.Token

	agentPeer, _, err := websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(srv.URL, "http")+"/agent?session="+sess.ID+"&token="+token+"&agent=rd-region", nil)
	if err != nil {
		t.Fatalf("dial agent: %v", err)
	}
	defer agentPeer.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/probe?session="+sess.ID, nil)
	if err != nil {
		t.Fatalf("dial operator: %v", err)
	}
	defer conn.Close()
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("opening frame: %v", err)
	}

	send := func(payload string) {
		t.Helper()
		if err := conn.WriteMessage(websocket.TextMessage, []byte(payload)); err != nil {
			t.Fatalf("operator write: %v", err)
		}
	}
	readJSON := func(c *websocket.Conn, wantType string, timeout time.Duration) map[string]any {
		t.Helper()
		deadline := time.Now().Add(timeout)
		for {
			_ = c.SetReadDeadline(deadline)
			_, raw, err := c.ReadMessage()
			if err != nil {
				t.Fatalf("read %s: %v", wantType, err)
			}
			var frame map[string]any
			if err := json.Unmarshal(raw, &frame); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if frame["type"] == wantType {
				return frame
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %s frame (last: %s)", wantType, raw)
			}
		}
	}

	send(`{"type":"region","enabled":false}`)
	if off := readJSON(agentPeer, "region", 3*time.Second); off["enabled"] != false {
		t.Fatalf("region toggle = %+v", off)
	}

	if err := agentPeer.WriteMessage(websocket.TextMessage,
		[]byte(`{"type":"tiles","width":128,"height":64,"tile":64,"full":false,"tiles":[{"x":0,"y":0,"w":64,"h":64,"data":"AAAA"}]}`)); err != nil {
		t.Fatalf("agent write: %v", err)
	}
	frame := readJSON(conn, "tiles", 3*time.Second)
	if frame["width"] != float64(128) || frame["full"] != false {
		t.Fatalf("tiles frame = %+v", frame)
	}

	huge := fmt.Sprintf(`{"type":"tiles","width":128,"height":64,"tiles":[{"x":0,"y":0,"w":64,"h":64,"data":%q}]}`,
		strings.Repeat("A", MaxWebRTCTilesFrameBytes))
	if err := agentPeer.WriteMessage(websocket.TextMessage, []byte(huge)); err != nil {
		t.Fatalf("agent write huge: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(400 * time.Millisecond))
	if _, raw, err := conn.ReadMessage(); err == nil {
		t.Fatalf("an oversized tile frame was relayed: %d bytes", len(raw))
	}
}

// TestRDWebRTCAudioDevicesRelay drives the capture-device list: the console's
// request reaches the agent with its mode, the agent's names reach the console
// (so a macOS BlackHole index is discoverable), an invalid mode and an
// oversized list are refused.
func TestRDWebRTCAudioDevicesRelay(t *testing.T) {
	s := mustTenantServer(t)
	s.wsUpgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	if err := s.db.Create(&db.Implant{ID: "rd-adev", TenantID: 1, Hostname: "adev", Status: "online"}).Error; err != nil {
		t.Fatal(err)
	}
	s.cfg.WebRTC.Enabled = true
	sess, token, err := s.webRTCHub().createSession("rd-adev", 7, 1, webrtcStartOptions{}, 10*time.Minute)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	defer sess.end("test")

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/probe", func(c *gin.Context) {
		c.Set("user_role", db.RoleAdmin)
		c.Set("user_id", uint(7))
		c.Set("user", "alice")
		s.handleRDWebRTCSignal(c)
	})
	engine.GET("/agent", s.handleRDWebRTCAgent)
	srv := httptest.NewServer(engine)
	defer srv.Close()

	agentPeer, _, err := websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(srv.URL, "http")+"/agent?session="+sess.ID+"&token="+token+"&agent=rd-adev", nil)
	if err != nil {
		t.Fatalf("dial agent: %v", err)
	}
	defer agentPeer.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/probe?session="+sess.ID, nil)
	if err != nil {
		t.Fatalf("dial operator: %v", err)
	}
	defer conn.Close()
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("opening frame: %v", err)
	}

	send := func(payload string) {
		t.Helper()
		if err := conn.WriteMessage(websocket.TextMessage, []byte(payload)); err != nil {
			t.Fatalf("operator write: %v", err)
		}
	}
	readJSON := func(c *websocket.Conn, wantType string, timeout time.Duration) map[string]any {
		t.Helper()
		deadline := time.Now().Add(timeout)
		for {
			_ = c.SetReadDeadline(deadline)
			_, raw, err := c.ReadMessage()
			if err != nil {
				t.Fatalf("read %s: %v", wantType, err)
			}
			var frame map[string]any
			if err := json.Unmarshal(raw, &frame); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if frame["type"] == wantType {
				return frame
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %s frame (last: %s)", wantType, raw)
			}
		}
	}

	send(`{"type":"audio_devices","mode":"speaker"}`)
	request := readJSON(agentPeer, "audio_devices", 3*time.Second)
	if request["mode"] != "speaker" {
		t.Fatalf("relayed mode = %+v", request["mode"])
	}
	if _, present := request["items"]; present {
		// A request carries no list; the answer does.
		t.Fatalf("request carried items: %+v", request)
	}

	// The agent answers with macOS loopback names and their AVFoundation index.
	if err := agentPeer.WriteMessage(websocket.TextMessage,
		[]byte(`{"type":"audio_devices","mode":"speaker","items":[{"index":1,"name":"BlackHole 2ch","loopback":true}]}`)); err != nil {
		t.Fatalf("agent write: %v", err)
	}
	list := readJSON(conn, "audio_devices", 3*time.Second)
	items, _ := list["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("device list = %+v", list)
	}
	item, _ := items[0].(map[string]any)
	if item["name"] != "BlackHole 2ch" || item["index"] != float64(1) || item["loopback"] != true {
		t.Fatalf("device entry = %+v", item)
	}

	// An invalid mode is refused before the agent is asked.
	send(`{"type":"audio_devices","mode":"line"}`)
	rejected := readJSON(conn, "audio_devices", 3*time.Second)
	if !strings.Contains(fmt.Sprint(rejected["reason"]), "mode") {
		t.Fatalf("mode refusal = %+v", rejected)
	}

	// An oversized list is not relayed to the browser.
	huge := fmt.Sprintf(`{"type":"audio_devices","mode":"mic","items":[{"index":0,"name":%q,"loopback":false}]}`,
		strings.Repeat("d", MaxCaptureDevicesFrameBytes))
	if err := agentPeer.WriteMessage(websocket.TextMessage, []byte(huge)); err != nil {
		t.Fatalf("agent write huge: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(400 * time.Millisecond))
	if _, raw, err := conn.ReadMessage(); err == nil {
		t.Fatalf("an oversized device list was relayed: %d bytes", len(raw))
	}
}

// TestWebRTCCameraMode proves the camera source is carried into the task
// payload, invalid/contradictory combinations are refused, and a camera session
// rejects remote input instead of clicking a desktop nobody is looking at.
func TestWebRTCCameraMode(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := mustTenantServer(t)
	s.wsUpgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	s.cfg.WebRTC.Enabled = true
	s.cfg.WebRTC.TurnAddr = "127.0.0.1:0"
	s.cfg.WebRTC.PublicIP = "127.0.0.1"
	forgecrypto.InitLootEncryption(testStorageKeyHex)
	agent := db.Implant{ID: "cam-1", TenantID: 1, Hostname: "cam", Status: "online", LastSeen: time.Now()}
	if err := s.db.Create(&agent).Error; err != nil {
		t.Fatalf("seed agent: %v", err)
	}

	engine := gin.New()
	engine.POST("/api/agents/:id/webrtc/start", func(c *gin.Context) {
		c.Set("user_role", db.RoleAdmin)
		c.Set("user_id", uint(7))
		s.handleWebRTCStart(c)
	})
	start := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/agents/cam-1/webrtc/start", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		return w
	}

	w := start(`{"width":1280,"height":720,"fps":30,"source":"webcam","webcam_device":1}`)
	if w.Code != http.StatusOK {
		t.Fatalf("camera start = %d: %s", w.Code, w.Body.String())
	}
	t.Cleanup(func() {
		if sess := s.webRTCHub().byAgentSession("cam-1"); sess != nil {
			sess.end("test")
		}
	})

	var task db.Task
	if err := s.db.Where("agent_id = ? AND type = ?", "cam-1", "screen_webrtc_start").First(&task).Error; err != nil {
		t.Fatalf("load start task: %v", err)
	}
	var payload struct {
		Settings struct {
			Source       string `json:"source"`
			WebcamDevice int    `json:"webcam_device"`
		} `json:"settings"`
	}
	if err := json.Unmarshal([]byte(task.Data), &payload); err != nil {
		t.Fatalf("task data: %v", err)
	}
	if payload.Settings.Source != "webcam" || payload.Settings.WebcamDevice != 1 {
		t.Fatalf("camera settings did not survive: %+v", payload.Settings)
	}

	for _, body := range []string{
		`{"width":1280,"height":720,"source":"line"}`,
		`{"width":1280,"height":720,"source":"webcam","webcam_device":99}`,
		`{"width":1280,"height":720,"source":"webcam","region":true}`,
	} {
		if rec := start(body); rec.Code != http.StatusBadRequest {
			t.Fatalf("body %s = %d, want 400", body, rec.Code)
		}
	}

	// A camera session is view-only: an injected click is refused before it
	// reaches the agent.
	sess := s.webRTCHub().byAgentSession("cam-1")
	if sess == nil {
		t.Fatal("camera session missing")
	}
	token := ""
	var startData struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal([]byte(task.Data), &startData); err != nil {
		t.Fatalf("task token: %v", err)
	}
	token = startData.Token

	probe := gin.New()
	probe.GET("/probe", func(c *gin.Context) {
		c.Set("user_role", db.RoleAdmin)
		c.Set("user_id", uint(7))
		c.Set("user", "alice")
		s.handleRDWebRTCSignal(c)
	})
	probe.GET("/agent", s.handleRDWebRTCAgent)
	srv := httptest.NewServer(probe)
	defer srv.Close()

	agentPeer, _, err := websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(srv.URL, "http")+"/agent?session="+sess.ID+"&token="+token+"&agent=cam-1", nil)
	if err != nil {
		t.Fatalf("dial agent: %v", err)
	}
	defer agentPeer.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/probe?session="+sess.ID, nil)
	if err != nil {
		t.Fatalf("dial operator: %v", err)
	}
	defer conn.Close()
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("opening frame: %v", err)
	}

	if err := conn.WriteMessage(websocket.TextMessage,
		[]byte(`{"type":"input","event":{"type":"click","x":1,"y":2}}`)); err != nil {
		t.Fatalf("operator write: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var rejected map[string]any
	for {
		_, raw, readErr := conn.ReadMessage()
		if readErr != nil {
			t.Fatalf("no input_rejected frame: %v", readErr)
		}
		var frame map[string]any
		if json.Unmarshal(raw, &frame) == nil && frame["type"] == "input_rejected" {
			rejected = frame
			break
		}
	}
	if !strings.Contains(fmt.Sprint(rejected["error"]), "camera mode") {
		t.Fatalf("camera input rejection = %+v", rejected)
	}
	// The agent must not have received the click.
	_ = agentPeer.SetReadDeadline(time.Now().Add(400 * time.Millisecond))
	if _, raw, err := agentPeer.ReadMessage(); err == nil {
		t.Fatalf("camera session forwarded input to the agent: %s", raw)
	}
}

// TestRDWebRTCVideoDevicesRelay drives the camera list: the request reaches the
// agent, the names reach the console (so webcam_device is discoverable), and an
// oversized list is dropped.
func TestRDWebRTCVideoDevicesRelay(t *testing.T) {
	s := mustTenantServer(t)
	s.wsUpgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	if err := s.db.Create(&db.Implant{ID: "rd-vdev", TenantID: 1, Hostname: "vdev", Status: "online"}).Error; err != nil {
		t.Fatal(err)
	}
	s.cfg.WebRTC.Enabled = true
	sess, token, err := s.webRTCHub().createSession("rd-vdev", 7, 1, webrtcStartOptions{}, 10*time.Minute)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	defer sess.end("test")

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/probe", func(c *gin.Context) {
		c.Set("user_role", db.RoleAdmin)
		c.Set("user_id", uint(7))
		c.Set("user", "alice")
		s.handleRDWebRTCSignal(c)
	})
	engine.GET("/agent", s.handleRDWebRTCAgent)
	srv := httptest.NewServer(engine)
	defer srv.Close()

	agentPeer, _, err := websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(srv.URL, "http")+"/agent?session="+sess.ID+"&token="+token+"&agent=rd-vdev", nil)
	if err != nil {
		t.Fatalf("dial agent: %v", err)
	}
	defer agentPeer.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/probe?session="+sess.ID, nil)
	if err != nil {
		t.Fatalf("dial operator: %v", err)
	}
	defer conn.Close()
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("opening frame: %v", err)
	}

	send := func(payload string) {
		t.Helper()
		if err := conn.WriteMessage(websocket.TextMessage, []byte(payload)); err != nil {
			t.Fatalf("operator write: %v", err)
		}
	}
	readJSON := func(c *websocket.Conn, wantType string, timeout time.Duration) map[string]any {
		t.Helper()
		deadline := time.Now().Add(timeout)
		for {
			_ = c.SetReadDeadline(deadline)
			_, raw, err := c.ReadMessage()
			if err != nil {
				t.Fatalf("read %s: %v", wantType, err)
			}
			var frame map[string]any
			if err := json.Unmarshal(raw, &frame); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if frame["type"] == wantType {
				return frame
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %s frame (last: %s)", wantType, raw)
			}
		}
	}

	send(`{"type":"video_devices"}`)
	request := readJSON(agentPeer, "video_devices", 3*time.Second)
	if _, present := request["items"]; present {
		t.Fatalf("request carried items: %+v", request)
	}

	if err := agentPeer.WriteMessage(websocket.TextMessage,
		[]byte(`{"type":"video_devices","items":[{"index":0,"name":"ASUS FHD webcam"},{"index":1,"name":"OBS Virtual Camera"}]}`)); err != nil {
		t.Fatalf("agent write: %v", err)
	}
	list := readJSON(conn, "video_devices", 3*time.Second)
	items, _ := list["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("camera list = %+v", list)
	}
	if item, _ := items[1].(map[string]any); item["name"] != "OBS Virtual Camera" || item["index"] != float64(1) {
		t.Fatalf("second camera = %+v", item)
	}

	// An oversized list is not relayed to the browser.
	huge := fmt.Sprintf(`{"type":"video_devices","items":[{"index":0,"name":%q}]}`,
		strings.Repeat("c", MaxCaptureDevicesFrameBytes))
	if err := agentPeer.WriteMessage(websocket.TextMessage, []byte(huge)); err != nil {
		t.Fatalf("agent write huge: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(400 * time.Millisecond))
	if _, raw, err := conn.ReadMessage(); err == nil {
		t.Fatalf("an oversized camera list was relayed: %d bytes", len(raw))
	}
}

// TestRDWebRTCDisplayListRelay drives monitor hotplug refresh: the operator's
// request reaches the agent and the agent's re-enumerated display list reaches
// the operator as a normal `state: displays` frame.
func TestRDWebRTCDisplayListRelay(t *testing.T) {
	s := mustTenantServer(t)
	s.wsUpgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	if err := s.db.Create(&db.Implant{ID: "rd-dlist", TenantID: 1, Hostname: "dlist", Status: "online"}).Error; err != nil {
		t.Fatal(err)
	}
	s.cfg.WebRTC.Enabled = true
	sess, token, err := s.webRTCHub().createSession("rd-dlist", 7, 1, webrtcStartOptions{}, 10*time.Minute)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	defer sess.end("test")

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/probe", func(c *gin.Context) {
		c.Set("user_role", db.RoleAdmin)
		c.Set("user_id", uint(7))
		c.Set("user", "alice")
		s.handleRDWebRTCSignal(c)
	})
	engine.GET("/agent", s.handleRDWebRTCAgent)
	srv := httptest.NewServer(engine)
	defer srv.Close()

	agentPeer, _, err := websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(srv.URL, "http")+"/agent?session="+sess.ID+"&token="+token+"&agent=rd-dlist", nil)
	if err != nil {
		t.Fatalf("dial agent: %v", err)
	}
	defer agentPeer.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/probe?session="+sess.ID, nil)
	if err != nil {
		t.Fatalf("dial operator: %v", err)
	}
	defer conn.Close()
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("opening frame: %v", err)
	}

	if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"display_list"}`)); err != nil {
		t.Fatalf("operator write: %v", err)
	}
	var request map[string]any
	_ = agentPeer.SetReadDeadline(time.Now().Add(3 * time.Second))
	if err := agentPeer.ReadJSON(&request); err != nil || request["type"] != "display_list" {
		t.Fatalf("display list request = %+v err=%v", request, err)
	}

	if err := agentPeer.WriteMessage(websocket.TextMessage,
		[]byte(`{"type":"state","state":"displays","selected":0,"displays":[{"index":1,"width":1920,"height":1080}]}`)); err != nil {
		t.Fatalf("agent write: %v", err)
	}
	var reply map[string]any
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		if err := conn.ReadJSON(&reply); err != nil {
			t.Fatalf("read display reply: %v", err)
		}
		if reply["type"] == "state" && reply["state"] == "displays" {
			break
		}
	}
	displays, _ := reply["displays"].([]any)
	if len(displays) != 1 {
		t.Fatalf("display reply = %+v", reply)
	}
}

// TestRDWebRTCKeywordWatchRelay drives the keyword-alert signaling end to end:
// the operator's config reaches the agent, and the agent's alert + config ack
// reach the operator through the per-type relay allowlist.
func TestRDWebRTCKeywordWatchRelay(t *testing.T) {
	s := mustTenantServer(t)
	s.wsUpgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	if err := s.db.Create(&db.Implant{ID: "rd-kw", TenantID: 1, Hostname: "kw", Status: "online"}).Error; err != nil {
		t.Fatal(err)
	}
	s.cfg.WebRTC.Enabled = true
	sess, token, err := s.webRTCHub().createSession("rd-kw", 7, 1, webrtcStartOptions{}, 10*time.Minute)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	defer sess.end("test")

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/probe", func(c *gin.Context) {
		c.Set("user_role", db.RoleAdmin)
		c.Set("user_id", uint(7))
		c.Set("user", "alice")
		s.handleRDWebRTCSignal(c)
	})
	engine.GET("/agent", s.handleRDWebRTCAgent)
	srv := httptest.NewServer(engine)
	defer srv.Close()

	agentPeer, _, err := websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(srv.URL, "http")+"/agent?session="+sess.ID+"&token="+token+"&agent=rd-kw", nil)
	if err != nil {
		t.Fatalf("dial agent: %v", err)
	}
	defer agentPeer.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/probe?session="+sess.ID, nil)
	if err != nil {
		t.Fatalf("dial operator: %v", err)
	}
	defer conn.Close()
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("opening frame: %v", err)
	}

	if err := conn.WriteMessage(websocket.TextMessage,
		[]byte(`{"type":"keyword_watch","keywords":["密码","token"],"min_interval_ms":2000,"clipboard":true,"window_title":true}`)); err != nil {
		t.Fatalf("operator write: %v", err)
	}
	var request map[string]any
	_ = agentPeer.SetReadDeadline(time.Now().Add(3 * time.Second))
	if err := agentPeer.ReadJSON(&request); err != nil || request["type"] != "keyword_watch" {
		t.Fatalf("keyword watch request = %+v err=%v", request, err)
	}
	terms, _ := request["keywords"].([]any)
	if len(terms) != 2 {
		t.Fatalf("keywords not forwarded: %+v", request)
	}

	// Agent sends an alert; the server must relay it to the operator.
	if err := agentPeer.WriteMessage(websocket.TextMessage,
		[]byte(`{"type":"keyword_alert","source":"clipboard","term":"token","preview":"my token=abc","ts":1}`)); err != nil {
		t.Fatalf("agent write: %v", err)
	}
	var reply map[string]any
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		if err := conn.ReadJSON(&reply); err != nil {
			t.Fatalf("read keyword alert: %v", err)
		}
		if reply["type"] == "keyword_alert" {
			break
		}
	}
	if reply["term"] != "token" || reply["source"] != "clipboard" {
		t.Fatalf("keyword alert = %+v", reply)
	}
}

// TestSanitizeClipboardPayload pins the server-side rules: NUL and invalid
// UTF-8 are stripped, and an oversized PASTE is refused rather than truncated
// (half a script pasted into a remote shell executes a command nobody wrote).
func TestSanitizeClipboardPayload(t *testing.T) {
	text, err := sanitizeClipboardPayload("hello\x00world")
	if err != nil || text != "helloworld" {
		t.Fatalf("sanitize = %q err=%v", text, err)
	}
	if _, err := sanitizeClipboardPayload(strings.Repeat("a", MaxWebRTCClipboardBytes+1)); err == nil {
		t.Fatal("an oversized paste was accepted")
	}
	if _, err := sanitizeClipboardPayload(strings.Repeat("a", MaxWebRTCClipboardBytes)); err != nil {
		t.Fatalf("an exactly-capped paste was refused: %v", err)
	}
}

// TestRDWebRTCClipboardRelay drives the clipboard path end to end over the
// signaling sockets: an operator paste reaches the agent sanitized, an agent
// clipboard frame reaches the operator, a get is relayed, an oversized paste is
// refused without reaching the agent, and the per-(operator, agent) window
// throttles a flood.
func TestRDWebRTCClipboardRelay(t *testing.T) {
	s := mustTenantServer(t)
	s.wsUpgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	if err := s.db.Create(&db.Implant{ID: "rd-clip", TenantID: 1, Hostname: "clip", Status: "online"}).Error; err != nil {
		t.Fatal(err)
	}
	s.cfg.WebRTC.Enabled = true
	sess, token, err := s.webRTCHub().createSession("rd-clip", 7, 1, webrtcStartOptions{}, 10*time.Minute)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	defer sess.end("test")

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/probe", func(c *gin.Context) {
		c.Set("user_role", db.RoleAdmin)
		c.Set("user_id", uint(7))
		s.handleRDWebRTCSignal(c)
	})
	engine.GET("/agent", s.handleRDWebRTCAgent)
	srv := httptest.NewServer(engine)
	defer srv.Close()

	// The agent connects first, through the real handler, so its read loop is
	// what forwards an agent-side clipboard change to the operator.
	agentPeer, _, err := websocket.DefaultDialer.Dial(
		"ws"+strings.TrimPrefix(srv.URL, "http")+"/agent?session="+sess.ID+"&token="+token+"&agent=rd-clip", nil)
	if err != nil {
		t.Fatalf("dial agent: %v", err)
	}
	defer agentPeer.Close()

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/probe?session="+sess.ID, nil)
	if err != nil {
		t.Fatalf("dial operator: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, raw, err := conn.ReadMessage(); err != nil {
		t.Fatalf("opening frame: %v", err)
	} else if !strings.Contains(string(raw), "agent_ready") {
		t.Fatalf("opening frame = %s", raw)
	}

	send := func(payload string) {
		t.Helper()
		if err := conn.WriteMessage(websocket.TextMessage, []byte(payload)); err != nil {
			t.Fatalf("operator write: %v", err)
		}
	}
	readJSON := func(c *websocket.Conn, wantType string, timeout time.Duration) map[string]any {
		t.Helper()
		deadline := time.Now().Add(timeout)
		for {
			_ = c.SetReadDeadline(deadline)
			_, raw, err := c.ReadMessage()
			if err != nil {
				t.Fatalf("read %s: %v", wantType, err)
			}
			var frame map[string]any
			if err := json.Unmarshal(raw, &frame); err != nil {
				t.Fatalf("decode %s: %v", raw, err)
			}
			if frame["type"] == wantType {
				return frame
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %s frame before the deadline (last: %s)", wantType, raw)
			}
		}
	}

	// Operator paste: the server strips the NUL before the agent ever sees it.
	send(`{"type":"clipboard_set","text":"hello\u0000world"}`)
	ev := readJSON(agentPeer, "clipboard_set", 3*time.Second)
	if ev["text"] != "helloworld" {
		t.Fatalf("relayed paste = %q, want the sanitized text", ev["text"])
	}

	// Agent → operator: a clipboard change reaches the console.
	if err := agentPeer.WriteMessage(websocket.TextMessage,
		[]byte(`{"type":"clipboard","text":"from target","source":"agent"}`)); err != nil {
		t.Fatalf("agent write: %v", err)
	}
	op := readJSON(conn, "clipboard", 3*time.Second)
	if op["text"] != "from target" || op["source"] != "agent" {
		t.Fatalf("operator clipboard frame = %+v", op)
	}

	// A get is relayed to the agent.
	send(`{"type":"clipboard_get"}`)
	readJSON(agentPeer, "clipboard_get", 3*time.Second)

	// An oversized paste is refused at the server and never reaches the agent.
	big := strings.Repeat("a", MaxWebRTCClipboardBytes+1)
	send(fmt.Sprintf(`{"type":"clipboard_set","text":%q}`, big))
	rejected := readJSON(conn, "clipboard_error", 3*time.Second)
	if !strings.Contains(fmt.Sprint(rejected["reason"]), "exceeds") {
		t.Fatalf("oversize rejection = %+v", rejected)
	}
	_ = agentPeer.SetReadDeadline(time.Now().Add(400 * time.Millisecond))
	if _, raw, err := agentPeer.ReadMessage(); err == nil {
		t.Fatalf("the oversized paste was relayed anyway: %s", raw)
	}

	// The window allows MaxClipboardSetsPerWindow pastes; one of them is
	// already spent, so fill the rest and expect the next to be refused.
	for i := 1; i < MaxClipboardSetsPerWindow; i++ {
		send(`{"type":"clipboard_set","text":"ok"}`)
	}
	send(`{"type":"clipboard_set","text":"one too many"}`)
	limited := readJSON(conn, "clipboard_error", 3*time.Second)
	if !strings.Contains(fmt.Sprint(limited["reason"]), "rate limit") {
		t.Fatalf("rate-limit rejection = %+v", limited)
	}
}
