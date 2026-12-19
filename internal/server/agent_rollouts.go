package server

// agent_rollouts.go — fleet release registry and phased (cohort) rollouts for
// signed agent self-upgrade.
//
// The existing per-agent self_update path replaces one binary at a time. This
// file adds the fleet-scale control plane around the same signed envelope:
//
//	release  = one binary this server signed for upgrade (sha256 + ed25519 sig)
//	rollout  = ordered waves ("cohorts") of that release with a per-wave
//	           observation window, a failure threshold, pause/resume/cancel and
//	           one-click rollback to a previous release.
//
// Every upgrade task still goes through createTask, so RoE, adaptive OPSEC,
// engagement windows, kill-switch, per-agent capacity and two-man approval
// rules apply exactly as they do for the single-agent button. The rollout
// scheduler never bypasses the task pipeline; it only decides *when* a wave of
// agents receives the signed envelope and whether the observed outcomes allow
// the next wave to start.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/r0si/zshell/internal/db"
	"github.com/r0si/zshell/internal/payload"
	"github.com/r0si/zshell/internal/util"
	"gorm.io/gorm"
)

const (
	rolloutStatusRunning     = "running"
	rolloutStatusPaused      = "paused"
	rolloutStatusCompleted   = "completed"
	rolloutStatusFailed      = "failed"
	rolloutStatusCancelled   = "cancelled"
	rolloutStatusRolledBack  = "rolled_back"
	assignmentQueued         = "queued"
	assignmentSkipped        = "skipped"
	assignmentDispatched     = "dispatched"
	assignmentSucceeded      = "succeeded"
	assignmentFailed         = "failed"
	assignmentRolledBack     = "rolled_back"
	defaultRolloutCohort     = 10
	defaultRolloutObserveSec = 300
	defaultRolloutMaxFailPct = 10
	maxRolloutCohort         = 10000
	minRolloutObserveSec     = 1
	maxRolloutObserveSec     = 86400
	maxReleaseBinaryBytes    = 256 << 20
	rolloutSweepInterval     = 2 * time.Second
)

var releaseVersionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)

// ---------------------------------------------------------------------------
// Pure helpers
// ---------------------------------------------------------------------------

// splitWaves assigns sorted candidate indices to 1-based waves of at most
// cohortSize members. The last wave may be smaller.
func splitWaves(agentIDs []string, cohortSize int) [][]string {
	if cohortSize <= 0 || len(agentIDs) == 0 {
		return nil
	}
	var waves [][]string
	for i := 0; i < len(agentIDs); i += cohortSize {
		end := i + cohortSize
		if end > len(agentIDs) {
			end = len(agentIDs)
		}
		waves = append(waves, append([]string(nil), agentIDs[i:end]...))
	}
	return waves
}

// rolloutSelectorMatches reports whether an agent is in the rollout's cohort.
// Tags are ANDed (every requested tag must be present); OS/arch are compared
// case-insensitively and an empty selector field matches everything.
func rolloutSelectorMatches(agent db.Implant, osFilter, archFilter string, tags []string) bool {
	if osFilter != "" && !strings.EqualFold(strings.TrimSpace(agent.OS), strings.TrimSpace(osFilter)) {
		return false
	}
	if archFilter != "" && !strings.EqualFold(strings.TrimSpace(agent.Arch), strings.TrimSpace(archFilter)) {
		return false
	}
	if len(tags) == 0 {
		return true
	}
	have := map[string]bool{}
	for _, t := range strings.Split(agent.Tags, ",") {
		if t = strings.ToLower(strings.TrimSpace(t)); t != "" {
			have[t] = true
		}
	}
	for _, t := range tags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t != "" && !have[t] {
			return false
		}
	}
	return true
}

// elfMachineArch reads e_machine from a little-endian ELF header.
func elfMachineArch(data []byte) (string, error) {
	if len(data) < 20 || data[0] != 0x7f || data[1] != 'E' || data[2] != 'L' || data[3] != 'F' {
		return "", errors.New("module must be an ELF image")
	}
	if data[5] != 1 { // EI_DATA little endian
		return "", errors.New("ELF image must be little-endian")
	}
	machine := uint16(data[18]) | uint16(data[19])<<8
	switch machine {
	case 0x3e:
		return "amd64", nil
	case 0xb7:
		return "arm64", nil
	case 0x03:
		return "386", nil
	case 0x28:
		return "arm", nil
	default:
		return "", fmt.Errorf("unsupported ELF machine type 0x%04x", machine)
	}
}

// classifyReleaseBinary validates the image magic for platform and derives
// its architecture. A mismatch is refused before a release row exists.
func classifyReleaseBinary(platform string, data []byte) (format, arch string, err error) {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "windows":
		arch, err = peMachineArch(data)
		if err != nil {
			return "", "", fmt.Errorf("windows release must be a PE image: %w", err)
		}
		return "exe", arch, nil
	case "linux":
		arch, err = elfMachineArch(data)
		if err != nil {
			return "", "", fmt.Errorf("linux release must be an ELF image: %w", err)
		}
		return "elf", arch, nil
	default:
		return "", "", fmt.Errorf("unsupported release platform %q (windows or linux)", platform)
	}
}

func validReleaseVersion(v string) bool {
	return releaseVersionPattern.MatchString(strings.TrimSpace(v))
}

