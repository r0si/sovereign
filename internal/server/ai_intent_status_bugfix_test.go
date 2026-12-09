package server

import (
	"net/http"
	"testing"

	"github.com/r0si/sovereign/internal/db"
)

// TestApprovedIntentThatFailedIsNotRecordedAsExecuted: a tool that answers with an
// error still counted as "executed", so the intent history, the operator-action log
// and any auditor read a refused action as a landed one.
func TestApprovedIntentThatFailedIsNotRecordedAsExecuted(t *testing.T) {
	s := setupToolExecServer(t)
	me := seedAIUser(t, s, "ai-user", 1)
	// No agent row exists, so execute_command answers {"error":"agent not found"}
	// deterministically and without side effects.
	intent := seedAIIntent(t, s, 1, "pending", "execute_command",
		`{"agent_id":"ghost-agent","command":"whoami"}`, db.PermTasksWrite)

	c, w := intentCtx(intent.ID, me.ID, db.RoleAdmin)
	s.handleAIIntentApprove(c)
	if w.Code != http.StatusOK {
		t.Fatalf("approve = %d %s", w.Code, w.Body.String())
	}
	var reloaded db.AIExecutionIntent
	if err := s.db.First(&reloaded, "id = ?", intent.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.Status != "failed" {
		t.Fatalf("status = %q, want failed (the tool refused the action)", reloaded.Status)
	}
	if reloaded.Result == "" || reloaded.DecidedBy == "" {
		t.Fatalf("the refusal was not recorded: %+v", reloaded)
	}
}

// TestIntentTerminalStatus pins the mapping itself, including the success case
// that must stay "executed".
func TestIntentTerminalStatus(t *testing.T) {
	cases := map[string]string{
		`{"error":"agent not found"}`:                            "failed",
		`{"task_id":7,"status":"pending"}`:                       "executed",
		`{"result":"ok"}`:                                        "executed",
		`not json at all`:                                        "executed",
		`{"data":{"error":"nested errors are not tool errors"}}`: "executed",
	}
	for result, want := range cases {
		if got := intentTerminalStatus(result); got != want {
			t.Fatalf("intentTerminalStatus(%s) = %q, want %q", result, got, want)
		}
	}
}
