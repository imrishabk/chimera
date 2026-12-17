// Package auth carries the authenticated caller's identity through a request.
//
// The only trusted source of identity is the auth middleware, which validates
// the session token and stores the resulting *model.UserSession on the request
// context. Handlers and services must read identity from this package and must
// never trust client-supplied headers or body fields such as user_id.
package auth

import (
	"context"

	"github.com/google/uuid"

	"github.com/imrishabk/chimera/services/worker/internal/model"
)

type ctxKey struct{}

// WithSession returns a child context carrying the validated session.
func WithSession(ctx context.Context, s *model.UserSession) context.Context {
	return context.WithValue(ctx, ctxKey{}, s)
}

// FromContext returns the validated session, if the request was authenticated.
func FromContext(ctx context.Context) (*model.UserSession, bool) {
	s, ok := ctx.Value(ctxKey{}).(*model.UserSession)
	if !ok || s == nil {
		return nil, false
	}
	return s, true
}

// UserID returns the authenticated user's ID. The boolean is false when the
// request is unauthenticated or the session has no usable user ID.
func UserID(ctx context.Context) (uuid.UUID, bool) {
	s, ok := FromContext(ctx)
	if !ok || s.UserID == uuid.Nil {
		return uuid.Nil, false
	}
	return s.UserID, true
}

// MustUserID is the explicit-intent alias used by middleware and handlers that
// require authentication. It behaves exactly like UserID: the boolean is false
// when no valid identity is present.
func MustUserID(ctx context.Context) (uuid.UUID, bool) {
	return UserID(ctx)
}
