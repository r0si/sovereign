package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/r0si/sovereign/internal/db"
)

// TestAgentListTagFilterUsesTheStoredTagColumn: the list filter JOINed
// agent_tag_assignments, a table no production path writes, so filtering the
// Beacons page by a real tag always answered "no agents". The filter now matches
// the tag NAME inside the delimited implants.tags column.
func TestAgentListTagFilterUsesTheStoredTagColumn(t *testing.T) {
	s := mustTenantServer(t)
	for id, tags := range map[string]string{
		"tf-a":     "critical,prod",
		"tf-b":     "productive", // must not match the tag named "prod"
		"tf-c":     "",
		"tf-other": "prod",
		"tf-space": "critical, prod", // separator whitespace must not hide a tag
	} {
		seedTenantAgent(t, s, id, 1)
		if err := s.db.Model(&db.Implant{}).Where("id = ?", id).Update("tags", tags).Error; err != nil {
			t.Fatalf("stamp tags: %v", err)
		}
	}
	def := db.AgentTag{ID: "def-prod", Name: "prod", Color: "#123456", TenantID: 1}
	if err := s.db.Create(&def).Error; err != nil {
		t.Fatalf("seed tag: %v", err)
	}
	foreign := db.AgentTag{ID: "def-foreign", Name: "prod", Color: "#123456", TenantID: 2}
	if err := s.db.Create(&foreign).Error; err != nil {
		t.Fatalf("seed foreign tag: %v", err)
	}

	ids := func(tagID string) []string {
		c, _ := tenantScopedAdminContext(s, t, "tf-op", 1)
		c.Request = httptest.NewRequest(http.MethodGet, "/?tag_id="+tagID, nil)
		var got []string
		if err := s.implantListQuery(c).Pluck("id", &got).Error; err != nil {
			t.Fatalf("query: %v", err)
		}
		return got
	}

	got := ids(def.ID)
	if len(got) != 3 {
		t.Fatalf("tag filter matched %v, want the three agents carrying exactly \"prod\"", got)
	}
	for _, id := range got {
		if id == "tf-b" {
			t.Fatalf("the filter matched \"productive\" for tag \"prod\": %v", got)
		}
	}

	// A tag definition from another tenant cannot match anything.
	if got := ids(foreign.ID); len(got) != 0 {
		t.Fatalf("a foreign tag id matched %v", got)
	}
	// An unknown id is empty, not "filter ignored".
	if got := ids("no-such-tag"); len(got) != 0 {
		t.Fatalf("an unknown tag id matched %v", got)
	}
}

// TestBatchAgentTagsSkipsNamesWithoutADefinition: the batch endpoint renders chips
// from the tenant's tag inventory, so a free-text name the operator typed into an
// agent with no matching definition has nothing to render and must be skipped
// rather than returned with an empty id and colour.
func TestBatchAgentTagsSkipsNamesWithoutADefinition(t *testing.T) {
	s := mustTenantServer(t)
	seedTenantAgent(t, s, "bt-a", 1)
	if err := s.db.Model(&db.Implant{}).Where("id = ?", "bt-a").
		Update("tags", "defined, typed-by-hand").Error; err != nil {
		t.Fatalf("stamp tags: %v", err)
	}
	if err := s.db.Create(&db.AgentTag{ID: "bt-def", Name: "defined", Color: "#abcdef", TenantID: 1}).Error; err != nil {
		t.Fatalf("seed tag: %v", err)
	}

	body, _ := json.Marshal(map[string][]string{"agent_ids": {"bt-a"}})
	c, w := tenantScopedAdminContext(s, t, "bt-op", 1)
	c.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	s.handleBatchAgentTags(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}

	var payload map[string][]struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	unmarshalData(t, w.Body.Bytes(), &payload)
	tags := payload["bt-a"]
	if len(tags) != 1 || tags[0].Name != "defined" || tags[0].ID != "bt-def" {
		t.Fatalf("tags = %+v, want only the defined one", tags)
	}
}
