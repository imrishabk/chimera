package handler

import (
	"encoding/json"
	"net/http"

	"github.com/imrishabk/chimera/server/worker/internal/errors"
	"github.com/imrishabk/chimera/server/worker/internal/model"
	"github.com/imrishabk/chimera/server/worker/internal/reqctx"
	"github.com/imrishabk/chimera/server/worker/internal/service"
)

// Handlers container holds interfaces for all route handlers.
// This allows main.go to initialize once and routes to receive the container.
type Handlers struct {
	Auth    *AuthHandler
	Session *SessionHandler
	Chat    *ChatHandler
	Ingest  *IngestHandler
	Query   *QueryHandler
	// Ready is wired by main, which owns the DB pool and AI Core client.
	Ready *ReadyHandler
	Agent *AgentHandler
}

func NewHandlers(svc *service.Services) *Handlers {
	h := &Handlers{
		Auth:    NewAuthHandler(svc.Auth, svc.Chat),
		Session: NewSessionHandler(svc.Chat),
		Chat:    NewChatHandler(svc.Chat),
	}
	if svc.Agent != nil {
		h.Agent = NewAgentHandler(svc.Agent)
	}
	if svc.RAG != nil {
		if svc.IngestJob != nil {
			h.Ingest = NewIngestJobHandler(svc.IngestJob, svc.RAG, svc.Chat)
		} else {
			h.Ingest = NewIngestHandler(svc.RAG, svc.Chat)
		}
		h.Query = NewQueryHandler(svc.RAG, svc.Chat)
	}
	return h
}

func writeJSON(w http.ResponseWriter, status int, body any) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	//nolint:errcheck
	json.NewEncoder(w).Encode(body)
	return nil
}

func writeJSONData[T any](w http.ResponseWriter, status int, data T) error {
	return writeJSON(w, status, &model.APIResponse[T]{Success: true, Data: data})
}

func writeJSONError(w http.ResponseWriter, r *http.Request, err error) {
	status, errs := errors.StatusAndErrorMsg(err)
	_ = writeJSON(w, status, &model.APIErrorResponse{
		Success:   false,
		Error:     errs,
		RequestID: reqctx.ID(r.Context()),
	})
}

type AppHandler func(w http.ResponseWriter, r *http.Request) error

func (fn AppHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := fn(w, r); err != nil {
		writeJSONError(w, r, err)
	}
}
