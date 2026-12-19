package model

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Run statuses.
const (
	RunQueued    = "queued"
	RunRunning   = "running"
	RunCompleted = "completed"
	RunFailed    = "failed"
	RunCancelled = "cancelled"
)

// Run is one execution of an agent template over a session (spec 10).
type Run struct {
	ID         uuid.UUID  `json:"id"`
	UserID     uuid.UUID  `json:"user_id"`
	SessionID  uuid.UUID  `json:"session_id"`
	ScheduleID *uuid.UUID `json:"schedule_id,omitempty"`
	Kind       string     `json:"kind"`
	Status     string     `json:"status"`
	Input      string     `json:"input"`
	Error      string     `json:"error"`
	ArtifactID *uuid.UUID `json:"artifact_id,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	Steps      []RunStep  `json:"steps,omitempty"`
}

// Terminal reports whether the run can no longer change.
func (r *Run) Terminal() bool {
	return r.Status == RunCompleted || r.Status == RunFailed || r.Status == RunCancelled
}

// RunStep is one recorded agent event, replayable in order.
type RunStep struct {
	Seq       int               `json:"seq"`
	Kind      string            `json:"kind"`
	Name      string            `json:"name"`
	Content   string            `json:"content"`
	Metadata  map[string]string `json:"metadata"`
	CreatedAt time.Time         `json:"created_at"`
}

// Artifact is a saved report or digest with the sources it cites.
type Artifact struct {
	ID        uuid.UUID       `json:"id"`
	RunID     *uuid.UUID      `json:"run_id,omitempty"`
	SessionID uuid.UUID       `json:"session_id"`
	UserID    uuid.UUID       `json:"user_id"`
	Kind      string          `json:"kind"`
	Title     string          `json:"title"`
	Content   string          `json:"content,omitempty"`
	Sources   json.RawMessage `json:"sources,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
}

// Schedule re-runs an agent template on a cron expression.
type Schedule struct {
	ID                  uuid.UUID  `json:"id"`
	UserID              uuid.UUID  `json:"user_id"`
	SessionID           uuid.UUID  `json:"session_id"`
	Kind                string     `json:"kind"`
	Input               string     `json:"input"`
	Cron                string     `json:"cron"`
	Timezone            string     `json:"timezone"`
	Enabled             bool       `json:"enabled"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
	NextRunAt           *time.Time `json:"next_run_at,omitempty"`
	LastRunAt           *time.Time `json:"last_run_at,omitempty"`
	LastStatus          string     `json:"last_status"`
	CreatedAt           time.Time  `json:"created_at"`
}

type CreateRunRequest struct {
	SessionID uuid.UUID `json:"session_id" validate:"required"`
	Kind      string    `json:"kind" validate:"omitempty,oneof=research digest"`
	Input     string    `json:"input" validate:"required,max=2000"`
}

type CreateScheduleRequest struct {
	SessionID uuid.UUID `json:"session_id" validate:"required"`
	Kind      string    `json:"kind" validate:"omitempty,oneof=research digest"`
	Input     string    `json:"input" validate:"required,max=2000"`
	Cron      string    `json:"cron" validate:"required,max=100"`
	Timezone  string    `json:"timezone" validate:"omitempty,max=64"`
}

type UpdateScheduleRequest struct {
	Enabled  *bool   `json:"enabled,omitempty"`
	Cron     *string `json:"cron,omitempty" validate:"omitempty,max=100"`
	Timezone *string `json:"timezone,omitempty" validate:"omitempty,max=64"`
	Input    *string `json:"input,omitempty" validate:"omitempty,max=2000"`
}
