package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/zshell/internal/db"
)

func agentFormCtx(t *testing.T, agentID, path string, form url.Values) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/agents/"+agentID+path, strings.NewReader(form.Encode()))
	c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c.Params = gin.Params{{Key: "id", Value: agentID}}
	c.Set("user", "admin1")
	c.Set("user_role", db.RoleAdmin)
	c.Set("user_id", uint(1))
	return c, w
}

func countAgentTasks(t *testing.T, s *Server, agentID, taskType string) int64 {
	t.Helper()
	var count int64
	if err := s.db.Model(&db.Task{}).Where("agent_id = ? AND type = ?", agentID, taskType).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}

// TestHandlePersistenceRejectsSeparator pins the guard on the method|binary_path
// wire format: an unvalidated '|' shifts the path, so a REMOVE would delete a
// different persistence entry than the operator picked.
func TestHandlePersistenceRejectsSeparator(t *testing.T) {
	s := mustTenantServer(t)
	agentID := seedSprayAgent(t, s)

	cases := []struct {
		name   string
		action string
		form   url.Values
	}{
		{"add method separator", "add", url.Values{"action": {"add"}, "method": {"registry|run"}, "binary_path": {`C:\x.exe`}}},
		{"add path separator", "add", url.Values{"action": {"add"}, "method": {"registry"}, "binary_path": {`C:\x|y.exe`}}},
		{"remove method separator", "remove", url.Values{"action": {"remove"}, "method": {"schtask|daily"}, "binary_path": {`C:\x.exe`}}},
		{"remove path separator", "remove", url.Values{"action": {"remove"}, "method": {"schtask"}, "binary_path": {`C:\x|y.exe`}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, w := agentFormCtx(t, agentID, "/persistence", tc.form)
			s.handlePersistence(c)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (%s)", w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), "invalid characters") {
				t.Fatalf("refusal = %s", w.Body.String())
			}
		})
	}
	// None of the refusals queued a task.
	if got := countAgentTasks(t, s, agentID, "persistence_add") + countAgentTasks(t, s, agentID, "persistence_remove"); got != 0 {
		t.Fatalf("refused requests queued %d task(s)", got)
	}

	// The clean path still works.
	c, w := agentFormCtx(t, agentID, "/persistence", url.Values{"action": {"add"}, "method": {"registry"}, "binary_path": {`C:\ProgramData\x.exe`}})
	s.handlePersistence(c)
	if w.Code != http.StatusOK && w.Code != http.StatusCreated {
		t.Fatalf("clean add = %d (%s)", w.Code, w.Body.String())
	}
	if got := countAgentTasks(t, s, agentID, "persistence_add"); got != 1 {
		t.Fatalf("persistence_add tasks = %d, want 1", got)
	}
}

// TestHandleUACBypassRejectsSeparator pins the same guard on method|payload: a
// shifted payload makes the bypass run a different command than the operator
// chose.
func TestHandleUACBypassRejectsSeparator(t *testing.T) {
	s := mustTenantServer(t)
	agentID := seedSprayAgent(t, s)

	c, w := agentFormCtx(t, agentID, "/uac-bypass", url.Values{"method": {"fodhelper|eventvwr"}, "payload": {`C:\x.exe`}})
	s.handleUACBypass(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("method separator: status = %d (%s)", w.Code, w.Body.String())
	}

	c, w = agentFormCtx(t, agentID, "/uac-bypass", url.Values{"method": {"fodhelper"}, "payload": {`C:\x|y.exe`}})
	s.handleUACBypass(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("payload separator: status = %d (%s)", w.Code, w.Body.String())
	}

	if got := countAgentTasks(t, s, agentID, "uac_bypass"); got != 0 {
		t.Fatalf("refused requests queued %d uac_bypass task(s)", got)
	}

	// A clean request still queues.
	c, w = agentFormCtx(t, agentID, "/uac-bypass", url.Values{"method": {"fodhelper"}, "payload": {`C:\ProgramData\x.exe`}})
	s.handleUACBypass(c)
	if w.Code != http.StatusOK && w.Code != http.StatusCreated {
		t.Fatalf("clean uac bypass = %d (%s)", w.Code, w.Body.String())
	}
	if got := countAgentTasks(t, s, agentID, "uac_bypass"); got != 1 {
		t.Fatalf("uac_bypass tasks = %d, want 1", got)
	}
}

