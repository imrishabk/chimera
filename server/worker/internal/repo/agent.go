package repo

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	appErrs "github.com/imrishabk/chimera/server/worker/internal/errors"
	"github.com/imrishabk/chimera/server/worker/internal/model"
)

// AgentRepository persists runs, run steps, artifacts and schedules (spec 10).
type AgentRepository interface {
	CreateRun(ctx context.Context, run *model.Run) (*model.Run, error)
	GetRun(ctx context.Context, id uuid.UUID) (*model.Run, error)
	ListRuns(ctx context.Context, userID uuid.UUID, sessionID *uuid.UUID, limit, offset int) ([]model.Run, error)
	MarkRunRunning(ctx context.Context, id uuid.UUID) error
	FinishRun(ctx context.Context, id uuid.UUID, status, errMsg string, artifactID *uuid.UUID) error
	// FailInterruptedRuns marks runs left queued/running by a previous
	// process as failed, so state is honest after a restart.
	FailInterruptedRuns(ctx context.Context) (int64, error)
	AppendStep(ctx context.Context, runID uuid.UUID, step model.RunStep) error
	ListSteps(ctx context.Context, runID uuid.UUID, afterSeq int) ([]model.RunStep, error)

	CreateArtifact(ctx context.Context, a *model.Artifact) (*model.Artifact, error)
	GetArtifact(ctx context.Context, id uuid.UUID) (*model.Artifact, error)
	ListArtifacts(ctx context.Context, userID uuid.UUID, sessionID *uuid.UUID, limit, offset int) ([]model.Artifact, error)
	DeleteArtifact(ctx context.Context, id uuid.UUID) error

	CreateSchedule(ctx context.Context, s *model.Schedule) (*model.Schedule, error)
	GetSchedule(ctx context.Context, id uuid.UUID) (*model.Schedule, error)
	ListSchedules(ctx context.Context, userID uuid.UUID, limit, offset int) ([]model.Schedule, error)
	SaveSchedule(ctx context.Context, s *model.Schedule) (*model.Schedule, error)
	DeleteSchedule(ctx context.Context, id uuid.UUID) error
	// ClaimDueSchedules returns enabled schedules whose next_run_at has
	// passed and advances next_run_at atomically (via next) so each firing
	// is claimed once even if several workers poll.
	ClaimDueSchedules(ctx context.Context, now time.Time, limit int, next func(*model.Schedule) *time.Time) ([]model.Schedule, error)
	RecordScheduleResult(ctx context.Context, id uuid.UUID, status string, failed bool, disableAfter int) error
}

type agentRepository struct {
	pool *pgxpool.Pool
}

func NewAgentRepository(p *pgxpool.Pool) AgentRepository {
	return &agentRepository{pool: p}
}

func dbErr(op string, err error) error {
	return &appErrs.DatabaseError{Operation: op, Err: err}
}

// --- runs ------------------------------------------------------------------

const runColumns = `id, user_id, session_id, schedule_id, kind, status, input, error, artifact_id, started_at, finished_at, created_at`

func scanRun(row pgx.Row) (*model.Run, error) {
	var r model.Run
	if err := row.Scan(&r.ID, &r.UserID, &r.SessionID, &r.ScheduleID, &r.Kind, &r.Status, &r.Input,
		&r.Error, &r.ArtifactID, &r.StartedAt, &r.FinishedAt, &r.CreatedAt); err != nil {
		return nil, err
	}
	return &r, nil
}

func (r *agentRepository) CreateRun(ctx context.Context, run *model.Run) (*model.Run, error) {
	q := `INSERT INTO runs (user_id, session_id, schedule_id, kind, status, input)
	VALUES ($1, $2, $3, $4, $5, $6) RETURNING ` + runColumns
	out, err := scanRun(r.pool.QueryRow(ctx, q, run.UserID, run.SessionID, run.ScheduleID, run.Kind, run.Status, run.Input))
	if err != nil {
		return nil, dbErr("CreateRun", err)
	}
	return out, nil
}

func (r *agentRepository) GetRun(ctx context.Context, id uuid.UUID) (*model.Run, error) {
	out, err := scanRun(r.pool.QueryRow(ctx, `SELECT `+runColumns+` FROM runs WHERE id = $1`, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, appErrs.ErrRunNotFound
		}
		return nil, dbErr("GetRun", err)
	}
	return out, nil
}

func (r *agentRepository) ListRuns(ctx context.Context, userID uuid.UUID, sessionID *uuid.UUID, limit, offset int) ([]model.Run, error) {
	q := `SELECT ` + runColumns + ` FROM runs WHERE user_id = $1 AND ($2::uuid IS NULL OR session_id = $2)
	ORDER BY created_at DESC LIMIT $3 OFFSET $4`
	rows, err := r.pool.Query(ctx, q, userID, sessionID, limit, offset)
	if err != nil {
		return nil, dbErr("ListRuns", err)
	}
	defer rows.Close()
	out := []model.Run{}
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, dbErr("ListRuns", err)
		}
		out = append(out, *run)
	}
	return out, rows.Err()
}

