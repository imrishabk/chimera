package handler

import (
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"

	appErrs "github.com/imrishabk/chimera/server/worker/internal/errors"
	"github.com/imrishabk/chimera/server/worker/internal/model"
	"github.com/imrishabk/chimera/server/worker/internal/service"
	appValidator "github.com/imrishabk/chimera/server/worker/internal/validator"
)

type SessionHandler struct {
	svc service.ChatService
}

func NewSessionHandler(svc service.ChatService) *SessionHandler {
	return &SessionHandler{svc: svc}
}

// Create always attributes the session to the authenticated caller. A body
// user_id is ignored: identity comes from the token only.
func (h *SessionHandler) Create(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	// Tolerate an empty body; the only meaningful input is the token.
	if r.ContentLength != 0 {
		var body struct {
			UserID uuid.UUID `json:"user_id"`
		}
		if err := decodeJSON(r, &body); err != nil && !errors.Is(err, io.EOF) {
			return err
		}
	}
	ses, err := h.svc.CreateSession(r.Context(), userID)
	if err != nil {
		return err
	}
	return writeJSONData(w, http.StatusOK, ses)
}

// List returns the authenticated user's sessions. The legacy
// /session/list/{userId} form remains, but the path user must match the token.
func (h *SessionHandler) List(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	if pathUser := chi.URLParam(r, "userId"); pathUser != "" {
		w.Header().Set("Deprecation", "true")
		uid, err := uuid.Parse(pathUser)
		if err != nil {
			return appErrs.ErrInvalidUser
		}
		if uid != userID {
			// Do not confirm the other user exists.
			return appErrs.ErrSessionNotFound
		}
	}
	limit, offset, err := pageParams(r)
	if err != nil {
		return err
	}
	sessions, err := h.svc.ListSessions(r.Context(), userID, limit+1, offset)
	if err != nil {
		return err
	}
	return writeJSONPage(w, sessions, limit, offset)
}

func (h *SessionHandler) Get(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	sid, err := uuid.Parse(chi.URLParam(r, "sessionId"))
	if err != nil {
		return appErrs.ErrInvalidSession
	}
	ses, err := h.svc.GetSession(r.Context(), userID, sid)
	if err != nil {
		return err
	}
	return writeJSONData(w, http.StatusOK, ses)
}

func sessionIDParam(r *http.Request) (uuid.UUID, error) {
	sid, err := uuid.Parse(chi.URLParam(r, "sessionId"))
	if err != nil {
		return uuid.Nil, appErrs.ErrInvalidSession
	}
	return sid, nil
}

// Update renames a session (PATCH /session/{sessionId}).
func (h *SessionHandler) Update(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	sid, err := sessionIDParam(r)
	if err != nil {
		return err
	}
	var body model.SessionUpdate
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	if err := appValidator.Validate.Struct(body); err != nil {
		var valErrs validator.ValidationErrors
		if errors.As(err, &valErrs) {
			return &appErrs.ValidationError{Fields: valErrs}
		}
		return err
	}
	ses, err := h.svc.RenameSession(r.Context(), userID, sid, body.Title)
	if err != nil {
		return err
	}
	return writeJSONData(w, http.StatusOK, ses)
}

// Delete removes a session and everything derived from it (DELETE /session/{sessionId}).
func (h *SessionHandler) Delete(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	sid, err := sessionIDParam(r)
	if err != nil {
		return err
	}
	// Idempotent (spec 07 §6.3): a session that is already gone, or was never
	// the caller's, is reported as deleted. Nothing is revealed or removed.
	if err := h.svc.DeleteSession(r.Context(), userID, sid); err != nil && !errors.Is(err, appErrs.ErrSessionNotFound) {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Documents lists the documents ingested into a session.
func (h *SessionHandler) Documents(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	sid, err := sessionIDParam(r)
	if err != nil {
		return err
	}
	docs, err := h.svc.ListDocuments(r.Context(), userID, sid)
	if err != nil {
		return err
	}
	return writeJSONData(w, http.StatusOK, map[string]interface{}{"documents": docs})
}
