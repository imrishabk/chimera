package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	"charm.land/log/v2"
	"github.com/google/uuid"
	"github.com/robfig/cron/v3"

	appErrs "github.com/imrishabk/chimera/server/worker/internal/errors"
	aicorepb "github.com/imrishabk/chimera/server/worker/internal/grpc"
	"github.com/imrishabk/chimera/server/worker/internal/model"
	"github.com/imrishabk/chimera/server/worker/internal/repo"
)

// AgentClient is the slice of the AI Core client the run pool needs.
type AgentClient interface {
	RunAgentStream(ctx context.Context, req *aicorepb.RunAgentRequest) (aicorepb.AIService_RunAgentStreamClient, error)
}

// SessionOwnerChecker enforces session ownership (spec 01).
type SessionOwnerChecker interface {
	AssertSessionOwner(c context.Context, userID, sessionID uuid.UUID) error
}

// AgentService runs research/digest agents and manages their schedules
// (spec 10). Runs execute in a bounded in-process pool; state lives in
// Postgres so it survives restarts.
type AgentService interface {
	StartRun(ctx context.Context, userID uuid.UUID, req *model.CreateRunRequest) (*model.Run, error)
	GetRun(ctx context.Context, userID, runID uuid.UUID) (*model.Run, error)
	ListRuns(ctx context.Context, userID uuid.UUID, sessionID *uuid.UUID, limit, offset int) ([]model.Run, error)
	CancelRun(ctx context.Context, userID, runID uuid.UUID) (*model.Run, error)
	StepsAfter(ctx context.Context, runID uuid.UUID, afterSeq int) ([]model.RunStep, error)

	GetArtifact(ctx context.Context, userID, id uuid.UUID) (*model.Artifact, error)
	ListArtifacts(ctx context.Context, userID uuid.UUID, sessionID *uuid.UUID, limit, offset int) ([]model.Artifact, error)
	DeleteArtifact(ctx context.Context, userID, id uuid.UUID) error

	CreateSchedule(ctx context.Context, userID uuid.UUID, req *model.CreateScheduleRequest) (*model.Schedule, error)
	ListSchedules(ctx context.Context, userID uuid.UUID, limit, offset int) ([]model.Schedule, error)
	UpdateSchedule(ctx context.Context, userID, id uuid.UUID, req *model.UpdateScheduleRequest) (*model.Schedule, error)
	DeleteSchedule(ctx context.Context, userID, id uuid.UUID) error

	// RunScheduler polls for due schedules until ctx is cancelled.
	RunScheduler(ctx context.Context, interval time.Duration)
	// RecoverInterrupted marks runs orphaned by a previous process as failed.
	RecoverInterrupted(ctx context.Context)
}

const (
	maxConcurrentRuns        = 2
	runTimeout               = 10 * time.Minute
	minScheduleInterval      = 15 * time.Minute
	disableScheduleAfter     = 3
	missedScheduleGrace      = time.Hour
	scheduleClaimBatch       = 10
	defaultAgentKind         = "research"
	scheduledRunDefaultKind  = "digest"
	maxScheduleNextLookahead = 4
)

var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

type agentService struct {
	repo   repo.AgentRepository
	owners SessionOwnerChecker
	client AgentClient

	slots   chan struct{}
	mu      sync.Mutex
	cancels map[uuid.UUID]context.CancelFunc
	wg      sync.WaitGroup
	now     func() time.Time
}

func NewAgentService(r repo.AgentRepository, owners SessionOwnerChecker, client AgentClient) AgentService {
	return &agentService{
		repo:    r,
		owners:  owners,
		client:  client,
		slots:   make(chan struct{}, maxConcurrentRuns),
		cancels: map[uuid.UUID]context.CancelFunc{},
		now:     time.Now,
	}
}

// --- runs ------------------------------------------------------------------

func (s *agentService) StartRun(ctx context.Context, userID uuid.UUID, req *model.CreateRunRequest) (*model.Run, error) {
	if err := s.owners.AssertSessionOwner(ctx, userID, req.SessionID); err != nil {
		return nil, err
	}
	kind := req.Kind
	if kind == "" {
		kind = defaultAgentKind
	}
	return s.start(ctx, &model.Run{UserID: userID, SessionID: req.SessionID, Kind: kind, Input: strings.TrimSpace(req.Input)})
}

