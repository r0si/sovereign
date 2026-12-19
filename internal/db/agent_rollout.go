package db

import "time"

// AgentRelease is one signed agent binary the fleet may upgrade to through a
// rollout. The binary itself is stored on disk under <data_dir>/payloads and
// served by the public payload route; this row is the authorization record:
// signature is the ed25519 signature over the raw SHA-256 digest (the exact
// value the implant verifies against its build-time pinned key).
type AgentRelease struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	TenantID    uint       `gorm:"index" json:"tenant_id"`
	Version     string     `gorm:"size:64;index" json:"version"`
	Platform    string     `gorm:"size:32" json:"platform"` // windows, linux
	Arch        string     `gorm:"size:32" json:"arch"`     // amd64, arm64, ...
	Format      string     `gorm:"size:16" json:"format"`   // exe, elf
	SHA256      string     `gorm:"size:64;index" json:"sha256"`
	Signature   string     `gorm:"type:text" json:"signature"`
	Size        int64      `json:"size"`
	PayloadID   string     `gorm:"size:64;index" json:"payload_id"`
	Filename    string     `gorm:"size:255" json:"filename"`
	DownloadURL string     `gorm:"size:1024" json:"download_url"`
	BuildID     string     `gorm:"size:64" json:"build_id,omitempty"`
	Notes       string     `gorm:"type:text" json:"notes,omitempty"`
	Revoked     bool       `gorm:"default:false" json:"revoked"`
	RevokedBy   string     `gorm:"size:100" json:"revoked_by,omitempty"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	CreatedBy   string     `gorm:"size:100" json:"created_by"`
	CreatedAt   time.Time  `gorm:"index" json:"created_at"`
}

// AgentRollout is a phased, cohort-by-cohort fleet upgrade. Each wave is
// dispatched, observed for ObservationSeconds, evaluated, and only then
// followed by the next wave. A wave whose failure percentage exceeds
// MaxFailurePercent pauses the rollout (or auto-rolls back to the pinned
// RollbackReleaseID when AutoRollback is set).
type AgentRollout struct {
	ID                 uint       `gorm:"primaryKey" json:"id"`
	TenantID           uint       `gorm:"index" json:"tenant_id"`
	Name               string     `gorm:"size:160" json:"name"`
	ReleaseID          uint       `gorm:"index" json:"release_id"`
	RollbackReleaseID  *uint      `json:"rollback_release_id,omitempty"`
	Status             string     `gorm:"size:24;index" json:"status"` // running, paused, completed, failed, cancelled, rolled_back
	CohortSize         int        `json:"cohort_size"`
	ObservationSeconds int        `json:"observation_seconds"`
	MaxFailurePercent  int        `json:"max_failure_percent"`
	AutoRollback       bool       `json:"auto_rollback"`
	SelectorTags       string     `gorm:"size:255" json:"selector_tags,omitempty"`
	SelectorOS         string     `gorm:"size:32" json:"selector_os,omitempty"`
	SelectorArch       string     `gorm:"size:32" json:"selector_arch,omitempty"`
	CurrentWave        int        `json:"current_wave"`
	WaveStartedAt      *time.Time `json:"wave_started_at,omitempty"`
	Reason             string     `gorm:"type:text" json:"reason,omitempty"`
	CreatedBy          string     `gorm:"size:100" json:"created_by"`
	CreatedAt          time.Time  `gorm:"index" json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	CompletedAt        *time.Time `json:"completed_at,omitempty"`
}

// AgentRolloutAssignment is one agent's membership in one rollout. Status
// values: queued, dispatched, succeeded, failed, rolled_back, skipped.
type AgentRolloutAssignment struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	TenantID       uint       `gorm:"index" json:"tenant_id"`
	RolloutID      uint       `gorm:"index:idx_rollout_agent,priority:1" json:"rollout_id"`
	AgentID        string     `gorm:"size:64;index:idx_rollout_agent,priority:2" json:"agent_id"`
	Wave           int        `gorm:"index" json:"wave"`
	Status         string     `gorm:"size:24;index" json:"status"`
	TaskID         *uint      `json:"task_id,omitempty"`
	RollbackTaskID *uint      `json:"rollback_task_id,omitempty"`
	FromVersion    string     `gorm:"size:64" json:"from_version,omitempty"`
	TargetVersion  string     `gorm:"size:64" json:"target_version"`
	DispatchedAt   *time.Time `json:"dispatched_at,omitempty"`
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
	Detail         string     `gorm:"type:text" json:"detail,omitempty"`
}
