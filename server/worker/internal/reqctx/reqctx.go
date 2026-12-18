// Package reqctx carries per-request correlation data (spec 05, OPS-01).
//
// The request ID is set once at the edge. The user ID is filled in later by
// the auth middleware; it is stored behind a pointer so outer middleware
// (the access log) can read what inner middleware learned.
package reqctx

import (
	"context"
	"sync"
)

type ctxKey struct{}

// Info is the mutable per-request record shared by all middleware layers.
type Info struct {
	ID string

	mu     sync.Mutex
	userID string
}

func (i *Info) SetUserID(id string) {
	i.mu.Lock()
	i.userID = id
	i.mu.Unlock()
}

func (i *Info) UserID() string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.userID
}

// With attaches info to ctx.
func With(ctx context.Context, info *Info) context.Context {
	return context.WithValue(ctx, ctxKey{}, info)
}

// From returns the request info, or nil outside an HTTP request.
func From(ctx context.Context) *Info {
	info, _ := ctx.Value(ctxKey{}).(*Info)
	return info
}

// ID returns the request ID, or "" when none is set.
func ID(ctx context.Context) string {
	if info := From(ctx); info != nil {
		return info.ID
	}
	return ""
}

// SetUserID records the authenticated user for logging, if a record exists.
func SetUserID(ctx context.Context, id string) {
	if info := From(ctx); info != nil {
		info.SetUserID(id)
	}
}
