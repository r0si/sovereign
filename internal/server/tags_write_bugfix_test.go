package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
)

// TestAgentNoteAndTagsClear pins the write contract: an explicitly empty field
// CLEARS the stored value. Both bodies used to test `!= ""`, so wiping the notes
// box in the console (or deleting every tag) and pressing Save changed nothing and
// the old text came back on reload.
func TestAgentNoteAndTagsClear(t *testing.T) {
	s := mustTenantServer(t)
	seedAgentRow(t, s, "note-clear", 1, "existing note")
	if err := s.db.Model(&db.Implant{}).Where("id = ?", "note-clear").Update("tags", "red, blue").Error; err != nil {
		t.Fatalf("seed tags: %v", err)
	}

	// JSON: both fields explicitly empty.
	c, w := agentCtx(http.MethodPost, "/api/agents/note-clear/note", `{"notes":"","tags":""}`,
		"application/json", 1, db.RoleAdmin, gin.Params{{Key: "id", Value: "note-clear"}})
	s.handleUpdateNote(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}
	var stored db.Implant
	if err := s.db.Where("id = ?", "note-clear").First(&stored).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if stored.Notes != "" || stored.Tags != "" {
		t.Fatalf("clearing did not stick: notes=%q tags=%q", stored.Notes, stored.Tags)
	}

	// Form body: the same, and an omitted field stays untouched.
	if err := s.db.Model(&db.Implant{}).Where("id = ?", "note-clear").
		Updates(map[string]interface{}{"notes": "keep me", "tags": "green"}).Error; err != nil {
		t.Fatalf("reseed: %v", err)
	}
	form := url.Values{"notes": {""}}
	c, w = agentCtx(http.MethodPost, "/api/agents/note-clear/note", form.Encode(),
		"application/x-www-form-urlencoded", 1, db.RoleAdmin, gin.Params{{Key: "id", Value: "note-clear"}})
	s.handleUpdateNote(c)
	if w.Code != http.StatusOK {
		t.Fatalf("form status = %d body = %s", w.Code, w.Body.String())
	}
	if err := s.db.Where("id = ?", "note-clear").First(&stored).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if stored.Notes != "" {
		t.Fatalf("form clearing did not stick: notes=%q", stored.Notes)
	}
	if stored.Tags != "green" {
		t.Fatalf("an omitted tags field was touched: %q", stored.Tags)
	}
}

// TestAgentTagAssignmentIsNormalized: the assignment was written verbatim, so a
// caller could store duplicates, stray separators and names longer than the
// definition limit -- all of which the definitions and the list filter cannot match.
func TestAgentTagAssignmentIsNormalized(t *testing.T) {
	s := mustTenantServer(t)
	seedAgentRow(t, s, "note-norm", 1, "")

	c, w := agentCtx(http.MethodPost, "/api/agents/note-norm/note", `{"tags":" blue , red ,, blue "}`,
		"application/json", 1, db.RoleAdmin, gin.Params{{Key: "id", Value: "note-norm"}})
	s.handleUpdateNote(c)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
	}
	var stored db.Implant
	if err := s.db.Where("id = ?", "note-norm").First(&stored).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if stored.Tags != "blue, red" {
		t.Fatalf("tags = %q, want the trimmed, deduplicated list", stored.Tags)
	}

	// A name the definition layer could never hold is refused instead of stored.
	long := strings.Repeat("x", maxTagNameLen+1)
	c, w = agentCtx(http.MethodPost, "/api/agents/note-norm/note", `{"tags":"ok,`+long+`"}`,
		"application/json", 1, db.RoleAdmin, gin.Params{{Key: "id", Value: "note-norm"}})
	s.handleUpdateNote(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("oversized tag name = %d, want 400 (%s)", w.Code, w.Body.String())
	}
	if err := s.db.Where("id = ?", "note-norm").First(&stored).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if stored.Tags != "blue, red" {
		t.Fatalf("a rejected assignment was written anyway: %q", stored.Tags)
	}
}
