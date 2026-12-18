package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"

	appErrs "github.com/imrishabk/chimera/server/worker/internal/errors"
	aicorepb "github.com/imrishabk/chimera/server/worker/internal/grpc"
	"github.com/imrishabk/chimera/server/worker/internal/model"
	"github.com/imrishabk/chimera/server/worker/internal/repo"
)

// --- fakes -------------------------------------------------------------------

type memAgentRepo struct {
	repo.AgentRepository
	mu        sync.Mutex
	runs      map[uuid.UUID]*model.Run
	steps     map[uuid.UUID][]model.RunStep
	artifacts map[uuid.UUID]*model.Artifact
	schedules map[uuid.UUID]*model.Schedule
}

func newMemAgentRepo() *memAgentRepo {
	return &memAgentRepo{
		runs: map[uuid.UUID]*model.Run{}, steps: map[uuid.UUID][]model.RunStep{},
		artifacts: map[uuid.UUID]*model.Artifact{}, schedules: map[uuid.UUID]*model.Schedule{},
	}
}

func (m *memAgentRepo) CreateRun(_ context.Context, r *model.Run) (*model.Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *r
	cp.ID = uuid.New()
	cp.CreatedAt = time.Now()
	m.runs[cp.ID] = &cp
	out := cp
	return &out, nil
}
func (m *memAgentRepo) GetRun(_ context.Context, id uuid.UUID) (*model.Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	if !ok {
		return nil, appErrs.ErrRunNotFound
	}
	cp := *r
	return &cp, nil
}
func (m *memAgentRepo) MarkRunRunning(_ context.Context, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.runs[id]; r != nil && r.Status == model.RunQueued {
		r.Status = model.RunRunning
	}
	return nil
}
func (m *memAgentRepo) FinishRun(_ context.Context, id uuid.UUID, status, errMsg string, artifactID *uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.runs[id]; r != nil && !r.Terminal() {
		r.Status, r.Error = status, errMsg
		if artifactID != nil {
			r.ArtifactID = artifactID
		}
	}
	return nil
}
func (m *memAgentRepo) AppendStep(_ context.Context, id uuid.UUID, s model.RunStep) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.steps[id] = append(m.steps[id], s)
	return nil
}
func (m *memAgentRepo) ListSteps(_ context.Context, id uuid.UUID, after int) ([]model.RunStep, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []model.RunStep{}
	for _, s := range m.steps[id] {
		if s.Seq > after {
			out = append(out, s)
		}
	}
	return out, nil
}
func (m *memAgentRepo) CreateArtifact(_ context.Context, a *model.Artifact) (*model.Artifact, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *a
	cp.ID = uuid.New()
	m.artifacts[cp.ID] = &cp
	return &cp, nil
}
func (m *memAgentRepo) GetArtifact(_ context.Context, id uuid.UUID) (*model.Artifact, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.artifacts[id]
	if !ok {
		return nil, appErrs.ErrArtifactNotFound
	}
	return a, nil
}
func (m *memAgentRepo) CreateSchedule(_ context.Context, s *model.Schedule) (*model.Schedule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *s
	cp.ID = uuid.New()
	m.schedules[cp.ID] = &cp
	return &cp, nil
}
func (m *memAgentRepo) GetSchedule(_ context.Context, id uuid.UUID) (*model.Schedule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.schedules[id]
	if !ok {
		return nil, appErrs.ErrScheduleNotFound
	}
	cp := *s
	return &cp, nil
}
func (m *memAgentRepo) SaveSchedule(_ context.Context, s *model.Schedule) (*model.Schedule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *s
	m.schedules[s.ID] = &cp
	return &cp, nil
}
func (m *memAgentRepo) ClaimDueSchedules(_ context.Context, now time.Time, limit int, next func(*model.Schedule) *time.Time) ([]model.Schedule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	due := []model.Schedule{}
	for _, s := range m.schedules {
		if s.Enabled && s.NextRunAt != nil && !s.NextRunAt.After(now) {
			due = append(due, *s)
			s.NextRunAt = next(s)
		}
	}
	sort.Slice(due, func(i, j int) bool { return due[i].ID.String() < due[j].ID.String() })
	return due, nil
}
func (m *memAgentRepo) RecordScheduleResult(_ context.Context, id uuid.UUID, status string, failed bool, disableAfter int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.schedules[id]
	if s == nil {
		return nil
	}
	s.LastStatus = status
	if failed {
		s.ConsecutiveFailures++
		if s.ConsecutiveFailures >= disableAfter {
			s.Enabled = false
		}
	} else {
		s.ConsecutiveFailures = 0
	}
	return nil
}