// rolloutEnvelope returns the signed self_update JSON envelope for a release.
// The signature is over the raw SHA-256 digest, exactly what the implant
// checks against its build-time pinned ed25519 key. Releases are normally
// signed at registration; this lazy fallback covers pre-seeded rows.
func rolloutEnvelope(release *db.AgentRelease) (string, error) {
	if release == nil {
		return "", errors.New("release is nil")
	}
	if release.Revoked {
		return "", errors.New("release has been revoked")
	}
	if release.DownloadURL == "" {
		return "", errors.New("release has no download URL")
	}
	sig := strings.TrimSpace(release.Signature)
	if sig == "" {
		generated, err := payload.SignUpdateHash(strings.ToLower(strings.TrimSpace(release.SHA256)))
		if err != nil {
			return "", fmt.Errorf("sign release: %w", err)
		}
		sig = generated
		release.Signature = generated
	}
	raw, err := json.Marshal(map[string]string{"url": release.DownloadURL, "signature": sig})
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// rolloutTaskResultStatus maps a self_update task status onto the rollout
// assignment outcome. Unknown or still-live statuses return ("", false).
func rolloutTaskOutcome(taskStatus string) (string, bool) {
	switch taskStatus {
	case "completed":
		return assignmentSucceeded, true
	case "failed", "timeout", "cancelled", "rejected":
		return assignmentFailed, true
	default:
		return "", false
	}
}

// ---------------------------------------------------------------------------
// Scheduler (called from the background loop in server_lifecycle.go and from
// handlers on explicit operator actions)
// ---------------------------------------------------------------------------

// startRolloutLoop runs sweepRollouts on a short ticker until shutdown.
func (s *Server) startRolloutLoop() {
	ticker := time.NewTicker(rolloutSweepInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			func() {
				defer func() {
					if r := recover(); r != nil {
						slog.Error("Panic in rollout sweep", "recover", r)
					}
				}()
				s.sweepRollouts(time.Now())
			}()
		}
	}
}

// sweepRollouts advances every running rollout once.
func (s *Server) sweepRollouts(now time.Time) {
	s.rolloutMu.Lock()
	defer s.rolloutMu.Unlock()
	var running []db.AgentRollout
	if err := s.db.Where("status = ?", rolloutStatusRunning).Order("id asc").Find(&running).Error; err != nil {
		slog.Warn("rollout sweep: load running rollouts failed", "err", err)
		return
	}
	for i := range running {
		ro := running[i]
		if err := s.advanceRolloutLocked(&ro, now); err != nil {
			slog.Warn("rollout sweep: advance failed", "rollout_id", ro.ID, "err", err)
		}
	}
}

// advanceRolloutLocked observes the current wave and, when its observation
// window has closed (or every dispatched agent already reported), evaluates
// the wave: failures above the threshold pause (or auto-roll back), otherwise
// the next wave is dispatched or the rollout completes. Caller holds
// s.rolloutMu.
func (s *Server) advanceRolloutLocked(ro *db.AgentRollout, now time.Time) error {
	if ro == nil || ro.Status != rolloutStatusRunning {
		return nil
	}
	var release db.AgentRelease
	if err := s.db.First(&release, ro.ReleaseID).Error; err != nil {
		return s.pauseRolloutLocked(ro, "target release no longer exists", now)
	}
	if release.Revoked {
		return s.pauseRolloutLocked(ro, "target release was revoked", now)
	}
	var wave []db.AgentRolloutAssignment
	if err := s.db.Where("rollout_id = ? AND wave = ?", ro.ID, ro.CurrentWave).Order("id asc").Find(&wave).Error; err != nil {
		return err
	}
	// Reconcile assignment states with their self_update tasks.
	var taskIDs []uint
	for _, a := range wave {
		if a.Status == assignmentDispatched && a.TaskID != nil {
			taskIDs = append(taskIDs, *a.TaskID)
		}
	}
	tasksByID := map[uint]db.Task{}
	if len(taskIDs) > 0 {
		var tasks []db.Task
		if err := s.db.Select("id, status, error").Where("id IN ?", taskIDs).Find(&tasks).Error; err != nil {
			return err
		}
		for _, t := range tasks {
			tasksByID[t.ID] = t
		}
	}
	pending := 0
	awaitingApproval := 0
	dispatched := 0
	for i := range wave {
		a := &wave[i]
		if a.Status != assignmentDispatched || a.TaskID == nil {
			if a.Status == assignmentDispatched || a.Status == assignmentSucceeded || a.Status == assignmentFailed {
				dispatched++
			}
			continue
		}
		dispatched++
		task, ok := tasksByID[*a.TaskID]
		outcome, done := "", false
		if ok {
			outcome, done = rolloutTaskOutcome(task.Status)
		}
		if ok && task.Status == TaskStatusPendingApproval {
			// Waiting on the two-man rule is not a failed upgrade: the wave
			// stays open until an operator approves or rejects the task.
			awaitingApproval++
			continue
		}
		if done {
			if outcome == assignmentSucceeded {
				// Staging alone is not success: the replacement is confirmed
				// only when the agent reconnects and reports the target
				// release version. Until then it stays dispatched and the
				// observation window decides.
				if agentVersionOf(s, a.AgentID) == release.Version {
					a.Status = assignmentSucceeded
					a.Detail = "agent reports target version " + release.Version
					finished := now
					a.FinishedAt = &finished
					if err := s.db.Save(a).Error; err != nil {
						return err
					}
				} else {
					// The task reported success but the agent has not come
					// back on the new binary yet: still unresolved.
					pending++
				}
				continue
			}
			a.Status = outcome
			if outcome == assignmentFailed {
				detail := strings.TrimSpace(task.Error)
				if detail == "" {
					detail = "self_update task ended with status " + task.Status
				}
				if len(detail) > 500 {
					detail = detail[:500]
				}
				a.Detail = detail
			}
			finished := now
			a.FinishedAt = &finished
			if err := s.db.Save(a).Error; err != nil {
				return err
			}
		} else {
			pending++
		}
	}

	if awaitingApproval > 0 {
		return nil
	}
	observed := ro.WaveStartedAt != nil && now.Sub(*ro.WaveStartedAt) >= time.Duration(ro.ObservationSeconds)*time.Second
	if (pending > 0 || dispatched == 0) && !observed {
		return nil
	}
	// Observation window closed or everyone answered: unresolved agents count
	// as failures so a silent no-op never lets the next wave start.
	failed, succeeded, unresolved := 0, 0, 0
	for i := range wave {
		a := &wave[i]
		switch a.Status {
		case assignmentDispatched:
			unresolved++
			failed++
			a.Status = assignmentFailed
			if a.TaskID != nil {
				if task, ok := tasksByID[*a.TaskID]; ok && task.Status == "completed" {
					a.Detail = fmt.Sprintf("self_update staged but the agent still reports version %q (want %q)", agentVersionOf(s, a.AgentID), release.Version)
				} else {
					a.Detail = "no upgrade confirmation within the observation window"
				}
			} else {
				a.Detail = "no upgrade confirmation within the observation window"
			}
			finished := now
			a.FinishedAt = &finished
			if err := s.db.Save(a).Error; err != nil {
				return err
			}
		case assignmentFailed:
			failed++
		case assignmentSucceeded:
			succeeded++
		}
	}
	total := failed + succeeded
	if total == 0 {
		return s.pauseRolloutLocked(ro, fmt.Sprintf("wave %d dispatched no agents", ro.CurrentWave), now)
	}
	failPct := failed * 100 / total
	if failPct > ro.MaxFailurePercent {
		reason := fmt.Sprintf("wave %d failed threshold: %d/%d agents did not confirm (%d%% > %d%%)", ro.CurrentWave, failed, total, failPct, ro.MaxFailurePercent)
		if ro.AutoRollback && ro.RollbackReleaseID != nil && *ro.RollbackReleaseID != 0 {
			return s.rollbackRolloutLocked(ro, "automatic rollback: "+reason, "system", now)
		}
		return s.pauseRolloutLocked(ro, reason, now)
	}
	// Wave passed: dispatch the next queued wave, or finish.
	next := ro.CurrentWave + 1
	var queuedNext int64
	if err := s.db.Model(&db.AgentRolloutAssignment{}).Where("rollout_id = ? AND wave = ? AND status = ?", ro.ID, next, assignmentQueued).Count(&queuedNext).Error; err != nil {
		return err
	}
	if queuedNext > 0 {
		if err := s.dispatchRolloutWaveLocked(ro, &release, next, now); err != nil {
			return s.pauseRolloutLocked(ro, fmt.Sprintf("dispatching wave %d failed: %v", next, err), now)
		}
		ro.Reason = fmt.Sprintf("wave %d passed (%d/%d confirmed); wave %d dispatched", ro.CurrentWave, succeeded, total, next)
		return s.db.Save(ro).Error
	}
	ro.Status = rolloutStatusCompleted
	ro.CompletedAt = &now
	ro.Reason = fmt.Sprintf("all waves passed (final wave %d: %d/%d confirmed)", ro.CurrentWave, succeeded, total)
	return s.db.Save(ro).Error
}