func (r *agentRepository) MarkRunRunning(ctx context.Context, id uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `UPDATE runs SET status = 'running', started_at = NOW() WHERE id = $1 AND status = 'queued'`, id)
	if err != nil {
		return dbErr("MarkRunRunning", err)
	}
	return nil
}

func (r *agentRepository) FinishRun(ctx context.Context, id uuid.UUID, status, errMsg string, artifactID *uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `UPDATE runs SET status = $2, error = $3, artifact_id = COALESCE($4, artifact_id), finished_at = NOW()
	WHERE id = $1 AND status IN ('queued', 'running')`, id, status, errMsg, artifactID)
	if err != nil {
		return dbErr("FinishRun", err)
	}
	return nil
}

func (r *agentRepository) FailInterruptedRuns(ctx context.Context) (int64, error) {
	tag, err := r.pool.Exec(ctx, `UPDATE runs SET status = 'failed', error = 'interrupted by a worker restart; start the run again', finished_at = NOW()
	WHERE status IN ('queued', 'running')`)
	if err != nil {
		return 0, dbErr("FailInterruptedRuns", err)
	}
	return tag.RowsAffected(), nil
}

func (r *agentRepository) AppendStep(ctx context.Context, runID uuid.UUID, step model.RunStep) error {
	meta, err := json.Marshal(step.Metadata)
	if err != nil {
		meta = []byte("{}")
	}
	_, err = r.pool.Exec(ctx, `INSERT INTO run_steps (run_id, seq, kind, name, content, metadata)
	VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (run_id, seq) DO NOTHING`,
		runID, step.Seq, step.Kind, step.Name, step.Content, meta)
	if err != nil {
		return dbErr("AppendStep", err)
	}
	return nil
}