type scriptedAgentStream struct {
	grpc.ClientStream
	ctx    context.Context
	events []*aicorepb.AgentEvent
	block  bool
}

func (s *scriptedAgentStream) Recv() (*aicorepb.AgentEvent, error) {
	if len(s.events) == 0 {
		if s.block {
			<-s.ctx.Done()
			return nil, s.ctx.Err()
		}
		return nil, io.EOF
	}
	ev := s.events[0]
	s.events = s.events[1:]
	return ev, nil
}

type fakeAgentClient struct {
	events func() []*aicorepb.AgentEvent
	block  bool
	err    error
}

func (f *fakeAgentClient) RunAgentStream(ctx context.Context, _ *aicorepb.RunAgentRequest) (aicorepb.AIService_RunAgentStreamClient, error) {
	if f.err != nil {
		return nil, f.err
	}
	var evs []*aicorepb.AgentEvent
	if f.events != nil {
		evs = f.events()
	}
	return &scriptedAgentStream{ctx: ctx, events: evs, block: f.block}, nil
}

type allowOwner struct{ owner uuid.UUID }

func (a allowOwner) AssertSessionOwner(_ context.Context, userID, _ uuid.UUID) error {
	if userID != a.owner {
		return appErrs.ErrSessionNotFound
	}
	return nil
}

func happyEvents() []*aicorepb.AgentEvent {
	return []*aicorepb.AgentEvent{
		{Seq: 1, Kind: "plan", Content: "1. a"},
		{Seq: 2, Kind: "tool_call", Name: "rag_search", Content: "a"},
		{Seq: 3, Kind: "artifact", Content: "# Report [Source 1]", Metadata: map[string]string{
			"title": "Mascot", "kind": "report", "sources": `[{"index":1,"content":"heron"}]`}},
		{Seq: 4, Kind: "done", Done: true},
	}
}

