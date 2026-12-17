package middleware

import (
	"context"
	"net/http"
	"strings"

	"charm.land/log/v2"
	"github.com/google/uuid"

	"github.com/imrishabk/chimera/services/worker/internal/auth"
	"github.com/imrishabk/chimera/services/worker/internal/model"
)

type TokenValidator interface {
	ValidateToken(ctx context.Context, token string) (*model.UserSession, error)
}

// AuthMiddlewareValidated rejects requests without a valid session token and
// stores the validated session on the request context. Nothing about the caller
// is read from headers other than the bearer/session token itself.
func AuthMiddlewareValidated(validator TokenValidator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Identity headers are never trusted. Drop any client-supplied value
			// so a downstream handler cannot accidentally read it.
			r.Header.Del("X-User-Id")

			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				authHeader = r.Header.Get("X-Session-Token")
			}
			if authHeader == "" {
				writeAuthError(w, "Authorization token required")
				return
			}
			parts := strings.SplitN(authHeader, " ", 2)
			var token string
			if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
				token = strings.TrimSpace(parts[1])
			} else {
				token = strings.TrimSpace(authHeader)
			}
			if token == "" {
				writeAuthError(w, "Invalid authorization format")
				return
			}

			ses, err := validator.ValidateToken(r.Context(), token)
			if err != nil || ses == nil {
				writeAuthError(w, "Invalid or expired token")
				return
			}

			// Keep the raw token for logout/refresh handlers. It is set by the
			// server after validation, so it is not client-trusted identity.
			r.Header.Set("X-User-Token", token)

			requestID := strings.TrimSpace(r.Header.Get("X-Request-Id"))
			if requestID == "" {
				requestID = uuid.NewString()
				r.Header.Set("X-Request-Id", requestID)
			}
			w.Header().Set("X-Request-Id", requestID)

			ctx := auth.WithSession(r.Context(), ses)
			// Never log the token. Log identity and correlation data instead.
			log.Info("Auth middleware passed",
				"user_id", ses.UserID.String(),
				"request_id", requestID,
			)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func writeAuthError(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("WWW-Authenticate", `Bearer realm="chimera"`)
	w.WriteHeader(http.StatusUnauthorized)
	//nolint:errcheck
	w.Write([]byte(`{"success":false,"error":["` + msg + `"]}`))
}