func (s *Server) pauseRolloutLocked(ro *db.AgentRollout, reason string, now time.Time) error {
	ro.Status = rolloutStatusPaused
	ro.Reason = reason
	ro.UpdatedAt = now
	slog.Warn("Rollout paused", "rollout_id", ro.ID, "reason", reason)
	return s.db.Save(ro).Error
}

// agentVersionOf returns the version an agent last reported ("" when the
// agent or the column is unavailable).
func agentVersionOf(s *Server, agentID string) string {
	var a db.Implant
	if err := s.db.Select("id, version").First(&a, "id = ?", agentID).Error; err != nil {
		return ""
	}
	return strings.TrimSpace(a.Version)
}

// dispatchRolloutWaveLocked queues one signed self_update task per queued
// assignment of the given wave. Failed creations are recorded as failed
// assignments instead of aborting the whole wave.
func (s *Server) dispatchRolloutWaveLocked(ro *db.AgentRollout, release *db.AgentRelease, wave int, now time.Time) error {
	envelope, err := rolloutEnvelope(release)
	if err != nil {
		return err
	}
	if release.Signature != "" {
		if err := s.db.Model(&db.AgentRelease{}).Where("id = ?", release.ID).Update("signature", release.Signature).Error; err != nil {
			slog.Warn("rollout: persist release signature failed", "release_id", release.ID, "err", err)
		}
	}
	var asg []db.AgentRolloutAssignment
	if err := s.db.Where("rollout_id = ? AND wave = ? AND status = ?", ro.ID, wave, assignmentQueued).Order("id asc").Find(&asg).Error; err != nil {
		return err
	}
	dispatched, failed := 0, 0
	for i := range asg {
		a := &asg[i]
		key := fmt.Sprintf("rollout-%d-%s-w%d", ro.ID, a.AgentID, wave)
		if len(key) > 64 {
			key = key[:64]
		}
		task, terr := s.createTask(a.AgentID, "self_update", envelope, "", "", "", 0, 0,
			withSystemTaskMetadata("pending", ro.CreatedBy), WithIdempotencyKey(key))
		if terr != nil {
			failed++
			a.Status = assignmentFailed
			detail := terr.Error()
			if len(detail) > 500 {
				detail = detail[:500]
			}
			a.Detail = detail
			finished := now
			a.FinishedAt = &finished
		} else {
			dispatched++
			a.Status = assignmentDispatched
			id := task.ID
			a.TaskID = &id
			a.DispatchedAt = &now
		}
		if err := s.db.Save(a).Error; err != nil {
			return err
		}
		if task != nil {
			s.broadcastTaskUpdate(a.AgentID, *task)
		}
	}
	started := now
	ro.CurrentWave = wave
	ro.WaveStartedAt = &started
	ro.UpdatedAt = now
	if err := s.db.Save(ro).Error; err != nil {
		return err
	}
	s.logRolloutEvent(ro, "rollout_dispatch", fmt.Sprintf("rollout=%d wave=%d release=%d dispatched=%d failed=%d", ro.ID, wave, release.ID, dispatched, failed))
	return nil
}

