package server

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/util"
)

const (
	maxTagNameLen   = 64
	tagColorPattern = `^#[0-9a-fA-F]{6}$`
)

var tagColorRe = regexp.MustCompile(tagColorPattern)

// validTagName rejects empty, overlong, comma-containing (tags are stored
// comma-separated in some flows) or control-character tag names.
func validTagName(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > maxTagNameLen {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f || r == ',' {
			return false
		}
	}
	return true
}

func validTagColor(color string) bool {
	return tagColorRe.MatchString(color)
}

func (s *Server) handleAPITagList(c *gin.Context) {
	var tags []db.AgentTag
	if err := s.tenantScope(s.db.Model(&db.AgentTag{}), c).Order("name asc").Find(&tags).Error; err != nil {
		handleQueryError(c, err, "Failed to list tags")
		return
	}
	respond(c, tags)
}

func (s *Server) handleAPITagCreate(c *gin.Context) {
	if !s.requireOperator(c) {
		return
	}
	var req struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Name == "" {
		respondError(c, http.StatusBadRequest, "name required")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if !validTagName(req.Name) {
		respondError(c, http.StatusBadRequest, "invalid tag name (max 64 chars, no commas or control characters)")
		return
	}
	if req.Color == "" {
		req.Color = "#3498db"
	}
	if !validTagColor(req.Color) {
		respondError(c, http.StatusBadRequest, "invalid color (expected #RRGGBB)")
		return
	}
	tag := db.AgentTag{
		ID:    util.NewString(),
		Name:  req.Name,
		Color: req.Color,
		// Tags are per tenant now: uniqueness is (tenant_id, name), so two tenants can each
		// have a "critical" tag without colliding.
		TenantID:  s.currentTenantID(c),
		CreatedBy: c.GetString("user"),
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := s.db.Create(&tag).Error; err != nil {
		respondError(c, http.StatusInternalServerError, sanitizeError(err, "Tag creation"))
		return
	}
	s.LogAuditRecord(c, "tag_create", "tag", tag.ID, "Tag "+tag.Name+" created", true, nil)
	respond(c, gin.H{"tag": tag})
}

func (s *Server) handleAPITagUpdate(c *gin.Context) {
	if !s.requireOperator(c) {
		return
	}
	id := c.Param("id")
	var tag db.AgentTag
	if err := s.tenantScope(s.db.Model(&db.AgentTag{}), c).Where("id = ?", id).First(&tag).Error; err != nil {
		respondError(c, http.StatusNotFound, "tag not found")
		return
	}
	var req struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "invalid body")
		return
	}
	if req.Name != "" {
		req.Name = strings.TrimSpace(req.Name)
		if !validTagName(req.Name) {
			respondError(c, http.StatusBadRequest, "invalid tag name (max 64 chars, no commas or control characters)")
			return
		}
		tag.Name = req.Name
	}
	if req.Color != "" {
		if !validTagColor(req.Color) {
			respondError(c, http.StatusBadRequest, "invalid color (expected #RRGGBB)")
			return
		}
		tag.Color = req.Color
	}
	tag.UpdatedAt = time.Now()
	if err := s.db.Save(&tag).Error; err != nil {
		respondError(c, http.StatusInternalServerError, "failed to update tag")
		return
	}
	s.LogAuditRecord(c, "tag_update", "tag", tag.ID, "Tag "+tag.Name+" updated", true, nil)
	respond(c, gin.H{"tag": tag})
}

func (s *Server) handleAPITagDelete(c *gin.Context) {
	if !s.requireOperator(c) {
		return
	}
	id := c.Param("id")
	var tag db.AgentTag
	if err := s.tenantScope(s.db.Model(&db.AgentTag{}), c).Where("id = ?", id).First(&tag).Error; err != nil {
		respondError(c, http.StatusNotFound, "tag not found")
		return
	}
	_ = s.db.Model(&tag).Association("Agents").Clear() // the tag delete below is the source of truth for the cascade
	if err := s.db.Delete(&tag).Error; err != nil {
		respondError(c, http.StatusInternalServerError, sanitizeError(err, "Tag deletion"))
		return
	}
	s.LogAuditRecord(c, "tag_delete", "tag", id, "Tag "+tag.Name+" deleted", true, nil)
	respond(c, gin.H{})
}