func waitTerminal(t *testing.T, r *memAgentRepo, id uuid.UUID) *model.Run {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		run, _ := r.GetRun(context.Background(), id)
		if run.Terminal() {
			return run
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("run did not finish")
	return nil
}

// --- tests -------------------------------------------------------------------

func TestRunCompletesWithArtifactAndSteps(t *testing.T) {
	owner := uuid.New()
	r := newMemAgentRepo()
	svc := NewAgentService(r, allowOwner{owner}, &fakeAgentClient{events: happyEvents})
	run, err := svc.StartRun(context.Background(), owner, &model.CreateRunRequest{SessionID: uuid.New(), Input: "q"})
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != model.RunQueued || run.Kind != "research" {
		t.Fatalf("new run should be a queued research run: %+v", run)
	}
	done := waitTerminal(t, r, run.ID)
	if done.Status != model.RunCompleted || done.ArtifactID == nil {
		t.Fatalf("want completed with artifact, got %+v", done)
	}
	a, err := svc.GetArtifact(context.Background(), owner, *done.ArtifactID)
	if err != nil || a.Title != "Mascot" || a.Content != "# Report [Source 1]" {
		t.Fatalf("artifact: %+v %v", a, err)
	}
	var sources []map[string]any
	if json.Unmarshal(a.Sources, &sources) != nil || len(sources) != 1 {
		t.Fatalf("sources not stored: %s", a.Sources)
	}
	got, _ := svc.GetRun(context.Background(), owner, run.ID)
	if len(got.Steps) != 4 || got.Steps[2].Content != "" || got.Steps[2].Metadata["artifact_id"] == "" {
		t.Fatalf("artifact step should reference, not copy, the report: %+v", got.Steps)
	}
	if _, err := svc.GetRun(context.Background(), uuid.New(), run.ID); !errors.Is(err, appErrs.ErrRunNotFound) {
		t.Fatal("other users must not see the run")
	}
	if _, err := svc.GetArtifact(context.Background(), uuid.New(), *done.ArtifactID); !errors.Is(err, appErrs.ErrArtifactNotFound) {
		t.Fatal("other users must not see the artifact")
	}
}

func TestRunErrorEventFailsRun(t *testing.T) {
	owner := uuid.New()
	r := newMemAgentRepo()
	client := &fakeAgentClient{events: func() []*aicorepb.AgentEvent {
		return []*aicorepb.AgentEvent{{Seq: 1, Kind: "plan"}, {Seq: 2, Kind: "error", Content: "stopped: tool-call budget used up", Done: true}}
	}}
	svc := NewAgentService(r, allowOwner{owner}, client)
	run, _ := svc.StartRun(context.Background(), owner, &model.CreateRunRequest{SessionID: uuid.New(), Input: "q"})
	done := waitTerminal(t, r, run.ID)
	if done.Status != model.RunFailed || done.Error != "stopped: tool-call budget used up" {
		t.Fatalf("got %+v", done)
	}
}

func TestCancelStopsARunningRun(t *testing.T) {
	owner := uuid.New()
	r := newMemAgentRepo()
	svc := NewAgentService(r, allowOwner{owner}, &fakeAgentClient{block: true})
	run, _ := svc.StartRun(context.Background(), owner, &model.CreateRunRequest{SessionID: uuid.New(), Input: "q"})
	if _, err := svc.CancelRun(context.Background(), uuid.New(), run.ID); !errors.Is(err, appErrs.ErrRunNotFound) {
		t.Fatal("only the owner may cancel")
	}
	if _, err := svc.CancelRun(context.Background(), owner, run.ID); err != nil {
		t.Fatal(err)
	}
	done := waitTerminal(t, r, run.ID)
	if done.Status != model.RunCancelled {
		t.Fatalf("want cancelled, got %+v", done)
	}
	if _, err := svc.CancelRun(context.Background(), owner, run.ID); !errors.Is(err, appErrs.ErrRunFinished) {
		t.Fatalf("cancelling a finished run should be 409, got %v", err)
	}
}

func TestRunPoolIsBounded(t *testing.T) {
	owner := uuid.New()
	svc := NewAgentService(newMemAgentRepo(), allowOwner{owner}, &fakeAgentClient{block: true})
	ids := []uuid.UUID{}
	for i := 0; i < maxConcurrentRuns; i++ {
		run, err := svc.StartRun(context.Background(), owner, &model.CreateRunRequest{SessionID: uuid.New(), Input: "q"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, run.ID)
	}
	if _, err := svc.StartRun(context.Background(), owner, &model.CreateRunRequest{SessionID: uuid.New(), Input: "q"}); !errors.Is(err, appErrs.ErrRunQueueFull) {
		t.Fatalf("want ErrRunQueueFull, got %v", err)
	}
	for _, id := range ids {
		_, _ = svc.CancelRun(context.Background(), owner, id)
	}
}

func TestStartRunRequiresOwnershipAndClient(t *testing.T) {
	owner := uuid.New()
	svc := NewAgentService(newMemAgentRepo(), allowOwner{owner}, &fakeAgentClient{events: happyEvents})
	if _, err := svc.StartRun(context.Background(), uuid.New(), &model.CreateRunRequest{SessionID: uuid.New(), Input: "q"}); !errors.Is(err, appErrs.ErrSessionNotFound) {
		t.Fatalf("foreign session: %v", err)
	}
	noClient := NewAgentService(newMemAgentRepo(), allowOwner{owner}, nil)
	if _, err := noClient.StartRun(context.Background(), owner, &model.CreateRunRequest{SessionID: uuid.New(), Input: "q"}); !errors.Is(err, appErrs.ErrAgentsDisabled) {
		t.Fatalf("no AI Core: %v", err)
	}
}

func TestNextRunValidation(t *testing.T) {
	base := time.Date(2026, 12, 19, 7, 0, 0, 0, time.UTC)
	next, err := nextRun("0 8 * * *", "Asia/Kathmandu", base)
	if err != nil {
		t.Fatal(err)
	}
	// 08:00 Kathmandu (UTC+5:45) is 02:15 UTC; the next one after 07:00 UTC is tomorrow.
	if want := time.Date(2026, 12, 20, 2, 15, 0, 0, time.UTC); !next.Equal(want) {
		t.Fatalf("got %v want %v", next, want)
	}
	for spec, want := range map[string]error{
		"* * * * *":    appErrs.ErrInvalidCron, // every minute: too frequent
		"*/5 * * * *":  appErrs.ErrInvalidCron,
		"not a cron":   appErrs.ErrInvalidCron,
		"*/15 * * * *": nil,
		"@daily":       nil,
	} {
		if _, err := nextRun(spec, "UTC", base); !errors.Is(err, want) && !(want == nil && err == nil) {
			t.Errorf("%q: want %v got %v", spec, want, err)
		}
	}
	if _, err := nextRun("@daily", "Mars/Olympus", base); !errors.Is(err, appErrs.ErrInvalidTimezone) {
		t.Fatalf("bad timezone: %v", err)
	}
}

func TestSchedulerFiresDueScheduleAndDisablesAfterFailures(t *testing.T) {
	owner := uuid.New()
	r := newMemAgentRepo()
	failing := &fakeAgentClient{err: errors.New("down")}
	svc := NewAgentService(r, allowOwner{owner}, failing).(*agentService)
	now := time.Date(2026, 12, 19, 8, 0, 30, 0, time.UTC)
	svc.now = func() time.Time { return now }

	due := now.Add(-30 * time.Second)
	sch, _ := r.CreateSchedule(context.Background(), &model.Schedule{
		UserID: owner, SessionID: uuid.New(), Kind: "digest", Input: "weekly news",
		Cron: "0 * * * *", Timezone: "UTC", Enabled: true, NextRunAt: &due,
	})

	for i := 0; i < disableScheduleAfter; i++ {
		svc.tick(context.Background())
		svc.wg.Wait()
		got, _ := r.GetSchedule(context.Background(), sch.ID)
		if i < disableScheduleAfter-1 {
			if !got.Enabled || got.ConsecutiveFailures != i+1 {
				t.Fatalf("after %d failures: %+v", i+1, got)
			}
			// Make it due again for the next tick.
			again := now.Add(-time.Second)
			got.NextRunAt = &again
			_, _ = r.SaveSchedule(context.Background(), got)
		} else if got.Enabled {
			t.Fatalf("schedule should be disabled after %d failures", disableScheduleAfter)
		}
	}
	runs := 0
	for _, run := range r.runs {
		if run.ScheduleID != nil && *run.ScheduleID == sch.ID && run.Kind == "digest" {
			runs++
		}
	}
	if runs != disableScheduleAfter {
		t.Fatalf("want %d scheduled runs recorded, got %d", disableScheduleAfter, runs)
	}
}

func TestSchedulerSkipsLongMissedFirings(t *testing.T) {
	owner := uuid.New()
	r := newMemAgentRepo()
	svc := NewAgentService(r, allowOwner{owner}, &fakeAgentClient{events: happyEvents}).(*agentService)
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	stale := now.Add(-3 * time.Hour)
	_, _ = r.CreateSchedule(context.Background(), &model.Schedule{
		UserID: owner, SessionID: uuid.New(), Input: "x", Cron: "0 * * * *", Timezone: "UTC", Enabled: true, NextRunAt: &stale,
	})
	svc.tick(context.Background())
	svc.wg.Wait()
	if len(r.runs) != 0 {
		t.Fatal("a firing missed by hours must be skipped, not run late")
	}
}
