package handler

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"

	appErrs "github.com/imrishabk/chimera/server/worker/internal/errors"
	"github.com/imrishabk/chimera/server/worker/internal/model"
	"github.com/imrishabk/chimera/server/worker/internal/service"
	appValidator "github.com/imrishabk/chimera/server/worker/internal/validator"
)

// AgentHandler serves runs, artifacts and schedules (spec 10).
type AgentHandler struct {
	svc service.AgentService
	// pollInterval controls how often the event stream checks for new steps.
	pollInterval time.Duration
}

func NewAgentHandler(svc service.AgentService) *AgentHandler {
	return &AgentHandler{svc: svc, pollInterval: 500 * time.Millisecond}
}

func validate(v any) error {
	if err := appValidator.Validate.Struct(v); err != nil {
		var valErrs validator.ValidationErrors
		if errors.As(err, &valErrs) {
			return &appErrs.ValidationError{Fields: valErrs}
		}
		return err
	}
	return nil
}

func uuidParam(r *http.Request, name string, notFound error) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		return uuid.Nil, notFound
	}
	return id, nil
}

func optionalSessionQuery(r *http.Request) (*uuid.UUID, error) {
	raw := r.URL.Query().Get("session_id")
	if raw == "" {
		return nil, nil
	}
	sid, err := uuid.Parse(raw)
	if err != nil {
		return nil, appErrs.ErrInvalidSession
	}
	return &sid, nil
}

// --- runs ------------------------------------------------------------------

func (h *AgentHandler) StartRun(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	var req model.CreateRunRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := validate(req); err != nil {
		return err
	}
	run, err := h.svc.StartRun(r.Context(), userID, &req)
	if err != nil {
		return err
	}
	return writeJSONData(w, http.StatusAccepted, run)
}

func (h *AgentHandler) ListRuns(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	sid, err := optionalSessionQuery(r)
	if err != nil {
		return err
	}
	limit, offset, err := pageParams(r)
	if err != nil {
		return err
	}
	runs, err := h.svc.ListRuns(r.Context(), userID, sid, limit+1, offset)
	if err != nil {
		return err
	}
	return writeJSONPage(w, runs, limit, offset)
}

func (h *AgentHandler) GetRun(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	id, err := uuidParam(r, "runId", appErrs.ErrRunNotFound)
	if err != nil {
		return err
	}
	run, err := h.svc.GetRun(r.Context(), userID, id)
	if err != nil {
		return err
	}
	return writeJSONData(w, http.StatusOK, run)
}

func (h *AgentHandler) CancelRun(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	id, err := uuidParam(r, "runId", appErrs.ErrRunNotFound)
	if err != nil {
		return err
	}
	run, err := h.svc.CancelRun(r.Context(), userID, id)
	if err != nil {
		return err
	}
	return writeJSONData(w, http.StatusOK, run)
}

// Events streams a run's steps as SSE: recorded steps are replayed first, then
// new ones are sent as they are recorded. The stream ends with `event: end`
// carrying the final status. Reconnecting with ?after=<seq> resumes.
func (h *AgentHandler) Events(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	id, err := uuidParam(r, "runId", appErrs.ErrRunNotFound)
	if err != nil {
		return err
	}
	run, err := h.svc.GetRun(r.Context(), userID, id)
	if err != nil {
		return err
	}
	after := 0
	if v := r.URL.Query().Get("after"); v != "" {
		if _, scanErr := fmt.Sscanf(v, "%d", &after); scanErr != nil || after < 0 {
			return appErrs.ErrInvalidQuery
		}
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	sse := newSSEWriter(w)

	ctx := r.Context()
	lastBeat := time.Now()
	for {
		steps, err := h.svc.StepsAfter(ctx, id, after)
		if err != nil {
			sse.event("error", map[string]string{"error": "could not read run events"})
			return nil
		}
		for _, step := range steps {
			sse.event("step", step)
			after = step.Seq
		}
		if run.Terminal() {
			// Drain once more after seeing the terminal state, then end.
			if len(steps) == 0 {
				sse.event("end", map[string]any{"status": run.Status, "error": run.Error, "artifact_id": run.ArtifactID})
				return nil
			}
		} else if time.Since(lastBeat) > 15*time.Second {
			_, _ = fmt.Fprint(w, ": keep-alive\n\n")
			sse.flush()
			lastBeat = time.Now()
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(h.pollInterval):
		}
		if !run.Terminal() {
			if latest, err := h.svc.GetRun(ctx, userID, id); err == nil {
				run = latest
			}
		}
	}
}

// --- artifacts ---------------------------------------------------------------

func (h *AgentHandler) ListArtifacts(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	sid, err := optionalSessionQuery(r)
	if err != nil {
		return err
	}
	limit, offset, err := pageParams(r)
	if err != nil {
		return err
	}
	items, err := h.svc.ListArtifacts(r.Context(), userID, sid, limit+1, offset)
	if err != nil {
		return err
	}
	return writeJSONPage(w, items, limit, offset)
}

func (h *AgentHandler) GetArtifact(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	id, err := uuidParam(r, "artifactId", appErrs.ErrArtifactNotFound)
	if err != nil {
		return err
	}
	a, err := h.svc.GetArtifact(r.Context(), userID, id)
	if err != nil {
		return err
	}
	return writeJSONData(w, http.StatusOK, a)
}

func (h *AgentHandler) DeleteArtifact(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	id, err := uuidParam(r, "artifactId", appErrs.ErrArtifactNotFound)
	if err != nil {
		return err
	}
	if err := h.svc.DeleteArtifact(r.Context(), userID, id); err != nil && !errors.Is(err, appErrs.ErrArtifactNotFound) {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- schedules ---------------------------------------------------------------

func (h *AgentHandler) CreateSchedule(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	var req model.CreateScheduleRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := validate(req); err != nil {
		return err
	}
	sch, err := h.svc.CreateSchedule(r.Context(), userID, &req)
	if err != nil {
		return err
	}
	return writeJSONData(w, http.StatusCreated, sch)
}

func (h *AgentHandler) ListSchedules(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	limit, offset, err := pageParams(r)
	if err != nil {
		return err
	}
	items, err := h.svc.ListSchedules(r.Context(), userID, limit+1, offset)
	if err != nil {
		return err
	}
	return writeJSONPage(w, items, limit, offset)
}

func (h *AgentHandler) UpdateSchedule(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	id, err := uuidParam(r, "scheduleId", appErrs.ErrScheduleNotFound)
	if err != nil {
		return err
	}
	var req model.UpdateScheduleRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := validate(req); err != nil {
		return err
	}
	sch, err := h.svc.UpdateSchedule(r.Context(), userID, id, &req)
	if err != nil {
		return err
	}
	return writeJSONData(w, http.StatusOK, sch)
}

func (h *AgentHandler) DeleteSchedule(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	id, err := uuidParam(r, "scheduleId", appErrs.ErrScheduleNotFound)
	if err != nil {
		return err
	}
	if err := h.svc.DeleteSchedule(r.Context(), userID, id); err != nil && !errors.Is(err, appErrs.ErrScheduleNotFound) {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