// rollbackRolloutLocked sends the pinned rollback release to every agent that
// was dispatched or reported success in this rollout, marks remaining queued
// assignments skipped and closes the rollout as rolled_back.
func (s *Server) rollbackRolloutLocked(ro *db.AgentRollout, reason, actor string, now time.Time) error {
	if ro.RollbackReleaseID == nil || *ro.RollbackReleaseID == 0 {
		return errors.New("no rollback release is configured for this rollout")
	}
	var rb db.AgentRelease
	if err := s.db.First(&rb, *ro.RollbackReleaseID).Error; err != nil {
		return fmt.Errorf("rollback release %d unavailable: %w", *ro.RollbackReleaseID, err)
	}
	if rb.Revoked {
		return fmt.Errorf("rollback release %d is revoked", rb.ID)
	}
	var asg []db.AgentRolloutAssignment
	if err := s.db.Where("rollout_id = ?", ro.ID).Order("id asc").Find(&asg).Error; err != nil {
		return err
	}
	// Which of this rollout's assignments had their self_update task end in
	// "completed" (staged on disk, possibly replacing the binary)? Only those
	// — plus confirmed successes — could be running the target release. An
	// assignment whose task failed before staging is still on its original
	// agent and must not be downgraded to the rollback release.
	var stagedTaskIDs []uint
	for _, a := range asg {
		if a.TaskID != nil {
			stagedTaskIDs = append(stagedTaskIDs, *a.TaskID)
		}
	}
	staged := map[uint]bool{}
	if len(stagedTaskIDs) > 0 {
		var stagedTasks []db.Task
		if err := s.db.Select("id, status").Where("id IN ?", stagedTaskIDs).Find(&stagedTasks).Error; err != nil {
			return err
		}
		for _, t := range stagedTasks {
			if t.Status == "completed" {
				staged[t.ID] = true
			}
		}
	}
	envelope, err := rolloutEnvelope(&rb)
	if err != nil {
		return err
	}
	if rb.Signature != "" {
		if err := s.db.Model(&db.AgentRelease{}).Where("id = ?", rb.ID).Update("signature", rb.Signature).Error; err != nil {
			slog.Warn("rollout: persist rollback release signature failed", "release_id", rb.ID, "err", err)
		}
	}
	sent, skipped := 0, 0
	for i := range asg {
		a := &asg[i]
		if a.Status == assignmentQueued {
			a.Status = assignmentSkipped
			a.Detail = "rollout rolled back before this wave was dispatched"
			if err := s.db.Save(a).Error; err != nil {
				return err
			}
			skipped++
			continue
		}
		if a.Status != assignmentDispatched && a.Status != assignmentSucceeded && a.Status != assignmentFailed {
			continue
		}
		if a.Status == assignmentFailed && (a.TaskID == nil || !staged[*a.TaskID]) {
			// The upgrade never staged a replacement: leave the agent on the
			// version it still runs instead of downgrading it.
			continue
		}
		// Never roll back an agent twice for the same rollout.
		if a.RollbackTaskID != nil {
			continue
		}
		key := fmt.Sprintf("rollback-%d-%s", ro.ID, a.AgentID)
		if len(key) > 64 {
			key = key[:64]
		}
		task, terr := s.createTask(a.AgentID, "self_update", envelope, "", "", "", 0, 0,
			withSystemTaskMetadata("pending", actor), WithIdempotencyKey(key))
		if terr != nil {
			a.Detail = "rollback dispatch failed: " + terr.Error()
			if err := s.db.Save(a).Error; err != nil {
				return err
			}
			continue
		}
		id := task.ID
		a.RollbackTaskID = &id
		a.Status = assignmentRolledBack
		a.Detail = "rollback to release " + rb.Version + " dispatched"
		if err := s.db.Save(a).Error; err != nil {
			return err
		}
		s.broadcastTaskUpdate(a.AgentID, *task)
		sent++
	}
	ro.Status = rolloutStatusRolledBack
	ro.Reason = fmt.Sprintf("%s (by %s; rollback tasks=%d, skipped=%d)", reason, actor, sent, skipped)
	ro.CompletedAt = &now
	ro.UpdatedAt = now
	if err := s.db.Save(ro).Error; err != nil {
		return err
	}
	s.logRolloutEvent(ro, "rollout_rollback", fmt.Sprintf("rollout=%d rollback_release=%d sent=%d skipped=%d actor=%s", ro.ID, rb.ID, sent, skipped, actor))
	return nil
}

// logRolloutEvent writes a structured audit entry without a gin context
// (scheduler actions have no HTTP request).
func (s *Server) logRolloutEvent(ro *db.AgentRollout, action, details string) {
	if s == nil || ro == nil {
		return
	}
	s.LogAuditRecord(nil, action, "rollout", strconv.FormatUint(uint64(ro.ID), 10), details, true, nil)
}

// ---------------------------------------------------------------------------
// Release HTTP handlers
// ---------------------------------------------------------------------------

