package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/server/middleware"
)

// exportDoc is the JSON document /tasks/export returns now that the CSV rendering is gone.
type exportDoc struct {
	Count     int                      `json:"count"`
	Truncated bool                     `json:"truncated"`
	Format    string                   `json:"format"`
	Tasks     []map[string]interface{} `json:"tasks"`
}

// callTaskExport runs the export as a tenant-1 admin and decodes the document. Tests that
// used to parse CSV now read keys; the contract they guard (column selection, presets,
// bounds, truncation, engagement names) is the same one.
func callTaskExport(t *testing.T, s *Server, query string) (*httptest.ResponseRecorder, exportDoc) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/tasks/export"+query, nil)
	c.Set("user", "admin")
	c.Set("user_role", db.RoleAdmin)
	c.Set("user_id", uint(1))
	c.Set(middleware.TenantIDContextKey, uint(1))
	s.handleExportTasks(c)
	if w.Code != http.StatusOK {
		t.Fatalf("%s = %d (%s)", query, w.Code, w.Body.String())
	}
	var doc exportDoc
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatalf("%s: decode: %v (%s)", query, err, w.Body.String())
	}
	return w, doc
}

// exportAgents lists the "agent" column of an export response, which is how the
// engagement-filter tests compare a scoped export with the fleet.
func exportAgents(t *testing.T, w *httptest.ResponseRecorder) []string {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", w.Code, w.Body.String())
	}
	var doc exportDoc
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode: %v (%s)", err, w.Body.String())
	}
	out := make([]string, 0, len(doc.Tasks))
	for _, row := range doc.Tasks {
		agent, _ := row["agent"].(string)
		out = append(out, agent)
	}
	return out
}
