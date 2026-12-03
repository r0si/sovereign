package server

import (
	"github.com/r0si/sovereign/internal/db"
	"github.com/r0si/sovereign/internal/scripting"
)

// loadScriptsFromDB loads enabled scripts into the scripting engine at boot.
// The HTTP console that managed them was removed with the unrouted scripting
// API; the engine itself is still used by the automation "run_script" action,
// so scripts created through that path (or seeded in the DB) still execute.
func (s *Server) loadScriptsFromDB() {
	var rows []db.Script
	if err := s.db.Where("enabled = ?", true).Find(&rows).Error; err != nil {
		return
	}
	engine := scripting.GetEngine()
	for _, row := range rows {
		_ = engine.LoadScript(row.ID, row.Name, row.Code)
	}
}