// TestHandleUACBypassMethodWhitelist pins the server-side method registry:
// only the methods the agent actually implements are accepted, names are
// normalized to lower case, the "disk-cleanup" spelling alias canonicalizes
// to the wire name, and everything else is refused before a task is queued.
func TestHandleUACBypassMethodWhitelist(t *testing.T) {
	s := mustTenantServer(t)
	agentID := seedSprayAgent(t, s)

	accepted := map[string]bool{}
	for _, method := range uacBypassMethods {
		accepted[method] = true
	}
	for _, method := range []string{"eventvwr", "fodhelper", "computerdefaults", "sdclt", "cmstp", "cmstplua", "wsreset", "disk_cleanup"} {
		if !accepted[method] {
			t.Fatalf("uacBypassMethods is missing %q", method)
		}
	}
	if len(uacBypassMethods) != 8 {
		t.Fatalf("uacBypassMethods has %d entries, want 8", len(uacBypassMethods))
	}
	for _, method := range uacBypassMethods {
		before := countAgentTasks(t, s, agentID, "uac_bypass")
		c, w := agentFormCtx(t, agentID, "/uac_bypass", url.Values{"method": {method}, "payload": {`C:\ProgramData\x.exe`}})
		s.handleUACBypass(c)
		if w.Code != http.StatusOK && w.Code != http.StatusCreated {
			t.Fatalf("method %q: status = %d (%s)", method, w.Code, w.Body.String())
		}
		if got := countAgentTasks(t, s, agentID, "uac_bypass"); got != before+1 {
			t.Fatalf("method %q queued %d task(s), want 1", method, got-before)
		}
		var task db.Task
		if err := s.db.Where("agent_id = ? AND type = ?", agentID, "uac_bypass").Order("id desc").First(&task).Error; err != nil {
			t.Fatalf("method %q: reload task: %v", method, err)
		}
		if want := method + `|C:\ProgramData\x.exe`; task.Command != want {
			t.Errorf("method %q: wire command = %q, want %q", method, task.Command, want)
		}
	}

	// Mixed case and the hyphenated alias normalize to the canonical names.
	for raw, want := range map[string]string{
		"FODHELPER":    "fodhelper",
		"disk-cleanup": "disk_cleanup",
		"  CMSTPLUA  ": "cmstplua",
	} {
		before := countAgentTasks(t, s, agentID, "uac_bypass")
		c, w := agentFormCtx(t, agentID, "/uac_bypass", url.Values{"method": {raw}, "payload": {`C:\x.exe`}})
		s.handleUACBypass(c)
		if w.Code != http.StatusOK && w.Code != http.StatusCreated {
			t.Fatalf("raw %q: status = %d (%s)", raw, w.Code, w.Body.String())
		}
		var task db.Task
		if err := s.db.Where("agent_id = ? AND type = ?", agentID, "uac_bypass").Order("id desc").First(&task).Error; err != nil {
			t.Fatalf("raw %q: reload task: %v", raw, err)
		}
		if got := countAgentTasks(t, s, agentID, "uac_bypass"); got != before+1 || task.Command != want+`|C:\x.exe` {
			t.Errorf("raw %q: queued=%d command=%q, want %q", raw, got-before, task.Command, want+`|C:\x.exe`)
		}
	}

	before := countAgentTasks(t, s, agentID, "uac_bypass")
	for _, raw := range []string{"winrm", "wusa2", "shellexec", "cmstplua\n", "reg add", "disk_cleanup|x", "sdclt\x01"} {
		c, w := agentFormCtx(t, agentID, "/uac_bypass", url.Values{"method": {raw}, "payload": {`C:\x.exe`}})
		s.handleUACBypass(c)
		if w.Code != http.StatusBadRequest {
			t.Errorf("raw %q: status = %d (%s), want 400", raw, w.Code, w.Body.String())
		}
	}
	if got := countAgentTasks(t, s, agentID, "uac_bypass"); got != before {
		t.Fatalf("refused methods queued %d task(s)", got-before)
	}

	// wusa is known to both registries but declared unimplemented: the refusal
	// explains why instead of calling it unknown.
	c, w := agentFormCtx(t, agentID, "/uac_bypass", url.Values{"method": {"wusa"}, "payload": {`C:\x.exe`}})
	s.handleUACBypass(c)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "not implemented") || !strings.Contains(w.Body.String(), "10147") {
		t.Fatalf("wusa: status=%d body=%s, want 400 naming the retired method", w.Code, w.Body.String())
	}

	// Empty method names the accepted list in the error.
	c, w = agentFormCtx(t, agentID, "/uac_bypass", url.Values{"method": {""}, "payload": {`C:\x.exe`}})
	s.handleUACBypass(c)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "disk_cleanup") {
		t.Fatalf("empty method: status=%d body=%s", w.Code, w.Body.String())
	}
}
