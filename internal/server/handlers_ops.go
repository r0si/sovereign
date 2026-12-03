package server

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/sovereign/internal/db"
)

// auditReadyChainWindow bounds the work /ready does on the audit chain: enough to
// catch tampering with recent history, cheap on a poll every few seconds.
const auditReadyChainWindow = 200

// noteAuditChainTamper records a chain-integrity failure once per bad row, so a
// health probe polling /ready does not write an audit entry (and a log line)
// every few seconds.
func (s *Server) noteAuditChainTamper(verdict auditChainVerdict) {
	if s == nil {
		return
	}
	s.auditTamperMu.Lock()
	repeated := s.auditTamperID == verdict.FirstBadID
	if !repeated {
		s.auditTamperID = verdict.FirstBadID
	}
	s.auditTamperMu.Unlock()
	if repeated {
		return
	}
	slog.Error("Audit chain integrity failure", "first_bad_id", verdict.FirstBadID, "reason", verdict.Reason)
	s.LogAuditRecord(nil, "audit_chain_tamper", "audit", "",
		fmt.Sprintf("audit chain verification failed at row %d: %s", verdict.FirstBadID, verdict.Reason), false, nil)
}

func (s *Server) handleReadyCheck(c *gin.Context) {
	checks := gin.H{}
	ready := true

	// Check database connectivity
	if s == nil || s.db == nil {
		checks["database"] = "unavailable: database is not initialized"
		ready = false
	} else if sqlDB, err := s.db.DB(); err != nil {
		checks["database"] = "error: " + sanitizeError(err, "Server operation")
		ready = false
	} else if err := sqlDB.Ping(); err != nil {
		checks["database"] = "error: " + sanitizeError(err, "Server operation")
		ready = false
	} else {
		checks["database"] = "connected"
	}

	var listenerCount int64
	// Keep checks.listeners as the historical count, but readiness is based on
	// both persisted error state and the listeners this process actually owns.
	checks["listener_failures"] = []listenerReadinessFailure{}
	if s == nil || s.db == nil {
		checks["listeners"] = "unavailable: database is not initialized"
		checks["listener_failures"] = []listenerReadinessFailure{{
			Reason: "database is unavailable; configured listener state cannot be checked",
		}}
		ready = false
	} else if err := s.db.Model(&db.Listener{}).Count(&listenerCount).Error; err != nil {
		checks["listeners"] = "error: " + sanitizeError(err, "Server operation")
		checks["listener_failures"] = []listenerReadinessFailure{{
			Reason: "database error prevents checking configured listeners: " + sanitizeError(err, "Server operation"),
		}}
		ready = false
	} else {
		checks["listeners"] = listenerCount
		var enabledListeners []db.Listener
		if err := s.db.Where("enabled = ?", true).Order("id").Find(&enabledListeners).Error; err != nil {
			checks["listener_failures"] = []listenerReadinessFailure{{
				Reason: "database error prevents loading enabled listeners: " + sanitizeError(err, "Server operation"),
			}}
			ready = false
		} else {
			failures := s.listenerReadinessFailures(enabledListeners)
			checks["listener_failures"] = failures
			if len(failures) > 0 {
				ready = false
			}
		}
	}

	// Audit chain integrity. Deliberately does NOT make the server unready: a
	// tampered log is a forensic alarm about the past, and taking the C2 offline
	// over it would be the wrong response. It is reported in checks/warnings and
	// logged once per finding, so /ready polling cannot spam the log.
	var warnings []string
	if s != nil && s.db != nil {
		verdict := s.verifyAuditChain(auditReadyChainWindow)
		if verdict.OK {
			checks["audit_chain"] = fmt.Sprintf("ok (%d entries)", verdict.Checked)
		} else {
			checks["audit_chain"] = fmt.Sprintf("integrity failure at row %d: %s", verdict.FirstBadID, verdict.Reason)
			warnings = append(warnings, "audit chain integrity failure")
			s.noteAuditChainTamper(verdict)
		}
		// A bounded async queue can drop under a burst. That is not silent:
		// surface the process-lifetime count on the probe operators actually
		// watch, so "some audit rows are missing" can page someone.
		if dropped := s.auditDropped.Load(); dropped > 0 {
			checks["audit_dropped"] = dropped
			warnings = append(warnings, fmt.Sprintf("%d audit entr(ies) were dropped because the write queue was full", dropped))
		}
		// Batches that could not be written are parked on disk instead of lost.
		// A backlog there means the database was unreachable, so it is a
		// warning; the recovered count is informational.
		if pending := s.auditSpillPending(); pending > 0 {
			checks["audit_spill_pending"] = pending
			warnings = append(warnings, fmt.Sprintf("%d audit batch(es) are parked on disk waiting for the database", pending))
		}
		if spilled := s.auditSpilled.Load(); spilled > 0 {
			checks["audit_spilled"] = spilled
		}
		// A reliable WebSocket frame that met a full client queue costs that
		// client its socket: it reconnects and resyncs, so nothing is lost —
		// but a rising count means browsers are falling behind, which the
		// operator should see before they report "the console froze".
		if slow := s.wsSlowClientDrops.Load(); slow > 0 {
			checks["ws_slow_clients"] = fmt.Sprintf("%d dropped for a full send queue", slow)
			warnings = append(warnings, fmt.Sprintf("%d console socket(s) were closed for a full queue and resynced on reconnect", slow))
		}
	}

	// Delivery and action health are warnings, not readiness: a route nobody can reach does not make the process unready,
	// but a monitor should be able to alert on it without scraping a UI. Both figures come from in-memory counters, so a
	// frequent poll costs nothing.
	if s != nil && s.db != nil {
		failingRoutes := notificationRouteFailingCount()
		checks["notification_delivery"] = deliverySummary(failingRoutes)
		s.noteObservabilityWarning("notification_delivery", "notification route deliveries are failing", failingRoutes)
		if failingRoutes > 0 {
			warnings = append(warnings, fmt.Sprintf("%d notification route(s) are failing", failingRoutes))
		}
		loadedPlugins, rejectedPlugins := s.pluginRejectionSummary()
		checks["plugins"] = fmt.Sprintf("%d loaded, %d rejected", loadedPlugins, rejectedPlugins)
		if rejectedPlugins > 0 {
			warnings = append(warnings, fmt.Sprintf("%d plugin package(s) were rejected at load; see /api/plugins/failures", rejectedPlugins))
		}
		// Automatic retries are a link-health signal: a burst means enumerations are timing out, which the failure report can
		// only show as ordinary reasons. Counted in memory, so a frequent poll costs nothing.
		retries, lastRetry := autoRetrySnapshot()
		retrySummary := fmt.Sprintf("%d since process start", retries)
		if !lastRetry.IsZero() {
			retrySummary += ", last " + lastRetry.UTC().Format(time.RFC3339)
		}
		checks["auto_retries"] = retrySummary
		// Bundle signing is informational, never a warning: an unsigned bundle is a legitimate choice, and a probe that warns
		// about it would be muted within a day. What matters is that an operator can SEE which one this deployment produces
		// without grepping the startup log.
		if bundleSigner() != nil {
			checks["bundle_signing"] = "configured: handover bundles are signed (ed25519)"
		} else {
			checks["bundle_signing"] = "not configured: handover bundles are unsigned (" +
				bundleSigningKeyEnv + " is unset or malformed)"
		}
		if retries >= autoRetryReadyWarningThreshold {
			warnings = append(warnings,
				fmt.Sprintf("%d task(s) were re-issued automatically; enumerations are timing out on this link", retries))
		}
		failingRules := automationActionFailingCount()
		checks["automation_actions"] = fmt.Sprintf("%d rule(s) whose actions never landed", failingRules)
		s.noteObservabilityWarning("automation_actions", "automation rule actions are not landing", failingRules)
		if failingRules > 0 {
			warnings = append(warnings, fmt.Sprintf("%d automation rule(s) are firing without their actions landing", failingRules))
		}

		// The per-agent beacon budget: an agent that checks in too fast is
		// refused on its own. The counters are here so a fleet that "went
		// offline" can be told apart from a fleet that was throttled.
		if s.agentRateLimiter != nil {
			tracked := s.agentRateLimiter.Tracked()
			limited := s.agentRateLimiter.Limited()
			checks["beacon_agents"] = fmt.Sprintf("%d agent(s) tracked, %d check-in(s) refused", tracked, limited)
			if limited > 0 {
				warnings = append(warnings,
					fmt.Sprintf("%d beacon check-in(s) were refused by the per-agent rate limit", limited))
			}
		}

		// A stalled queue is a beacon that is not polling: the work is accepted and never consumed, which the task list shows
		// only as rows an operator has to scroll through. Counted here because the probe is the thing that runs when nobody is
		// watching the console.
		if s.db != nil {
			stalledBeacons, queued := s.stalledQueueSummary(c)
			checks["task_queue"] = fmt.Sprintf("%d task(s) queued, %d beacon(s) not draining", queued, stalledBeacons)
			if stalledBeacons > 0 {
				warnings = append(warnings,
					fmt.Sprintf("%d beacon(s) have tasks they are not consuming; the queue depth report names them", stalledBeacons))
			}
		}
		// A deployment that cannot build a payload is broken in a way nobody notices until they need one. The probe is the thing
		// running when nobody is watching, so it reports the toolchain state from its short-lived cache rather than by shelling out on
		// every poll.
		// Whether builds have been WORKING, not just whether they could: a deployment where every build fails is broken in a way nobody
		// notices until they need a payload. The snapshot warns only when the evidence is unambiguous (three or more builds, none of them
		// successful), so a single typo does not turn /ready yellow.
		if health := s.buildHealth(); health.Scanned {
			checks["build_history"] = health.Text
			if health.Warn {
				warnings = append(warnings,
					"payload builds are failing consistently; GET /api/stats/builds/failures names the cause")
			}
		}

		// Informational, never a warning - the same reasoning as bundle_signing. A probe whose answer depends on the process
		// environment (PATH, GOCACHE) would fire on a transient state and get muted, and the endpoint that owns the detail
		// (/api/generate/toolchain) says exactly what is missing and how to fix it.
		if problems, probed := s.toolchainProblems(); probed {
			if len(problems) == 0 {
				checks["build_toolchain"] = "ok"
			} else {
				checks["build_toolchain"] = fmt.Sprintf("%d problem(s): %s (see /api/generate/toolchain)", len(problems), problems[0])
			}
		}
	}

	// PostgreSQL recovery is only considered deployable after a real custom
	// dump has been restored and verified in a disposable database. SQLite
	// readiness retains its historical behaviour.
	if s != nil && databaseDriver(s.db) == "postgres" {
		health := BackupHealth{}
		if s.backupManager != nil {
			health = s.backupManager.Health()
		}
		ok, reason, age := false, "backup manager is not initialized", float64(0)
		if s.backupManager != nil {
			ok, reason, age = s.backupManager.postgresRestoreReadiness(time.Now())
		}
		checks["backup_restore"] = gin.H{
			"status":             reason,
			"age_seconds":        age,
			"last_restore":       health.LastRestore,
			"last_failure":       health.LastRestoreFailure,
			"last_error":         health.LastRestoreError,
			"checkpoint_ready":   health.CheckpointReady,
			"restore_checkpoint": health.RestoreCheckpoint,
		}
		if !ok {
			ready = false
		}
	}

	// Cluster role is reported, not gating: a follower is a healthy node that
	// simply must not be written to, and /ready must stay 200 for it or a load
	// balancer would remove the very node that can still answer reads.
	if cs := s.clusterStatus(); cs != nil {
		checks["cluster"] = cs
	}

	// A bound port is not a successful update. Only a fully ready process may
	// tell the restarter to discard the previous binary.
	if ready {
		s.markUpdateBootOK()
	}

	status := "ok"
	code := http.StatusOK
	if !ready {
		status = "not ready"
		code = http.StatusServiceUnavailable
	}
	payload := gin.H{
		"status": status,
		"checks": checks,
	}
	if len(warnings) > 0 {
		payload["warnings"] = warnings
	}
	// ?download=1 turns the snapshot into a file. A probe result is read once and pasted into a ticket, and "what did it say at
	// 02:14" is not answerable from a browser tab that has since re-polled. The filename carries the instant for the same reason.
	if strings.TrimSpace(c.Query("download")) != "" {
		at := time.Now().UTC()
		payload["probed_at"] = at.Format(time.RFC3339)
		c.Header("Content-Disposition",
			fmt.Sprintf(`attachment; filename="ready_%s.json"`, at.Format("2006-01-02_150405")))
		applyExportScope(c, "probe at "+at.Format(time.RFC3339))
	}
	c.JSON(code, payload)
}

