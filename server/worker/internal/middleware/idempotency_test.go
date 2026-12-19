package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/imrishabk/chimera/server/worker/internal/auth"
	"github.com/imrishabk/chimera/server/worker/internal/model"
)

func idemRequest(user uuid.UUID, key string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/ingestion/upload", strings.NewReader("x"))
	if key != "" {
		req.Header.Set(IdempotencyHeader, key)
	}
	return req.WithContext(auth.WithSession(req.Context(), &model.UserSession{UserID: user}))
}

func TestIdempotencyReplaysSuccess(t *testing.T) {
	var calls int32
	h := NewIdempotencyStore(time.Hour, 100).Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"n":` + string(rune('0'+n)) + `}`))
	}))
	user := uuid.New()
	first := httptest.NewRecorder()
	h.ServeHTTP(first, idemRequest(user, "k1"))
	second := httptest.NewRecorder()
	h.ServeHTTP(second, idemRequest(user, "k1"))

	if calls != 1 {
		t.Fatalf("handler ran %d times, want 1", calls)
	}
	if second.Code != http.StatusAccepted || second.Body.String() != first.Body.String() {
		t.Fatalf("replay mismatch: %d %q vs %q", second.Code, second.Body.String(), first.Body.String())
	}
	if second.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatal("replay should be marked")
	}

	// Another user with the same key is a different request.
	other := httptest.NewRecorder()
	h.ServeHTTP(other, idemRequest(uuid.New(), "k1"))
	if calls != 2 {
		t.Fatal("keys must be scoped per user")
	}
}

func TestIdempotencyDoesNotStoreFailures(t *testing.T) {
	var calls int32
	h := NewIdempotencyStore(time.Hour, 100).Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	user := uuid.New()
	h.ServeHTTP(httptest.NewRecorder(), idemRequest(user, "k"))
	h.ServeHTTP(httptest.NewRecorder(), idemRequest(user, "k"))
	if calls != 2 {
		t.Fatalf("failed attempts must be retryable, ran %d times", calls)
	}
}

func TestIdempotencyConcurrentDuplicateIsConflict(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	h := NewIdempotencyStore(time.Hour, 100).Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusAccepted)
	}))
	user := uuid.New()
	done := make(chan struct{})
	go func() {
		h.ServeHTTP(httptest.NewRecorder(), idemRequest(user, "same"))
		close(done)
	}()
	<-started
	dup := httptest.NewRecorder()
	h.ServeHTTP(dup, idemRequest(user, "same"))
	close(release)
	<-done
	if dup.Code != http.StatusConflict {
		t.Fatalf("want 409 for an in-flight duplicate, got %d", dup.Code)
	}
}

func TestIdempotencyWithoutKeyPassesThrough(t *testing.T) {
	var calls int32
	h := NewIdempotencyStore(time.Hour, 100).Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
	}))
	user := uuid.New()
	h.ServeHTTP(httptest.NewRecorder(), idemRequest(user, ""))
	h.ServeHTTP(httptest.NewRecorder(), idemRequest(user, ""))
	if calls != 2 {
		t.Fatal("requests without a key are never deduplicated")
	}
}