func (s *agentService) start(ctx context.Context, run *model.Run) (*model.Run, error) {
	if s.client == nil {
		return nil, appErrs.ErrAgentsDisabled
	}
	select {
	case s.slots <- struct{}{}:
	default:
		return nil, appErrs.ErrRunQueueFull
	}
	run.Status = model.RunQueued
	created, err := s.repo.CreateRun(ctx, run)
	if err != nil {
		<-s.slots
		return nil, err
	}
	runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), runTimeout)
	s.mu.Lock()
	s.cancels[created.ID] = cancel
	s.mu.Unlock()
	s.wg.Add(1)
	go s.execute(runCtx, cancel, *created)
	return created, nil
}

func (s *agentService) execute(ctx context.Context, cancel context.CancelFunc, run model.Run) {
	defer s.wg.Done()
	defer func() { <-s.slots }()
	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.cancels, run.ID)
		s.mu.Unlock()
	}()
	// Bookkeeping must succeed even after the run context is cancelled.
	bg := context.WithoutCancel(ctx)

	status, errMsg, artifactID := s.drive(ctx, run)
	if errors.Is(ctx.Err(), context.Canceled) && status != model.RunCompleted {
		status, errMsg = model.RunCancelled, "cancelled"
	} else if errors.Is(ctx.Err(), context.DeadlineExceeded) && status != model.RunCompleted {
		status, errMsg = model.RunFailed, "stopped after the run time limit"
	}
	if err := s.repo.FinishRun(bg, run.ID, status, errMsg, artifactID); err != nil {
		log.Error("agent: finish run failed", "run_id", run.ID.String(), "error", err)
	}
	if run.ScheduleID != nil {
		if err := s.repo.RecordScheduleResult(bg, *run.ScheduleID, status, status != model.RunCompleted, disableScheduleAfter); err != nil {
			log.Error("agent: record schedule result failed", "schedule_id", run.ScheduleID.String(), "error", err)
		}
	}
	log.Info("agent: run finished", "run_id", run.ID.String(), "kind", run.Kind, "status", status)
}

// drive streams events from AI Core, recording each as a step.
func (s *agentService) drive(ctx context.Context, run model.Run) (status, errMsg string, artifactID *uuid.UUID) {
	bg := context.WithoutCancel(ctx)
	if err := s.repo.MarkRunRunning(bg, run.ID); err != nil {
		return model.RunFailed, "could not start the run", nil
	}
	stream, err := s.client.RunAgentStream(ctx, &aicorepb.RunAgentRequest{
		RunId:     run.ID.String(),
		SessionId: run.SessionID.String(),
		Kind:      run.Kind,
		Input:     run.Input,
	})
	if err != nil {
		return model.RunFailed, "AI Core is unavailable; try again shortly", nil
	}
	for {
		ev, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if ctx.Err() != nil {
				return model.RunCancelled, "cancelled", artifactID
			}
			return model.RunFailed, "the agent stream was interrupted", artifactID
		}
		step := model.RunStep{
			Seq:      int(ev.GetSeq()),
			Kind:     ev.GetKind(),
			Name:     ev.GetName(),
			Content:  ev.GetContent(),
			Metadata: ev.GetMetadata(),
		}
		if step.Kind == "artifact" {
			a, err := s.saveArtifact(bg, run, ev)
			if err != nil {
				return model.RunFailed, "could not save the report", nil
			}
			artifactID = &a.ID
			// The step keeps a pointer to the artifact, not a second copy.
			step.Content = ""
			step.Metadata = map[string]string{"artifact_id": a.ID.String(), "title": a.Title}
		}
		if err := s.repo.AppendStep(bg, run.ID, step); err != nil {
			log.Warn("agent: append step failed", "run_id", run.ID.String(), "error", err)
		}
		switch step.Kind {
		case "error":
			return model.RunFailed, ev.GetContent(), artifactID
		case "done":
			if artifactID == nil {
				return model.RunFailed, "the agent finished without a report", nil
			}
			return model.RunCompleted, "", artifactID
		}
	}
	if artifactID != nil {
		return model.RunCompleted, "", artifactID
	}
	return model.RunFailed, "the agent stopped without a report", nil
}

