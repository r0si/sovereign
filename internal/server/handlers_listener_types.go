package server

import (
	"github.com/gin-gonic/gin"
)

// handleListListenerTypes answers what this server can bind, straight from the registry
// that also validates the create call.
//
// It exists because the console had to hardcode the transport list: `listenerSchemeHint`
// carried one copy and the Generate page's transport picker another, so a server-side
// addition was invisible until someone edited the UI. With this endpoint the console and
// any automation read the same table the server enforces.
func (s *Server) handleListListenerTypes(c *gin.Context) {
	types := ListenerTypes()
	serverLevel := make([]gin.H, 0, len(serverLevelTransports))
	for name, where := range serverLevelTransports {
		serverLevel = append(serverLevel, gin.H{"transport": name, "configured_by": where})
	}
	respond(c, gin.H{
		"types":         types,
		"server_level":  serverLevel,
		"count":         len(types),
		"bindable_list": bindableSchemeList(),
	})
}