// handleRegisterRelease registers a completed build artifact (build_id) or an
// existing hosted payload (payload_id + filename) as a signed agent release.
// The binary is copied into its own durable payload directory so the download
// URL stays valid independently of build-job retention, then hashed, signed
// with the teamserver update key and recorded.
func (s *Server) handleRegisterRelease(c *gin.Context) {
	if !s.requireOperator(c) {
		return
	}
	var req struct {
		BuildID     string `json:"build_id"`
		PayloadID   string `json:"payload_id"`
		Filename    string `json:"filename"`
		Version     string `json:"version"`
		Platform    string `json:"platform"`
		Notes       string `json:"notes"`
		DownloadURL string `json:"download_url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	version := strings.TrimSpace(req.Version)
	if version == "" || !validReleaseVersion(version) {
		respondError(c, http.StatusBadRequest, "version is required and must match [A-Za-z0-9][A-Za-z0-9._+-]{0,63}")
		return
	}
	tenantID := s.currentTenantID(c)

	// Duplicate version in the same tenant is refused unless the previous one
	// was revoked: two binaries claiming one version make cohort tracking lie.
	var dup int64
	if err := s.tenantScope(s.db.Model(&db.AgentRelease{}), c).Where("version = ? AND revoked = ?", version, false).Count(&dup).Error; err != nil {
		handleQueryError(c, err, "check duplicate release version")
		return
	}
	if dup > 0 {
		respondError(c, http.StatusConflict, "a release with this version already exists")
		return
	}

	var data []byte
	platform := strings.ToLower(strings.TrimSpace(req.Platform))
	filename := ""
	buildID := strings.TrimSpace(req.BuildID)
	if buildID != "" {
		s.buildJobsMu.RLock()
		job, ok := s.buildJobs[buildID]
		visible := ok && s.buildJobVisibleTo(c, job)
		var status, output, jobPlatform, jobFormat string
		if visible {
			status, output, jobPlatform, jobFormat = job.Status, job.Output, job.Platform, job.Format
		}
		s.buildJobsMu.RUnlock()
		if !visible {
			respondError(c, http.StatusNotFound, "build not found")
			return
		}
		if status != "completed" {
			respondError(c, http.StatusConflict, "build is not completed yet")
			return
		}
		if platform == "" {
			platform = jobPlatform
		}
		if jobFormat != "exe" && jobFormat != "elf" {
			respondError(c, http.StatusBadRequest, "only exe/elf build artifacts can be released (got "+jobFormat+")")
			return
		}
		clean := filepath.Clean(output)
		raw, err := os.ReadFile(clean)
		if err != nil {
			respondError(c, http.StatusNotFound, "build output is no longer available")
			return
		}
		data = raw
		filename = sanitizeFilename(filepath.Base(clean))
	} else {
		pid := strings.TrimSpace(req.PayloadID)
		fname := strings.TrimSpace(req.Filename)
		if pid == "" || fname == "" {
			respondError(c, http.StatusBadRequest, "build_id or payload_id+filename is required")
			return
		}
		if strings.ContainsAny(pid, "/\\") || strings.Contains(pid, "..") || strings.ContainsAny(fname, "/\\") || strings.Contains(fname, "..") {
			respondError(c, http.StatusBadRequest, "invalid payload reference")
			return
		}
		dir, err := s.hostedPayloadsDir()
		if err != nil {
			respondError(c, http.StatusInternalServerError, "payload storage is not configured")
			return
		}
		raw, err := os.ReadFile(filepath.Join(dir, pid, fname))
		if err != nil {
			respondError(c, http.StatusNotFound, "payload artifact not found")
			return
		}
		data = raw
		filename = sanitizeFilename(fname)
	}
	if len(data) == 0 {
		respondError(c, http.StatusBadRequest, "release binary is empty")
		return
	}
	if len(data) > maxReleaseBinaryBytes {
		respondError(c, http.StatusRequestEntityTooLarge, "release binary exceeds the size limit")
		return
	}
	header := data
	if len(header) > 1<<20 {
		header = data[:1<<20]
	}
	format, arch, cerr := classifyReleaseBinary(platform, header)
	if cerr != nil {
		respondError(c, http.StatusBadRequest, cerr.Error())
		return
	}
	if filename == "" || filename == "download" {
		filename = "agent." + format
	}
	if !strings.HasSuffix(strings.ToLower(filename), "."+format) {
		filename = filename + "." + format
	}

	payloadsDir, err := s.hostedPayloadsDir()
	if err != nil {
		respondError(c, http.StatusInternalServerError, "payload storage is not configured")
		return
	}
	payloadID := util.NewString()
	subDir := filepath.Join(payloadsDir, payloadID)
	if err := os.MkdirAll(subDir, 0750); err != nil {
		respondError(c, http.StatusInternalServerError, "cannot create release payload directory")
		return
	}
	hostPath := filepath.Join(subDir, filename)
	if err := os.WriteFile(hostPath, data, 0600); err != nil {
		_ = os.RemoveAll(subDir)
		respondError(c, http.StatusInternalServerError, "cannot store release payload")
		return
	}
	sum := sha256.Sum256(data)
	shaHex := hex.EncodeToString(sum[:])
	signature, serr := payload.SignUpdateHash(shaHex)
	if serr != nil {
		_ = os.RemoveAll(subDir)
		slog.Error("Release signing failed", "version", version, "err", serr)
		respondError(c, http.StatusInternalServerError, sanitizeError(serr, "release signing"))
		return
	}

	downloadURL := strings.TrimSpace(req.DownloadURL)
	if downloadURL != "" {
		if (!strings.HasPrefix(downloadURL, "http://") && !strings.HasPrefix(downloadURL, "https://")) || strings.ContainsAny(downloadURL, "\r\n\"' ") {
			respondError(c, http.StatusBadRequest, "download_url must be an http(s) URL without quotes or whitespace")
			return
		}
	} else {
		scheme := "http"
		if c.Request.TLS != nil {
			scheme = "https"
		}
		requestHost, ok := sanitizeRequestHost(c.Request.Host)
		if !ok {
			respondError(c, http.StatusBadRequest, "invalid Host header")
			return
		}
		downloadURL = fmt.Sprintf("%s://%s/payloads/%s/%s", scheme, requestHost, payloadID, filename)
		if dedicated, ok := s.payloadHostURL(payloadID, filename); ok {
			downloadURL = dedicated
		}
	}

	rel := db.AgentRelease{
		TenantID:    tenantID,
		Version:     version,
		Platform:    platform,
		Arch:        arch,
		Format:      format,
		SHA256:      shaHex,
		Signature:   signature,
		Size:        int64(len(data)),
		PayloadID:   payloadID,
		Filename:    filename,
		DownloadURL: downloadURL,
		BuildID:     buildID,
		Notes:       strings.TrimSpace(req.Notes),
		CreatedBy:   c.GetString("user"),
		CreatedAt:   time.Now().UTC(),
	}
	if err := s.db.Create(&rel).Error; err != nil {
		_ = os.RemoveAll(subDir)
		handleQueryError(c, err, "create agent release")
		return
	}
	s.LogOperatorAction(c, OperatorAction{Action: "release_register", Resource: "agent_releases", TargetID: strconv.FormatUint(uint64(rel.ID), 10), RiskLevel: "write",
		Details: fmt.Sprintf("version=%s platform=%s arch=%s sha256=%s size=%d", rel.Version, rel.Platform, rel.Arch, rel.SHA256, rel.Size)})
	respond(c, gin.H{"release": rel})
}

// handleListReleases returns releases visible to the caller's tenant.
func (s *Server) handleListReleases(c *gin.Context) {
	if !s.requireOperator(c) {
		return
	}
	var out []db.AgentRelease
	q := s.tenantScope(s.db.Model(&db.AgentRelease{}), c)
	if err := q.Order("created_at desc").Limit(500).Find(&out).Error; err != nil {
		handleQueryError(c, err, "list releases")
		return
	}
	respond(c, gin.H{"releases": out})
}

// handleRevokeRelease marks a release unusable for future dispatch and pauses
// any running rollouts that target it.
func (s *Server) handleRevokeRelease(c *gin.Context) {
	if !s.requireOperator(c) {
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		respondError(c, http.StatusBadRequest, "invalid release id")
		return
	}
	var rel db.AgentRelease
	q := s.tenantScope(s.db.Model(&db.AgentRelease{}), c)
	if err := q.Where("id = ?", id).First(&rel).Error; err != nil {
		respondError(c, http.StatusNotFound, "release not found")
		return
	}
	if rel.Revoked {
		respondError(c, http.StatusConflict, "release already revoked")
		return
	}
	now := time.Now().UTC()
	if err := s.db.Model(&db.AgentRelease{}).Where("id = ?", rel.ID).Updates(map[string]interface{}{"revoked": true, "revoked_by": c.GetString("user"), "revoked_at": now}).Error; err != nil {
		handleQueryError(c, err, "revoke release")
		return
	}
	s.rolloutMu.Lock()
	var running []db.AgentRollout
	if err := s.db.Where("release_id = ? AND status = ?", rel.ID, rolloutStatusRunning).Find(&running).Error; err == nil {
		for i := range running {
			_ = s.pauseRolloutLocked(&running[i], "target release was revoked", now)
		}
	}
	s.rolloutMu.Unlock()
	s.LogOperatorAction(c, OperatorAction{Action: "release_revoke", Resource: "agent_releases", TargetID: strconv.FormatUint(uint64(rel.ID), 10), RiskLevel: "danger", Details: "version=" + rel.Version})
	respond(c, gin.H{"release_id": rel.ID, "revoked": true})
}

// ---------------------------------------------------------------------------
// Rollout HTTP handlers
// ---------------------------------------------------------------------------

func parseUintParam(c *gin.Context, name string) (uint, bool) {
	id, err := strconv.ParseUint(strings.TrimSpace(c.Param(name)), 10, 64)
	if err != nil || id == 0 {
		respondError(c, http.StatusBadRequest, "invalid "+name)
		return 0, false
	}
	return uint(id), true
}

func (s *Server) findReleaseScoped(c *gin.Context, id uint) (db.AgentRelease, bool) {
	var rel db.AgentRelease
	q := s.tenantScope(s.db.Model(&db.AgentRelease{}), c)
	if err := q.Where("id = ?", id).First(&rel).Error; err != nil {
		respondError(c, http.StatusNotFound, "release not found")
		return rel, false
	}
	return rel, true
}

func (s *Server) findRolloutScoped(c *gin.Context, id uint) (db.AgentRollout, bool) {
	var ro db.AgentRollout
	q := s.tenantScope(s.db.Model(&db.AgentRollout{}), c)
	if err := q.Where("id = ?", id).First(&ro).Error; err != nil {
		respondError(c, http.StatusNotFound, "rollout not found")
		return ro, false
	}
	return ro, true
}

// handleCreateRollout validates a cohort upgrade plan, materializes one
// assignment per selected agent, and dispatches wave 1 immediately. Later
// waves are driven by the background scheduler.
func (s *Server) handleCreateRollout(c *gin.Context) {
	if !s.requireOperator(c) {
		return
	}
	var req struct {
		Name               string `json:"name"`
		ReleaseID          uint   `json:"release_id"`
		RollbackReleaseID  *uint  `json:"rollback_release_id"`
		CohortSize         int    `json:"cohort_size"`
		ObservationSeconds int    `json:"observation_seconds"`
		MaxFailurePercent  int    `json:"max_failure_percent"`
		AutoRollback       bool   `json:"auto_rollback"`
		Selector           struct {
			Tags []string `json:"tags"`
			OS   string   `json:"os"`
			Arch string   `json:"arch"`
		} `json:"selector"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.ReleaseID == 0 {
		respondError(c, http.StatusBadRequest, "release_id is required")
		return
	}
	if req.CohortSize <= 0 {
		req.CohortSize = defaultRolloutCohort
	}
	if req.CohortSize > maxRolloutCohort {
		respondError(c, http.StatusBadRequest, fmt.Sprintf("cohort_size must be <= %d", maxRolloutCohort))
		return
	}
	if req.ObservationSeconds <= 0 {
		req.ObservationSeconds = defaultRolloutObserveSec
	}
	if req.ObservationSeconds < minRolloutObserveSec || req.ObservationSeconds > maxRolloutObserveSec {
		respondError(c, http.StatusBadRequest, fmt.Sprintf("observation_seconds must be between %d and %d", minRolloutObserveSec, maxRolloutObserveSec))
		return
	}
	if req.MaxFailurePercent < 0 {
		req.MaxFailurePercent = defaultRolloutMaxFailPct
	}
	if req.MaxFailurePercent > 100 {
		respondError(c, http.StatusBadRequest, "max_failure_percent must be between 0 and 100")
		return
	}
	rel, ok := s.findReleaseScoped(c, req.ReleaseID)
	if !ok {
		return
	}
	if rel.Revoked {
		respondError(c, http.StatusConflict, "release is revoked")
		return
	}
	if _, err := rolloutEnvelope(&rel); err != nil {
		respondError(c, http.StatusConflict, sanitizeError(err, "release signing"))
		return
	}
	var rollbackRel *db.AgentRelease
	if req.RollbackReleaseID != nil && *req.RollbackReleaseID != 0 {
		if *req.RollbackReleaseID == rel.ID {
			respondError(c, http.StatusBadRequest, "rollback_release_id must differ from release_id")
			return
		}
		rb, ok := s.findReleaseScoped(c, *req.RollbackReleaseID)
		if !ok {
			return
		}
		if rb.Revoked {
			respondError(c, http.StatusConflict, "rollback release is revoked")
			return
		}
		if rb.Platform != rel.Platform || rb.Arch != rel.Arch {
			respondError(c, http.StatusBadRequest, fmt.Sprintf("rollback release (%s/%s) must match target platform (%s/%s)", rb.Platform, rb.Arch, rel.Platform, rel.Arch))
			return
		}
		rollbackRel = &rb
	} else if req.AutoRollback {
		respondError(c, http.StatusBadRequest, "auto_rollback requires rollback_release_id")
		return
	}
	tenantID := s.currentTenantID(c)
	name := sanitizeRuntimeModuleName(req.Name)
	if name == "" {
		name = fmt.Sprintf("%s cohort rollout", rel.Version)
	}
	tags := make([]string, 0, len(req.Selector.Tags))
	for _, t := range req.Selector.Tags {
		if t = strings.TrimSpace(t); t != "" {
			tags = append(tags, t)
		}
	}

	// Select candidate agents in the caller's tenant. Soft-deleted rows are
	// excluded by gorm automatically; blocked implants cannot take tasks.
	var agents []db.Implant
	q := s.tenantScope(s.db.Model(&db.Implant{}), c)
	if err := q.Where("blocked = ?", false).Order("id asc").Find(&agents).Error; err != nil {
		handleQueryError(c, err, "select rollout agents")
		return
	}
	var candidates []db.Implant
	var alreadyCurrent []db.Implant
	for _, a := range agents {
		if !rolloutSelectorMatches(a, req.Selector.OS, req.Selector.Arch, tags) {
			continue
		}
		if strings.TrimSpace(a.Version) == rel.Version {
			alreadyCurrent = append(alreadyCurrent, a)
			continue
		}
		candidates = append(candidates, a)
	}
	if len(candidates) == 0 {
		respondError(c, http.StatusConflict, "no eligible agents to upgrade for this selector (agents already on the target version are skipped)")
		return
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].ID < candidates[j].ID })
	ids := make([]string, len(candidates))
	byID := make(map[string]db.Implant, len(candidates))
	for i, a := range candidates {
		ids[i] = a.ID
		byID[a.ID] = a
	}
	waves := splitWaves(ids, req.CohortSize)

	now := time.Now().UTC()
	ro := db.AgentRollout{
		TenantID:           tenantID,
		Name:               name,
		ReleaseID:          rel.ID,
		Status:             rolloutStatusRunning,
		CohortSize:         req.CohortSize,
		ObservationSeconds: req.ObservationSeconds,
		MaxFailurePercent:  req.MaxFailurePercent,
		AutoRollback:       req.AutoRollback,
		SelectorTags:       strings.Join(tags, ","),
		SelectorOS:         strings.TrimSpace(req.Selector.OS),
		SelectorArch:       strings.TrimSpace(req.Selector.Arch),
		CurrentWave:        1,
		CreatedBy:          c.GetString("user"),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if rollbackRel != nil {
		rbID := rollbackRel.ID
		ro.RollbackReleaseID = &rbID
	}
	// Build assignments before opening the transaction (pure work).
	var asg []db.AgentRolloutAssignment
	for _, a := range alreadyCurrent {
		asg = append(asg, db.AgentRolloutAssignment{TenantID: tenantID, AgentID: a.ID, Wave: 0, Status: assignmentSkipped,
			FromVersion: a.Version, TargetVersion: rel.Version, Detail: "already on target version"})
	}
	for waveNo, waveIDs := range waves {
		for _, id := range waveIDs {
			asg = append(asg, db.AgentRolloutAssignment{TenantID: tenantID, AgentID: id, Wave: waveNo + 1, Status: assignmentQueued,
				FromVersion: byID[id].Version, TargetVersion: rel.Version})
		}
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&ro).Error; err != nil {
			return err
		}
		for i := range asg {
			asg[i].RolloutID = ro.ID
		}
		return tx.CreateInBatches(asg, 100).Error
	})
	if err != nil {
		handleQueryError(c, err, "create rollout")
		return
	}

	s.rolloutMu.Lock()
	if derr := s.dispatchRolloutWaveLocked(&ro, &rel, 1, now); derr != nil {
		_ = s.pauseRolloutLocked(&ro, "dispatching wave 1 failed: "+derr.Error(), now)
	}
	s.db.First(&ro, ro.ID)
	s.rolloutMu.Unlock()

	s.LogOperatorAction(c, OperatorAction{Action: "rollout_create", Resource: "rollouts", TargetID: strconv.FormatUint(uint64(ro.ID), 10), RiskLevel: "danger",
		Details: fmt.Sprintf("release=%d cohort=%d waves=%d observation=%ds max_failure=%d%% auto_rollback=%v candidates=%d skipped=%d",
			rel.ID, req.CohortSize, len(waves), req.ObservationSeconds, req.MaxFailurePercent, req.AutoRollback, len(candidates), len(alreadyCurrent))})
	respond(c, gin.H{"rollout": ro, "waves": len(waves), "candidates": len(candidates), "skipped_current": len(alreadyCurrent)})
}

