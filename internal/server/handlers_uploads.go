package server

import (
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// Operator-facing access to files the implant pushed into the uploads store
// (for example the archive produced by telegram_pack auto-exfil). Files live
// under <data_dir>/uploads/<agent>/ and are only reachable through the owning
// agent's tenant-scoped routes.

type uploadFileDTO struct {
	Filename  string `json:"filename"`
	Size      int64  `json:"size"`
	CreatedAt string `json:"created_at,omitempty"`
}

// validUploadFilename accepts a plain base name (no separators, no traversal,
// no control characters or Windows-reserved characters).
func validUploadFilename(name string) bool {
	if name == "" || len(name) > 128 || name == "." || name == ".." {
		return false
	}
	if strings.HasPrefix(name, ".") || strings.HasSuffix(strings.ToLower(name), ".tmp") {
		return false
	}
	if strings.ContainsAny(name, "/\\:*?\"<>|\x00") {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func (s *Server) listAgentUploadFiles(agentID string) ([]uploadFileDTO, error) {
	root, err := s.uploadsRootDir()
	if err != nil {
		return nil, err
	}
	agentDir := safeJoin(root, agentID)
	if agentDir == "" {
		return nil, os.ErrInvalid
	}
	entries, err := os.ReadDir(agentDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []uploadFileDTO{}, nil
		}
		return nil, err
	}
	out := make([]uploadFileDTO, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		// Staging temp files are dot-prefixed or carry a .tmp suffix.
		if strings.HasPrefix(name, ".") || strings.HasSuffix(strings.ToLower(name), ".tmp") {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		dto := uploadFileDTO{Filename: name, Size: info.Size()}
		if !info.ModTime().IsZero() {
			dto.CreatedAt = info.ModTime().UTC().Format(time.RFC3339)
		}
		out = append(out, dto)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		return out[i].Filename < out[j].Filename
	})
	return out, nil
}

// GET /agents/:id/uploads
func (s *Server) handleListAgentUploads(c *gin.Context) {
	id := c.Param("id")
	if _, ok := s.getAgentOrFail(c, id); !ok {
		return
	}
	files, err := s.listAgentUploadFiles(id)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "failed to list uploaded files")
		return
	}
	respond(c, gin.H{"uploads": files, "total": len(files)})
}

// GET /agents/:id/uploads/:filename
func (s *Server) handleServeUpload(c *gin.Context) {
	id := c.Param("id")
	if _, ok := s.getAgentOrFail(c, id); !ok {
		return
	}
	root, err := s.uploadsRootDir()
	if err != nil {
		respondError(c, http.StatusInternalServerError, "uploads directory unavailable")
		return
	}
	agentDir := safeJoin(root, id)
	if agentDir == "" {
		respondError(c, http.StatusBadRequest, "invalid agent id")
		return
	}
	filename := c.Param("filename")
	if !validUploadFilename(filename) {
		respondError(c, http.StatusBadRequest, "invalid filename")
		return
	}
	serveFileSafe(c, safeJoin(agentDir, filename), root, filename)
}

// deleteUploadFile removes one stored upload by agent + filename, enforcing the
// same basename rules as the serve route.
func (s *Server) deleteUploadFile(agentID, filename string) bool {
	root, err := s.uploadsRootDir()
	if err != nil {
		return false
	}
	agentDir := safeJoin(root, agentID)
	if agentDir == "" {
		return false
	}
	if !validUploadFilename(filename) {
		return false
	}
	target := safeJoin(agentDir, filename)
	if target == "" {
		return false
	}
	if err := os.Remove(target); err != nil {
		return false
	}
	return true
}
