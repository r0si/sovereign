package server

// Tests for the P5 bounded stress-test handler.

import (
	"net/http"
	"testing"

	"github.com/r0si/zshell/internal/config"
	"github.com/r0si/zshell/internal/db"
	"github.com/r0si/zshell/pkg/protocol"
)

func TestP5StressTestHandler(t *testing.T) {
	s := mustTenantServer(t)
	sysadminSeed(t, s, "p5-1")

	c, _ := p2Ctx("p5-1", "/stress_test", `{"op":"start","mode":"tcp","host":"10.0.0.9","port":8080,"duration":60,"workers":16,"rate":500}`)
	s.handleP5StressTest(c)
	if c.Writer.Status() != http.StatusOK {
		t.Fatalf("start status=%d body=%s", c.Writer.Status(), c.Writer)
	}
	task := p2LastTask(t, s, protocol.TaskTypeStressTestStart)
	if task.Command != "tcp|10.0.0.9|8080" || task.Data != "duration=60,workers=16,rate=500" {
		t.Fatalf("stress_test_start command=%q data=%q", task.Command, task.Data)
	}
	// Defaults applied when optional fields are absent.
	c, _ = p2Ctx("p5-1", "/stress_test", `{"op":"start","mode":"https","host":"example.com","port":443}`)
	s.handleP5StressTest(c)
	if task := p2LastTask(t, s, protocol.TaskTypeStressTestStart); c.Writer.Status() != http.StatusOK || task.Command != "https|example.com|443" || task.Data != "duration=30,workers=8,rate=0" {
		t.Fatalf("defaults status=%d command=%q data=%q", c.Writer.Status(), task.Command, task.Data)
	}
	c, _ = p2Ctx("p5-1", "/stress_test", `{"op":"status"}`)
	s.handleP5StressTest(c)
	if c.Writer.Status() != http.StatusOK {
		t.Fatalf("status status=%d", c.Writer.Status())
	}
	_ = p2LastTask(t, s, protocol.TaskTypeStressTestStatus)
	c, _ = p2Ctx("p5-1", "/stress_test", `{"op":"stop","test_id":"st-abcd1234"}`)
	s.handleP5StressTest(c)
	if task := p2LastTask(t, s, protocol.TaskTypeStressTestStop); c.Writer.Status() != http.StatusOK || task.Command != "st-abcd1234" {
		t.Fatalf("stop status=%d command=%q", c.Writer.Status(), task.Command)
	}
	c, _ = p2Ctx("p5-1", "/stress_test", `{"op":"stop"}`)
	s.handleP5StressTest(c)
	if task := p2LastTask(t, s, protocol.TaskTypeStressTestStop); c.Writer.Status() != http.StatusOK || task.Command != "" {
		t.Fatalf("stop-all status=%d command=%q", c.Writer.Status(), task.Command)
	}

	before := p2Count(t, s, []string{protocol.TaskTypeStressTestStart, protocol.TaskTypeStressTestStop})
	for _, body := range []string{
		`{"op":"bogus"}`,
		`{"op":"start","mode":"bogus","host":"10.0.0.9","port":80}`,
		`{"op":"start","mode":"tcp","host":"http://10.0.0.9","port":80}`,
		`{"op":"start","mode":"tcp","host":"10.0.0.9","port":0}`,
		`{"op":"start","mode":"tcp","host":"10.0.0.9","port":65536}`,
		`{"op":"start","mode":"tcp","host":"10.0.0.9","port":80,"duration":301}`,
		`{"op":"start","mode":"tcp","host":"10.0.0.9","port":80,"workers":257}`,
		`{"op":"start","mode":"tcp","host":"10.0.0.9","port":80,"rate":65537}`,
		`{"op":"stop","test_id":"not-a-test-id"}`,
		`{"op":"stop","test_id":"st-ok|evil"}`,
	} {
		c, _ := p2Ctx("p5-1", "/stress_test", body)
		s.handleP5StressTest(c)
		if c.Writer.Status() != http.StatusBadRequest {
			t.Errorf("body %.90q: status=%d, want 400", body, c.Writer.Status())
		}
	}
	if after := p2Count(t, s, []string{protocol.TaskTypeStressTestStart, protocol.TaskTypeStressTestStop}); after != before {
		t.Fatalf("invalid stress_test requests queued tasks: %d -> %d", before, after)
	}
}

func TestP5StressTestRequiresOperator(t *testing.T) {
	s := mustTenantServer(t)
	sysadminSeed(t, s, "p5-2")
	c, _ := p2Ctx("p5-2", "/stress_test", `{"op":"status"}`)
	c.Set("user_role", "viewer")
	s.handleP5StressTest(c)
	if c.Writer.Status() != http.StatusForbidden {
		t.Fatalf("viewer status=%d, want 403", c.Writer.Status())
	}
	var n int64
	s.db.Model(&db.Task{}).Where("agent_id = ?", "p5-2").Count(&n)
	if n != 0 {
		t.Fatalf("viewer queued %d task(s), want 0", n)
	}
}

func TestP5ApprovalGating(t *testing.T) {
	s := newTasksTestServer(t)
	s.cfg = &config.Config{}
	s.cfg.Security.RequireApproval = true
	for _, tt := range []string{protocol.TaskTypeStressTestStart, protocol.TaskTypeStressTestStop} {
		seedAgent(t, s, "agent-p5-"+tt)
		task, err := s.createTask("agent-p5-"+tt, tt, "tcp|127.0.0.1|1", "", "", "duration=1,workers=1,rate=1", 0, 0)
		if err != nil {
			t.Fatalf("createTask(%s): %v", tt, err)
		}
		if task.Status != TaskStatusPendingApproval {
			t.Fatalf("dangerous P5 task %q must start pending_approval, got %q", tt, task.Status)
		}
	}
	seedAgent(t, s, "agent-p5-status")
	task, err := s.createTask("agent-p5-status", protocol.TaskTypeStressTestStatus, "", "", "", "", 0, 0)
	if err != nil {
		t.Fatalf("createTask(status): %v", err)
	}
	if task.Status != "pending" {
		t.Fatalf("read-only P3 task stress_test_status should stay pending, got %q", task.Status)
	}
}