// handleListRollouts lists rollouts for the caller's tenant.
func (s *Server) handleListRollouts(c *gin.Context) {
	if !s.requireOperator(c) {
		return
	}
	var out []db.AgentRollout
	q := s.tenantScope(s.db.Model(&db.AgentRollout{}), c)
	if err := q.Order("created_at desc").Limit(200).Find(&out).Error; err != nil {
		handleQueryError(c, err, "list rollouts")
		return
	}
	respond(c, gin.H{"rollouts": out})
}

// handleGetRollout returns one rollout with per-wave/agent assignments.
func (s *Server) handleGetRollout(c *gin.Context) {
	if !s.requireOperator(c) {
		return
	}
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	ro, ok := s.findRolloutScoped(c, id)
	if !ok {
		return
	}
	var asg []db.AgentRolloutAssignment
	q := s.tenantScope(s.db.Model(&db.AgentRolloutAssignment{}), c)
	if err := q.Where("rollout_id = ?", ro.ID).Order("wave asc, id asc").Find(&asg).Error; err != nil {
		handleQueryError(c, err, "list rollout assignments")
		return
	}
	respond(c, gin.H{"rollout": ro, "assignments": asg})
}

// handlePauseRollout pauses a running rollout without cancelling queued tasks.
func (s *Server) handlePauseRollout(c *gin.Context) {
	if !s.requireOperator(c) {
		return
	}
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	s.rolloutMu.Lock()
	ro, ok := s.findRolloutScoped(c, id)
	if !ok {
		s.rolloutMu.Unlock()
		return
	}
	now := time.Now().UTC()
	var err error
	if ro.Status != rolloutStatusRunning {
		s.rolloutMu.Unlock()
		respondError(c, http.StatusConflict, "only a running rollout can be paused (current status: "+ro.Status+")")
		return
	}
	err = s.pauseRolloutLocked(&ro, "paused by "+c.GetString("user"), now)
	s.rolloutMu.Unlock()
	if err != nil {
		handleQueryError(c, err, "pause rollout")
		return
	}
	s.LogOperatorAction(c, OperatorAction{Action: "rollout_pause", Resource: "rollouts", TargetID: strconv.FormatUint(uint64(ro.ID), 10), RiskLevel: "write", Details: "paused"})
	respond(c, gin.H{"rollout": ro})
}

