package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/imrishabk/chimera/services/worker/internal/auth"
	appErrs "github.com/imrishabk/chimera/services/worker/internal/errors"
)

// currentUserID returns the authenticated user. Handlers never read identity
// from headers or request bodies.
func currentUserID(r *http.Request) (uuid.UUID, bool) {
	return auth.UserID(r.Context())
}

// decodeJSON decodes a JSON request body, mapping an exceeded body cap to 413.
func decodeJSON(r *http.Request, dst any) error {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return appErrs.ErrBodyTooLarge
		}
		return appErrs.ErrInvalidBody
	}
	return nil
}
