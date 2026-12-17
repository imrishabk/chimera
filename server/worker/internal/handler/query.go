package handler

import (
	"errors"
	"net/http"

	"github.com/go-playground/validator/v10"

	appErrs "github.com/imrishabk/chimera/services/worker/internal/errors"
	"github.com/imrishabk/chimera/services/worker/internal/model"
	"github.com/imrishabk/chimera/services/worker/internal/service"
	appValidator "github.com/imrishabk/chimera/services/worker/internal/validator"
)

type QueryHandler struct {
	svc  service.RAGService
	chat service.ChatService
}

func NewQueryHandler(svc service.RAGService, chat service.ChatService) *QueryHandler {
	return &QueryHandler{svc: svc, chat: chat}
}

func (h *QueryHandler) Submit(w http.ResponseWriter, r *http.Request) error {
	userID, ok := currentUserID(r)
	if !ok {
		return appErrs.ErrInvalidToken
	}
	var req model.QueryRequest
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
	// Querying is only allowed against a session the caller owns.
	if err := h.chat.AssertSessionOwner(r.Context(), userID, req.SessionID); err != nil {
		return err
	}
	resp, err := h.svc.QueryRAG(r.Context(), &req)
	if err != nil {
		return err
	}
	return writeJSONData(w, http.StatusOK, resp)
}
