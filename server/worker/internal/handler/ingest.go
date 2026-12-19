package handler

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"

	"github.com/imrishabk/chimera/server/worker/internal/config"
	appErrs "github.com/imrishabk/chimera/server/worker/internal/errors"
	"github.com/imrishabk/chimera/server/worker/internal/model"
	"github.com/imrishabk/chimera/server/worker/internal/service"
	appValidator "github.com/imrishabk/chimera/server/worker/internal/validator"
)

type IngestHandler struct {
	rag  service.RAGService
	job  service.IngestJobService
	chat service.ChatService
	cfg  config.IngestConfig
}

func NewIngestHandler(rag service.RAGService, chat service.ChatService) *IngestHandler {
	return &IngestHandler{rag: rag, chat: chat, cfg: config.LoadIngestConfig()}
}

func NewIngestJobHandler(job service.IngestJobService, rag service.RAGService, chat service.ChatService) *IngestHandler {
	return &IngestHandler{rag: rag, job: job, chat: chat, cfg: config.LoadIngestConfig()}
}

func NewIngestJobHandlerWithConfig(job service.IngestJobService, rag service.RAGService, chat service.ChatService, cfg config.IngestConfig) *IngestHandler {
	return &IngestHandler{rag: rag, job: job, chat: chat, cfg: cfg}
}

// requireSessionOwner enforces that the caller owns the target session before
// any ingestion work is queued. Missing and foreign sessions are indistinguishable.
func (h *IngestHandler) requireSessionOwner(ctx context.Context, userID, sessionID uuid.UUID) error {
	if h.chat == nil {
		return appErrs.ErrIngestionSeviceUnavailable
	}
	return h.chat.AssertSessionOwner(ctx, userID, sessionID)
}

func (h *IngestHandler) Push(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	var req model.IngestRequest
	if err := decodeJSON(r, &req); err != nil {
		return err
	}
	if err := appValidator.Validate.Struct(req); err != nil {
		var valErrs validator.ValidationErrors
		if errors.As(err, &valErrs) {
			return &appErrs.ValidationError{Fields: valErrs}
		}
		return err
	}
	if err := h.requireSessionOwner(r.Context(), userID, req.SessionID); err != nil {
		return err
	}
	// if job tracking available, use it; else fallback to direct RAG
	if h.job != nil {
		job, err := h.job.CreateJob(r.Context(), &req, userID)
		if err != nil {
			return err
		}
		return writeJSONData(w, http.StatusOK, job)
	}
	resp, err := h.rag.IngestDocuments(r.Context(), &req)
	if err != nil {
		return appErrs.ErrFailedIngestRequest
	}
	return writeJSONData(w, http.StatusOK, resp)
}

func (h *IngestHandler) Get(w http.ResponseWriter, r *http.Request) error {
	if h.job == nil {
		return appErrs.ErrIngestionSeviceUnavailable
	}
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	idStr := chi.URLParam(r, "jobId")
	if idStr == "" {
		idStr = r.URL.Query().Get("jobId")
	}
	if idStr == "" {
		return appErrs.ErrInvalidJobParam
	}
	uid, err := uuid.Parse(idStr)
	if err != nil {
		return appErrs.ErrInvalidJobParam
	}
	job, err := h.job.GetJob(r.Context(), uid)
	if err != nil {
		return err
	}
	// A job belonging to another user is reported as not found.
	if job.UserID != userID {
		return appErrs.ErrIngestionJobNotFound
	}
	return writeJSONData(w, http.StatusOK, job)
}

func (h *IngestHandler) List(w http.ResponseWriter, r *http.Request) error {
	if h.job == nil {
		return appErrs.ErrIngestionSeviceUnavailable
	}
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	sidStr := chi.URLParam(r, "sessionId")
	if sidStr == "" {
		sidStr = r.URL.Query().Get("session_id")
	}
	if sidStr == "" {
		return appErrs.ErrInvalidSession
	}
	sid, err := uuid.Parse(sidStr)
	if err != nil {
		return appErrs.ErrInvalidSession
	}
	if err := h.requireSessionOwner(r.Context(), userID, sid); err != nil {
		return err
	}
	limit, offset, err := pageParams(r)
	if err != nil {
		return err
	}
	jobs, err := h.job.ListJobs(r.Context(), sid, limit+1, offset)
	if err != nil {
		return err
	}
	return writeJSONPage(w, jobs, limit, offset)
}

// Delete removes a finished ingest job and its vectors (DELETE /ingestion/{jobId}).
func (h *IngestHandler) Delete(w http.ResponseWriter, r *http.Request) error {
	if h.job == nil {
		return appErrs.ErrIngestionSeviceUnavailable
	}
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	jobID, err := uuid.Parse(chi.URLParam(r, "jobId"))
	if err != nil {
		return appErrs.ErrInvalidJobParam
	}
	// Idempotent (spec 07 §6.3): an already-deleted or foreign job is 204.
	if err := h.job.DeleteJob(r.Context(), userID, jobID); err != nil && !errors.Is(err, appErrs.ErrIngestionJobNotFound) {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
