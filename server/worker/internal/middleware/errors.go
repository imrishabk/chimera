package middleware

import (
	"encoding/json"
	"net/http"

	"github.com/imrishabk/chimera/server/worker/internal/model"
	"github.com/imrishabk/chimera/server/worker/internal/reqctx"
)

// writeAPIError writes the standard error envelope (spec 07 §6.1), including
// the request ID, from middleware that runs before any handler.
func writeAPIError(w http.ResponseWriter, r *http.Request, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	//nolint:errcheck
	json.NewEncoder(w).Encode(&model.APIErrorResponse{
		Success:   false,
		Error:     []string{msg},
		RequestID: reqctx.ID(r.Context()),
	})
}
