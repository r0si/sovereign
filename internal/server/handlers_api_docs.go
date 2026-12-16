package server

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/api"
)

func (s *Server) handleAPIDocsYAML(c *gin.Context) {
	// Served from the binary: see api/embed.go for why the filesystem is the wrong place to
	// look for this file.
	c.Header("Content-Type", "application/x-yaml")
	c.Data(http.StatusOK, "application/x-yaml", api.OpenAPISpec)
}
