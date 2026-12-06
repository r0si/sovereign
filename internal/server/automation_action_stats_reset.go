package server

import (
	"fmt"

	"github.com/gin-gonic/gin"
)

// Resetting automation action counters.
//
// The counters are an operational indicator, not an audit fact: a rule that
// failed for a week and was then fixed keeps a red "failing" state forever
// otherwise, and an indicator that can only get worse is one operators learn
// to ignore. Clearing is audited, because "the failures disappeared" is
// exactly the kind of change someone will want to explain later.
//
// POST /api/automation/action-stats/reset
func (s *Server) handleResetAutomationActionStats(c *gin.Context) {
	before := ruleActionStatsSnapshot()
	resetRuleActionStats()
	s.LogAuditRecord(c, "automation_action_stats_reset", "automation", "",
		fmt.Sprintf("cleared action counters for %d rule(s)", len(before)), true, nil)
	respond(c, gin.H{"cleared": len(before), "scope": "all"})
}