// handleResumeRollout continues a paused rollout. If its current wave is still
// being observed, a fresh observation window starts; if the wave was already
// evaluated and paused for failures, the operator's resume explicitly accepts
// those failures and the next wave starts.
func (s *Server) handleResumeRollout(c *gin.Context) {
	if !s.requireOperator(c) {
		return
	}
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	now := time.Now().UTC()
	s.rolloutMu.Lock()
	ro, ok := s.findRolloutScoped(c, id)
	if !ok {
		s.rolloutMu.Unlock()
		return
	}
	if ro.Status != rolloutStatusPaused {
		s.rolloutMu.Unlock()
		respondError(c, http.StatusConflict, "only a paused rollout can be resumed (current status: "+ro.Status+")")
		return
	}
	var rel db.AgentRelease
	if err := s.db.First(&rel, ro.ReleaseID).Error; err != nil {
		s.rolloutMu.Unlock()
		respondError(c, http.StatusConflict, "target release no longer exists")
		return
	}
	if rel.Revoked {
		s.rolloutMu.Unlock()
		respondError(c, http.StatusConflict, "target release was revoked; cannot resume")
		return
	}
	var live int64
	_ = s.db.Model(&db.AgentRolloutAssignment{}).Where("rollout_id = ? AND wave = ? AND status IN ?", ro.ID, ro.CurrentWave, []string{assignmentDispatched, assignmentQueued}).Count(&live).Error
	ro.Status = rolloutStatusRunning
	ro.Reason = "resumed by " + c.GetString("user")
	ro.UpdatedAt = now
	var derr error
	if live > 0 {
		started := now
		ro.WaveStartedAt = &started
		derr = s.db.Save(&ro).Error
	} else {
		next := ro.CurrentWave + 1
		var queuedNext int64
		_ = s.db.Model(&db.AgentRolloutAssignment{}).Where("rollout_id = ? AND wave = ? AND status = ?", ro.ID, next, assignmentQueued).Count(&queuedNext).Error
		if queuedNext > 0 {
			derr = s.dispatchRolloutWaveLocked(&ro, &rel, next, now)
			if derr == nil {
				ro.Reason = fmt.Sprintf("resumed by %s; wave %d dispatched", c.GetString("user"), next)
				derr = s.db.Save(&ro).Error
			}
		} else {
			ro.Status = rolloutStatusCompleted
			ro.CompletedAt = &now
			ro.Reason = fmt.Sprintf("resumed by %s; no further waves", c.GetString("user"))
			derr = s.db.Save(&ro).Error
		}
	}
	s.rolloutMu.Unlock()
	if derr != nil {
		handleQueryError(c, derr, "resume rollout")
		return
	}
	s.LogOperatorAction(c, OperatorAction{Action: "rollout_resume", Resource: "rollouts", TargetID: strconv.FormatUint(uint64(ro.ID), 10), RiskLevel: "write", Details: fmt.Sprintf("wave=%d", ro.CurrentWave)})
	respond(c, gin.H{"rollout": ro})
}

