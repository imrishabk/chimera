package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func ok(context.Context) error { return nil }

func TestReadyAllHealthy(t *testing.T) {
	h := NewReadyHandler(true, ReadinessCheck{Name: "db", Fn: ok}, ReadinessCheck{Name: "ai_core", Fn: ok})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("want 200 got %d", w.Code)
	}
	var body readyResponse
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if body.Status != "ready" || body.Checks["db"] != "ok" || body.Checks["ai_core"] != "ok" {
		t.Fatalf("unexpected body %+v", body)
	}
}

func TestReadyFailingDependencyIs503AndHidesDetail(t *testing.T) {
	failing := ReadinessCheck{Name: "ai_core", Fn: func(context.Context) error {
		return errors.New("dial tcp 10.0.0.9:50051: refused")
	}}
	h := NewReadyHandler(false, ReadinessCheck{Name: "db", Fn: ok}, failing)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ready?verbose=1", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("want 503 got %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "10.0.0.9") {
		t.Fatal("error detail must not be exposed when verbose is disallowed")
	}
	if !strings.Contains(w.Body.String(), `"ai_core":"unavailable"`) {
		t.Fatalf("missing failing check: %s", w.Body.String())
	}
}

func TestReadyVerboseShowsDetailWhenAllowed(t *testing.T) {
	failing := ReadinessCheck{Name: "db", Fn: func(context.Context) error { return errors.New("ping failed") }}
	w := httptest.NewRecorder()
	NewReadyHandler(true, failing).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ready?verbose=1", nil))
	if !strings.Contains(w.Body.String(), "ping failed") {
		t.Fatalf("verbose detail missing: %s", w.Body.String())
	}
}

func TestReadyCheckTimesOut(t *testing.T) {
	slow := ReadinessCheck{Name: "db", Timeout: 20 * time.Millisecond, Fn: func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}}
	start := time.Now()
	w := httptest.NewRecorder()
	NewReadyHandler(false, slow).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if w.Code != http.StatusServiceUnavailable || time.Since(start) > time.Second {
		t.Fatalf("slow dependency should fail fast, got %d after %v", w.Code, time.Since(start))
	}
}