func (s *agentService) saveArtifact(ctx context.Context, run model.Run, ev *aicorepb.AgentEvent) (*model.Artifact, error) {
	meta := ev.GetMetadata()
	title := strings.TrimSpace(meta["title"])
	if title == "" {
		title = "Research report"
	}
	kind := meta["kind"]
	if kind == "" {
		kind = "report"
	}
	sources := json.RawMessage(meta["sources"])
	if !json.Valid(sources) {
		sources = json.RawMessage("[]")
	}
	runID := run.ID
	return s.repo.CreateArtifact(ctx, &model.Artifact{
		RunID:     &runID,
		SessionID: run.SessionID,
		UserID:    run.UserID,
		Kind:      kind,
		Title:     title,
		Content:   ev.GetContent(),
		Sources:   sources,
	})
}

func (s *agentService) ownedRun(ctx context.Context, userID, runID uuid.UUID) (*model.Run, error) {
	run, err := s.repo.GetRun(ctx, runID)
	if err != nil || run.UserID != userID {
		return nil, appErrs.ErrRunNotFound
	}
	return run, nil
}

func (s *agentService) GetRun(ctx context.Context, userID, runID uuid.UUID) (*model.Run, error) {
	run, err := s.ownedRun(ctx, userID, runID)
	if err != nil {
		return nil, err
	}
	steps, err := s.repo.ListSteps(ctx, runID, 0)
	if err != nil {
		return nil, err
	}
	run.Steps = steps
	return run, nil
}

func (s *agentService) ListRuns(ctx context.Context, userID uuid.UUID, sessionID *uuid.UUID, limit, offset int) ([]model.Run, error) {
	return s.repo.ListRuns(ctx, userID, sessionID, limit, offset)
}

func (s *agentService) CancelRun(ctx context.Context, userID, runID uuid.UUID) (*model.Run, error) {
	run, err := s.ownedRun(ctx, userID, runID)
	if err != nil {
		return nil, err
	}
	if run.Terminal() {
		return nil, appErrs.ErrRunFinished
	}
	s.mu.Lock()
	cancel := s.cancels[runID]
	s.mu.Unlock()
	if cancel != nil {
		cancel() // execute() records the cancelled status
	} else if err := s.repo.FinishRun(ctx, runID, model.RunCancelled, "cancelled", nil); err != nil {
		return nil, err
	}
	run.Status = model.RunCancelled
	return run, nil
}

func (s *agentService) StepsAfter(ctx context.Context, runID uuid.UUID, afterSeq int) ([]model.RunStep, error) {
	return s.repo.ListSteps(ctx, runID, afterSeq)
}

func (s *agentService) RecoverInterrupted(ctx context.Context) {
	n, err := s.repo.FailInterruptedRuns(ctx)
	if err != nil {
		log.Error("agent: recover interrupted runs failed", "error", err)
		return
	}
	if n > 0 {
		log.Warn("agent: marked interrupted runs as failed", "count", n)
	}
}

// --- artifacts ---------------------------------------------------------------

func (s *agentService) GetArtifact(ctx context.Context, userID, id uuid.UUID) (*model.Artifact, error) {
	a, err := s.repo.GetArtifact(ctx, id)
	if err != nil || a.UserID != userID {
		return nil, appErrs.ErrArtifactNotFound
	}
	return a, nil
}

func (s *agentService) ListArtifacts(ctx context.Context, userID uuid.UUID, sessionID *uuid.UUID, limit, offset int) ([]model.Artifact, error) {
	return s.repo.ListArtifacts(ctx, userID, sessionID, limit, offset)
}

func (s *agentService) DeleteArtifact(ctx context.Context, userID, id uuid.UUID) error {
	if _, err := s.GetArtifact(ctx, userID, id); err != nil {
		return err
	}
	return s.repo.DeleteArtifact(ctx, id)
}

// --- schedules ---------------------------------------------------------------

// nextRun validates a cron spec in a timezone and returns its next firing
// after t. Schedules may fire at most once per 15 minutes.
func nextRun(spec, tz string, t time.Time) (time.Time, error) {
	if tz == "" {
		tz = "UTC"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.Time{}, appErrs.ErrInvalidTimezone
	}
	sched, err := cronParser.Parse(strings.TrimSpace(spec))
	if err != nil {
		return time.Time{}, appErrs.ErrInvalidCron
	}
	first := sched.Next(t.In(loc))
	if first.IsZero() {
		return time.Time{}, appErrs.ErrInvalidCron
	}
	prev := first
	for i := 0; i < maxScheduleNextLookahead; i++ {
		n := sched.Next(prev)
		if !n.IsZero() && n.Sub(prev) < minScheduleInterval {
			return time.Time{}, appErrs.ErrInvalidCron
		}
		prev = n
	}
	return first.UTC(), nil
}