// splitAgentTags parses the comma-separated tag list stored on implants.tags.
//
// That column is the real assignment: no production path ever writes the
// agent_tag_assignments join table (only a test did), which is why the read
// endpoints below used to answer "no tags" for every agent. agent_tags is the
// per-tenant INVENTORY of tag definitions (id, name, colour); this is the
// assignment.
func splitAgentTags(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	seen := make(map[string]struct{})
	out := make([]string, 0, 4)
	for _, part := range strings.Split(raw, ",") {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

// normalizeTagAssignment validates and canonicalises a caller-supplied tag list
// ("b, a ,, b" -> "b, a"). It keeps the stored assignment consistent with the
// definitions the console renders ("a, b" is split and trimmed on both sides) and
// rejects what an operator cannot have meant: names longer than the definition
// limit and control characters.
func normalizeTagAssignment(raw string) (string, error) {
	names := splitAgentTags(raw)
	if len(names) == 0 {
		return "", nil
	}
	for _, name := range names {
		if !validTagName(name) {
			return "", fmt.Errorf("invalid tag name %q (max %d chars, no control characters)", name, maxTagNameLen)
		}
	}
	return strings.Join(names, ", "), nil
}

func (s *Server) handleAgentTags(c *gin.Context) {
	id := c.Param("id")
	// The agent id comes from the URL: verify it belongs to the caller before disclosing which
	// tags (i.e. which classification) another tenant put on their host.
	agent, ok := s.getAgentOrFail(c, id)
	if !ok {
		return
	}
	names := splitAgentTags(agent.Tags)
	if len(names) == 0 {
		respond(c, gin.H{"tags": []db.AgentTag{}})
		return
	}
	var tags []db.AgentTag
	if err := s.tenantScope(s.db.Model(&db.AgentTag{}), c).
		Where("name IN ?", names).Order("name asc").Find(&tags).Error; err != nil {
		handleQueryError(c, err, "Failed to load agent tags")
		return
	}
	respond(c, gin.H{"tags": tags})
}

// handleBatchAgentTags returns tags for multiple agents in a single request,
// eliminating the N+1 problem on the agents list page.
func (s *Server) handleBatchAgentTags(c *gin.Context) {
	var req struct {
		AgentIDs []string `json:"agent_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.AgentIDs) == 0 {
		respondError(c, http.StatusBadRequest, "agent_ids required")
		return
	}

	// The id list is caller-supplied, so it is narrowed to the agents this caller
	// can see before their tags are read.
	var agents []struct {
		ID   string
		Tags string
	}
	if err := s.tenantScope(s.db.Model(&db.Implant{}), c).
		Select("id", "tags").Where("id IN ?", req.AgentIDs).Find(&agents).Error; err != nil {
		handleQueryError(c, err, "Failed to load agent tags")
		return
	}

	nameSet := make(map[string]struct{})
	for _, a := range agents {
		for _, n := range splitAgentTags(a.Tags) {
			nameSet[n] = struct{}{}
		}
	}
	byName := make(map[string]db.AgentTag, len(nameSet))
	if len(nameSet) > 0 {
		names := make([]string, 0, len(nameSet))
		for n := range nameSet {
			names = append(names, n)
		}
		// One lookup for every name in play, instead of one per agent.
		var defs []db.AgentTag
		if err := s.tenantScope(s.db.Model(&db.AgentTag{}), c).Where("name IN ?", names).Find(&defs).Error; err != nil {
			handleQueryError(c, err, "Failed to load agent tags")
			return
		}
		for _, def := range defs {
			byName[def.Name] = def
		}
	}

	tagsByAgent := make(map[string][]gin.H, len(agents))
	for _, a := range agents {
		for _, n := range splitAgentTags(a.Tags) {
			def, ok := byName[n]
			if !ok {
				// A name with no definition in this tenant: nothing to render.
				continue
			}
			tagsByAgent[a.ID] = append(tagsByAgent[a.ID], gin.H{
				"id":    def.ID,
				"name":  def.Name,
				"color": def.Color,
			})
		}
	}

	respond(c, tagsByAgent)
}
