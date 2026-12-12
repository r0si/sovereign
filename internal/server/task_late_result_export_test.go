package server

import (
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
)

// TestLateResultIsExportable pins the export contract for the late-result
// fields: a cancelled task's status column says cancelled, so the file needs a
// separate column to say what the agent reported after the abort. It is
// selectable and in the full preset, but never added to the default CSV.
func TestLateResultIsExportable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := mustTenantServer(t)
	now := time.Now().Truncate(time.Second)
	if err := s.db.Create(&db.Implant{ID: "late-export-agent", TenantID: 1, Hostname: "web-01", Status: "online", LastSeen: now}).Error; err != nil {
		t.Fatal(err)
	}
	task := db.Task{
		AgentID: "late-export-agent", TenantID: 1, Type: "shell", Command: "whoami",
		Status: "cancelled", Error: "cancelled by operator", Result: "administrator",
		LateResult: true, LateResultStatus: "completed", LateResultAt: &now,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}

	export := func(query string) map[string]interface{} {
		_, doc := callTaskExport(t, s, query)
		if len(doc.Tasks) != 1 {
			t.Fatalf("%s: tasks = %d, want 1", query, len(doc.Tasks))
		}
		return doc.Tasks[0]
	}

	// The default document carries late_result: with the CSV rendering retired there is one
	// default column set, and it is the JSON one.
	def := export("")
	if _, ok := def["late_result"]; !ok {
		t.Fatalf("the default export is missing late_result: %v", def)
	}

	selected := export("?fields=type,late_result")
	if len(selected) != 2 || selected["late_result"] != "completed" {
		t.Fatalf("selection = %v, want type and late_result=completed", selected)
	}

	full := export("?fields=full")
	if _, ok := full["late_result"]; !ok {
		t.Fatalf("the full preset does not include late_result: %v", full)
	}
}