func (s *agentService) ownedSchedule(ctx context.Context, userID, id uuid.UUID) (*model.Schedule, error) {
	sch, err := s.repo.GetSchedule(ctx, id)
	if err != nil || sch.UserID != userID {
		return nil, appErrs.ErrScheduleNotFound
	}
	return sch, nil
}

func (s *agentService) CreateSchedule(ctx context.Context, userID uuid.UUID, req *model.CreateScheduleRequest) (*model.Schedule, error) {
	if err := s.owners.AssertSessionOwner(ctx, userID, req.SessionID); err != nil {
		return nil, err
	}
	tz := strings.TrimSpace(req.Timezone)
	if tz == "" {
		tz = "UTC"
	}
	next, err := nextRun(req.Cron, tz, s.now())
	if err != nil {
		return nil, err
	}
	kind := req.Kind
	if kind == "" {
		kind = scheduledRunDefaultKind
	}
	return s.repo.CreateSchedule(ctx, &model.Schedule{
		UserID:    userID,
		SessionID: req.SessionID,
		Kind:      kind,
		Input:     strings.TrimSpace(req.Input),
		Cron:      strings.TrimSpace(req.Cron),
		Timezone:  tz,
		Enabled:   true,
		NextRunAt: &next,
	})
}

func (s *agentService) ListSchedules(ctx context.Context, userID uuid.UUID, limit, offset int) ([]model.Schedule, error) {
	return s.repo.ListSchedules(ctx, userID, limit, offset)
}

func (s *agentService) UpdateSchedule(ctx context.Context, userID, id uuid.UUID, req *model.UpdateScheduleRequest) (*model.Schedule, error) {
	sch, err := s.ownedSchedule(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if req.Input != nil && strings.TrimSpace(*req.Input) != "" {
		sch.Input = strings.TrimSpace(*req.Input)
	}
	if req.Cron != nil {
		sch.Cron = strings.TrimSpace(*req.Cron)
	}
	if req.Timezone != nil {
		sch.Timezone = strings.TrimSpace(*req.Timezone)
	}
	if req.Enabled != nil {
		sch.Enabled = *req.Enabled
		if sch.Enabled {
			sch.ConsecutiveFailures = 0 // re-enabling forgives past failures
		}
	}
	next, err := nextRun(sch.Cron, sch.Timezone, s.now())
	if err != nil {
		return nil, err
	}
	sch.NextRunAt = &next
	return s.repo.SaveSchedule(ctx, sch)
}

func (s *agentService) DeleteSchedule(ctx context.Context, userID, id uuid.UUID) error {
	if _, err := s.ownedSchedule(ctx, userID, id); err != nil {
		return err
	}
	return s.repo.DeleteSchedule(ctx, id)
}

func (s *agentService) RunScheduler(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	s.tick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.tick(ctx)
		}
	}
}

// tick fires due schedules. A firing missed by more than an hour (e.g. the
// worker was down) is skipped rather than run late.
func (s *agentService) tick(ctx context.Context) {
	now := s.now()
	due, err := s.repo.ClaimDueSchedules(ctx, now, scheduleClaimBatch, func(sch *model.Schedule) *time.Time {
		next, err := nextRun(sch.Cron, sch.Timezone, now)
		if err != nil {
			return nil // invalid spec: stop firing
		}
		return &next
	})
	if err != nil {
		log.Error("scheduler: claim failed", "error", err)
		return
	}
	for i := range due {
		sch := due[i]
		if sch.NextRunAt != nil && now.Sub(*sch.NextRunAt) > missedScheduleGrace {
			log.Warn("scheduler: skipped a missed firing", "schedule_id", sch.ID.String(), "due", sch.NextRunAt)
			_ = s.repo.RecordScheduleResult(ctx, sch.ID, "skipped (missed while the worker was down)", false, disableScheduleAfter)
			continue
		}
		scheduleID := sch.ID
		_, err := s.start(ctx, &model.Run{
			UserID:     sch.UserID,
			SessionID:  sch.SessionID,
			ScheduleID: &scheduleID,
			Kind:       sch.Kind,
			Input:      sch.Input,
		})
		if err != nil {
			log.Warn("scheduler: could not start run", "schedule_id", sch.ID.String(), "error", err)
			_ = s.repo.RecordScheduleResult(ctx, sch.ID, "failed to start: "+err.Error(), true, disableScheduleAfter)
		}
	}
}