func (s *Server) handleBuildLogs(c *gin.Context) {
	p := parsePagination(c, DefaultPageSize, MaxPageSize)
	filterStatus := c.Query("status")
	filterPlatform := c.Query("platform")
	filterListener := c.Query("listener_id")

	query := s.tenantScope(s.db.Model(&db.BuildLog{}), c)
	if filterStatus != "" {
		query = query.Where("status = ?", filterStatus)
	}
	if filterPlatform != "" {
		query = query.Where("platform = ?", filterPlatform)
	}
	if filterListener != "" {
		query = query.Where("listener_id = ?", filterListener)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		handleQueryError(c, err, "Failed to count build logs")
		return
	}

	var logs []db.BuildLog
	if err := query.Order("created_at desc").Offset(p.Offset).Limit(p.PageSize).Find(&logs).Error; err != nil {
		handleQueryError(c, err, "Failed to query build logs")
		return
	}

	var successCount, failedCount int64
	if err := s.tenantScope(s.db.Model(&db.BuildLog{}), c).Where("status = ?", "success").Count(&successCount).Error; err != nil {
		handleQueryError(c, err, "Failed to count successful builds")
		return
	}
	if err := s.tenantScope(s.db.Model(&db.BuildLog{}), c).Where("status = ?", "failed").Count(&failedCount).Error; err != nil {
		handleQueryError(c, err, "Failed to count failed builds")
		return
	}

	totalPages := (int(total) + p.PageSize - 1) / p.PageSize
	if totalPages < 1 {
		totalPages = 1
	}
	prevPage := p.Page - 1
	nextPage := p.Page + 1
	stats := s.getNavStats(c)
	data := gin.H{
		"Title":          "Sovereign - Build Logs",
		"ActiveNav":      "builds",
		"Logs":           logs,
		"Page":           p.Page,
		"PrevPage":       prevPage,
		"NextPage":       nextPage,
		"PageSize":       p.PageSize,
		"TotalPages":     totalPages,
		"Total":          int(total),
		"SuccessCount":   successCount,
		"FailedCount":    failedCount,
		"FilterStatus":   filterStatus,
		"FilterPlatform": filterPlatform,
	}
	for k, v := range stats {
		data[k] = v
	}

	s.renderPageOrJSON(c, data)
}

// logBuild creates a build log entry
func (s *Server) logBuild(tenantID uint, platform, format, c2URL string, listenerID uint, filename, status, errStr, outputPath string) {
	s.logBuildWithProfile(tenantID, platform, format, c2URL, listenerID, filename, status, errStr, outputPath, "", "")
}

// logBuildWithProfile additionally records the malleable profile for audit.
func (s *Server) logBuildWithProfile(tenantID uint, platform, format, c2URL string, listenerID uint, filename, status, errStr, outputPath, profileName, profileHash string) {
	user := "system"
	if err := s.db.Create(&db.BuildLog{
		TenantID:    tenantID,
		Platform:    platform,
		Format:      format,
		C2URL:       c2URL,
		ListenerID:  listenerID,
		Filename:    filename,
		User:        user,
		Status:      status,
		Error:       errStr,
		OutputPath:  outputPath,
		ProfileName: profileName,
		ProfileHash: profileHash,
	}).Error; err != nil {
		slog.Error("Failed to create build log", "error", err)
	}
}