// handleCancelRollout stops a running or paused rollout. Tasks already queued
// on agents are left untouched (an operator who wants them stopped can cancel
// them per-agent or roll back).
func (s *Server) handleCancelRollout(c *gin.Context) {
	if !s.requireOperator(c) {
		return
	}
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if _, ok := s.findRolloutScoped(c, id); !ok {
		return
	}
	now := time.Now().UTC()
	s.rolloutMu.Lock()
	ro, ok := s.findRolloutScoped(c, id)
	if !ok {
		s.rolloutMu.Unlock()
		return
	}
	if ro.Status != rolloutStatusRunning && ro.Status != rolloutStatusPaused {
		s.rolloutMu.Unlock()
		respondError(c, http.StatusConflict, "only a running or paused rollout can be cancelled (current status: "+ro.Status+")")
		return
	}
	ro.Status = rolloutStatusCancelled
	ro.Reason = "cancelled by " + c.GetString("user")
	ro.CompletedAt = &now
	ro.UpdatedAt = now
	err := s.db.Save(&ro).Error
	s.rolloutMu.Unlock()
	if err != nil {
		handleQueryError(c, err, "cancel rollout")
		return
	}
	s.LogOperatorAction(c, OperatorAction{Action: "rollout_cancel", Resource: "rollouts", TargetID: strconv.FormatUint(uint64(ro.ID), 10), RiskLevel: "write", Details: "cancelled"})
	respond(c, gin.H{"rollout": ro})
}

// handleRollbackRollout sends the configured rollback release to every agent
// this rollout touched.
func (s *Server) handleRollbackRollout(c *gin.Context) {
	if !s.requireOperator(c) {
		return
	}
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	if _, ok := s.findRolloutScoped(c, id); !ok {
		return
	}
	now := time.Now().UTC()
	s.rolloutMu.Lock()
	ro, ok := s.findRolloutScoped(c, id)
	if !ok {
		s.rolloutMu.Unlock()
		return
	}
	if ro.Status == rolloutStatusRolledBack {
		s.rolloutMu.Unlock()
		respondError(c, http.StatusConflict, "rollout cannot be rolled back in status "+ro.Status)
		return
	}
	err := s.rollbackRolloutLocked(&ro, "manual rollback", c.GetString("user"), now)
	s.rolloutMu.Unlock()
	if err != nil {
		respondError(c, http.StatusConflict, sanitizeError(err, "rollout rollback"))
		return
	}
	s.LogOperatorAction(c, OperatorAction{Action: "rollout_rollback", Resource: "rollouts", TargetID: strconv.FormatUint(uint64(ro.ID), 10), RiskLevel: "danger", Details: ro.Reason})
	respond(c, gin.H{"rollout": ro})
}