func (r *agentRepository) ListSteps(ctx context.Context, runID uuid.UUID, afterSeq int) ([]model.RunStep, error) {
	rows, err := r.pool.Query(ctx, `SELECT seq, kind, name, content, metadata, created_at FROM run_steps
	WHERE run_id = $1 AND seq > $2 ORDER BY seq`, runID, afterSeq)
	if err != nil {
		return nil, dbErr("ListSteps", err)
	}
	defer rows.Close()
	out := []model.RunStep{}
	for rows.Next() {
		var s model.RunStep
		var meta []byte
		if err := rows.Scan(&s.Seq, &s.Kind, &s.Name, &s.Content, &meta, &s.CreatedAt); err != nil {
			return nil, dbErr("ListSteps", err)
		}
		_ = json.Unmarshal(meta, &s.Metadata)
		if s.Metadata == nil {
			s.Metadata = map[string]string{}
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// --- artifacts ---------------------------------------------------------------

func (r *agentRepository) CreateArtifact(ctx context.Context, a *model.Artifact) (*model.Artifact, error) {
	sources := a.Sources
	if len(sources) == 0 || !json.Valid(sources) {
		sources = json.RawMessage("[]")
	}
	q := `INSERT INTO artifacts (run_id, session_id, user_id, kind, title, content, sources)
	VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id, created_at`
	out := *a
	out.Sources = sources
	if err := r.pool.QueryRow(ctx, q, a.RunID, a.SessionID, a.UserID, a.Kind, a.Title, a.Content, []byte(sources)).
		Scan(&out.ID, &out.CreatedAt); err != nil {
		return nil, dbErr("CreateArtifact", err)
	}
	return &out, nil
}

func (r *agentRepository) GetArtifact(ctx context.Context, id uuid.UUID) (*model.Artifact, error) {
	var a model.Artifact
	var sources []byte
	err := r.pool.QueryRow(ctx, `SELECT id, run_id, session_id, user_id, kind, title, content, sources, created_at
	FROM artifacts WHERE id = $1`, id).Scan(&a.ID, &a.RunID, &a.SessionID, &a.UserID, &a.Kind, &a.Title, &a.Content, &sources, &a.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, appErrs.ErrArtifactNotFound
		}
		return nil, dbErr("GetArtifact", err)
	}
	a.Sources = sources
	return &a, nil
}

// ListArtifacts returns summaries (no content or sources) newest first.
func (r *agentRepository) ListArtifacts(ctx context.Context, userID uuid.UUID, sessionID *uuid.UUID, limit, offset int) ([]model.Artifact, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, run_id, session_id, user_id, kind, title, created_at FROM artifacts
	WHERE user_id = $1 AND ($2::uuid IS NULL OR session_id = $2) ORDER BY created_at DESC LIMIT $3 OFFSET $4`,
		userID, sessionID, limit, offset)
	if err != nil {
		return nil, dbErr("ListArtifacts", err)
	}
	defer rows.Close()
	out := []model.Artifact{}
	for rows.Next() {
		var a model.Artifact
		if err := rows.Scan(&a.ID, &a.RunID, &a.SessionID, &a.UserID, &a.Kind, &a.Title, &a.CreatedAt); err != nil {
			return nil, dbErr("ListArtifacts", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *agentRepository) DeleteArtifact(ctx context.Context, id uuid.UUID) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM artifacts WHERE id = $1`, id); err != nil {
		return dbErr("DeleteArtifact", err)
	}
	return nil
}

// --- schedules ---------------------------------------------------------------

const scheduleColumns = `id, user_id, session_id, kind, input, cron, timezone, enabled, consecutive_failures, next_run_at, last_run_at, last_status, created_at`

func scanSchedule(row pgx.Row) (*model.Schedule, error) {
	var s model.Schedule
	if err := row.Scan(&s.ID, &s.UserID, &s.SessionID, &s.Kind, &s.Input, &s.Cron, &s.Timezone, &s.Enabled,
		&s.ConsecutiveFailures, &s.NextRunAt, &s.LastRunAt, &s.LastStatus, &s.CreatedAt); err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *agentRepository) CreateSchedule(ctx context.Context, s *model.Schedule) (*model.Schedule, error) {
	q := `INSERT INTO schedules (user_id, session_id, kind, input, cron, timezone, enabled, next_run_at)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING ` + scheduleColumns
	out, err := scanSchedule(r.pool.QueryRow(ctx, q, s.UserID, s.SessionID, s.Kind, s.Input, s.Cron, s.Timezone, s.Enabled, s.NextRunAt))
	if err != nil {
		return nil, dbErr("CreateSchedule", err)
	}
	return out, nil
}

func (r *agentRepository) GetSchedule(ctx context.Context, id uuid.UUID) (*model.Schedule, error) {
	out, err := scanSchedule(r.pool.QueryRow(ctx, `SELECT `+scheduleColumns+` FROM schedules WHERE id = $1`, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, appErrs.ErrScheduleNotFound
		}
		return nil, dbErr("GetSchedule", err)
	}
	return out, nil
}

func (r *agentRepository) ListSchedules(ctx context.Context, userID uuid.UUID, limit, offset int) ([]model.Schedule, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+scheduleColumns+` FROM schedules WHERE user_id = $1
	ORDER BY created_at DESC LIMIT $2 OFFSET $3`, userID, limit, offset)
	if err != nil {
		return nil, dbErr("ListSchedules", err)
	}
	defer rows.Close()
	out := []model.Schedule{}
	for rows.Next() {
		s, err := scanSchedule(rows)
		if err != nil {
			return nil, dbErr("ListSchedules", err)
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

func (r *agentRepository) SaveSchedule(ctx context.Context, s *model.Schedule) (*model.Schedule, error) {
	q := `UPDATE schedules SET input = $2, cron = $3, timezone = $4, enabled = $5, next_run_at = $6,
	consecutive_failures = $7 WHERE id = $1 RETURNING ` + scheduleColumns
	out, err := scanSchedule(r.pool.QueryRow(ctx, q, s.ID, s.Input, s.Cron, s.Timezone, s.Enabled, s.NextRunAt, s.ConsecutiveFailures))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, appErrs.ErrScheduleNotFound
		}
		return nil, dbErr("SaveSchedule", err)
	}
	return out, nil
}

func (r *agentRepository) DeleteSchedule(ctx context.Context, id uuid.UUID) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM schedules WHERE id = $1`, id); err != nil {
		return dbErr("DeleteSchedule", err)
	}
	return nil
}

func (r *agentRepository) ClaimDueSchedules(ctx context.Context, now time.Time, limit int, next func(*model.Schedule) *time.Time) ([]model.Schedule, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, dbErr("ClaimDueSchedules", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	// SKIP LOCKED: concurrent pollers never claim the same firing.
	rows, err := tx.Query(ctx, `SELECT `+scheduleColumns+` FROM schedules
	WHERE enabled AND next_run_at IS NOT NULL AND next_run_at <= $1
	ORDER BY next_run_at LIMIT $2 FOR UPDATE SKIP LOCKED`, now, limit)
	if err != nil {
		return nil, dbErr("ClaimDueSchedules", err)
	}
	due := []model.Schedule{}
	for rows.Next() {
		s, err := scanSchedule(rows)
		if err != nil {
			rows.Close()
			return nil, dbErr("ClaimDueSchedules", err)
		}
		due = append(due, *s)
	}
	rows.Close()
	for i := range due {
		nextAt := next(&due[i])
		if _, err := tx.Exec(ctx, `UPDATE schedules SET next_run_at = $2, last_run_at = $3 WHERE id = $1`,
			due[i].ID, nextAt, now); err != nil {
			return nil, dbErr("ClaimDueSchedules", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, dbErr("ClaimDueSchedules", err)
	}
	return due, nil
}

func (r *agentRepository) RecordScheduleResult(ctx context.Context, id uuid.UUID, status string, failed bool, disableAfter int) error {
	q := `UPDATE schedules SET last_status = $2,
	consecutive_failures = CASE WHEN $3 THEN consecutive_failures + 1 ELSE 0 END,
	enabled = CASE WHEN $3 AND consecutive_failures + 1 >= $4 THEN false ELSE enabled END
	WHERE id = $1`
	if _, err := r.pool.Exec(ctx, q, id, status, failed, disableAfter); err != nil {
		return dbErr("RecordScheduleResult", err)
	}
	return nil
}
