package middleware

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"charm.land/log/v2"
	"github.com/google/uuid"

	"github.com/imrishabk/chimera/services/worker/internal/auth"
	"github.com/imrishabk/chimera/services/worker/internal/model"
)

type fakeValidator struct {
	ses *model.UserSession
	err error
}

func (f *fakeValidator) ValidateToken(context.Context, string) (*model.UserSession, error) {
	return f.ses, f.err
}

func TestAuthMiddlewareMissingToken(t *testing.T) {
	h := AuthMiddlewareValidated(&fakeValidator{})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	h(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
}

func TestAuthMiddlewareInvalidToken(t *testing.T) {
	h := AuthMiddlewareValidated(&fakeValidator{err: errors.New("nope")})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer nope")
	w := httptest.NewRecorder()
	h(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
	if w.Header().Get("WWW-Authenticate") == "" {
		t.Error("401 should include WWW-Authenticate")
	}
}

func TestAuthMiddlewarePutsSessionInContext(t *testing.T) {
	uid := uuid.New()
	validator := &fakeValidator{ses: &model.UserSession{UserID: uid}}
	var got uuid.UUID
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := auth.UserID(r.Context())
		if !ok {
			t.Error("session missing from request context")
		}
		got = id
		// A client-supplied identity header must be removed.
		if r.Header.Get("X-User-Id") != "" {
			t.Error("X-User-Id should be stripped by auth middleware")
		}
		w.WriteHeader(http.StatusOK)
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer token-abc")
	req.Header.Set("X-User-Id", uuid.NewString())
	w := httptest.NewRecorder()
	// Request IDs come from the RequestID middleware; auth records the user
	// on the shared request record for the access log.
	RequestID(AuthMiddlewareValidated(validator)(next)).ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if got != uid {
		t.Errorf("context user = %s, want %s", got, uid)
	}
	if w.Header().Get("X-Request-Id") == "" {
		t.Error("expected X-Request-Id response header")
	}
}

func TestAuthMiddlewareXSessionToken(t *testing.T) {
	validator := &fakeValidator{ses: &model.UserSession{UserID: uuid.New()}}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Session-Token", "sess-abc")
	w := httptest.NewRecorder()
	AuthMiddlewareValidated(validator)(next).ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("expected 200 for X-Session-Token, got %d", w.Code)
	}
}

func TestAuthMiddlewareDoesNotLogToken(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)

	token := "super-secret-token-value"
	validator := &fakeValidator{ses: &model.UserSession{UserID: uuid.New()}}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	// The full production chain: the access log reports user_id, and no
	// layer may log the token.
	req := httptest.NewRequest(http.MethodGet, "/?token="+token, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	RequestID(Observe(AuthMiddlewareValidated(validator)(next))).ServeHTTP(w, req)

	out := buf.String()
	if strings.Contains(out, token) || strings.Contains(out, "token_prefix") {
		t.Fatalf("token material was logged: %q", out)
	}
	if !strings.Contains(out, "user_id") {
		t.Errorf("expected user_id in logs, got %q", out)
	}
}
