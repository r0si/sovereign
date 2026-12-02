package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
)

func seedTimelineTask(t *testing.T, s *Server, id uint, agentID, command string, tenantID uint) {
	t.Helper()
	task := db.Task{AgentID: agentID, Type: "shell", Command: command, Status: "completed", Result: "result-of-" + command, TenantID: tenantID}
	task.ID = id
	if err := s.db.Create(&task).Error; err != nil {
		t.Fatalf("seed task: %v", err)
	}
}

// TestTimelineTenantScoped proves the shared timeline builder (page, JSON
// and CSV export) contains only the caller's tenant: foreign task commands,
// results and hostnames must not appear.
func TestTimelineTenantScoped(t *testing.T) {
	s := mustTenantServer(t)
	seedTenantAgent(t, s, "tl-own", 1)
	seedTenantAgent(t, s, "tl-foreign", 2)
	if err := s.db.Model(&db.Implant{}).Where("id = ?", "tl-own").Update("hostname", "OWN-TL-HOST").Error; err != nil {
		t.Fatalf("rename own: %v", err)
	}
	if err := s.db.Model(&db.Implant{}).Where("id = ?", "tl-foreign").Update("hostname", "FOREIGN-TL-HOST").Error; err != nil {
		t.Fatalf("rename foreign: %v", err)
	}
	seedTimelineTask(t, s, 91001, "tl-own", "own-secret-cmd", 1)
	seedTimelineTask(t, s, 91002, "tl-foreign", "foreign-secret-cmd", 2)
	for _, audit := range []db.AuditLog{
		{User: "tl-viewer", TenantID: 1, Action: "own_audit", Details: "OWN-AUDIT-DETAIL", Success: true},
		{User: "tl-outsider", TenantID: 2, Action: "foreign_audit", Details: "FOREIGN-AUDIT-DETAIL", Success: true},
		{User: "legacy", TenantID: 0, Action: "legacy_audit", Details: "LEGACY-AUDIT-DETAIL", Success: true},
	} {
		if err := s.db.Create(&audit).Error; err != nil {
			t.Fatalf("seed audit: %v", err)
		}
	}

	c, _ := tenantScopedAdminContext(s, t, "tl-viewer", 1)
	events, err := s.buildTimelineEvents(c, "", "", "", "", "")
	if err != nil {
		t.Fatalf("build timeline: %v", err)
	}
	var sb strings.Builder
	for _, ev := range events {
		sb.WriteString(ev.Type + "|" + ev.Action + "|" + ev.Details + "|" + ev.AgentName + "|")
	}
	blob := sb.String()
	for _, want := range []string{"own-secret-cmd", "OWN-TL-HOST", "OWN-AUDIT-DETAIL", "LEGACY-AUDIT-DETAIL"} {
		if !strings.Contains(blob, want) {
			t.Fatalf("own-tenant content %q missing from timeline", want)
		}
	}
	for _, leak := range []string{"foreign-secret-cmd", "result-of-foreign-secret-cmd", "FOREIGN-TL-HOST", "FOREIGN-AUDIT-DETAIL"} {
		if strings.Contains(blob, leak) {
			t.Fatalf("foreign-tenant content %q leaked into timeline", leak)
		}
	}
}

func TestTimelineTaskQueryFailureIs500(t *testing.T) {
	s := mustTenantServer(t)
	if err := s.db.Migrator().DropTable("tasks"); err != nil {
		t.Fatalf("drop tasks: %v", err)
	}
	for name, invoke := range map[string]func(*gin.Context){
		"page data": s.handleTimelineData,
		"api data":  s.handleAPITimelineData,
	} {
		c, w := tenantScopedAdminContext(s, t, "tl-failure-viewer", 1)
		invoke(c)
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("%s task query failure status=%d body=%s", name, w.Code, w.Body.String())
		}
	}
}

// TestTimelineExportAudited proves the CSV export writes an audit row.
func TestTimelineExportAudited(t *testing.T) {
	s := mustTenantServer(t)
	c, w := tenantScopedAdminContext(s, t, "tl-exporter", 1)
	c.Request, _ = http.NewRequest(http.MethodPost, "/", nil)
	s.handleTimelineExport(c)
	if w.Code != http.StatusOK {
		t.Fatalf("export status=%d, want 200", w.Code)
	}
	var n int64
	if err := s.db.Model(&db.AuditLog{}).Where("action = ?", "timeline_export").Count(&n).Error; err != nil {
		t.Fatalf("count audit: %v", err)
	}
	if n == 0 {
		t.Fatalf("no timeline_export audit row")
	}
}
