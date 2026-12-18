package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/imrishabk/chimera/services/worker/internal/metrics"
	"github.com/imrishabk/chimera/services/worker/internal/reqctx"
)

func TestRequestIDGeneratesAndEchoes(t *testing.T) {
	var seen string
	h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = reqctx.ID(r.Context())
	}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if seen == "" || w.Header().Get(RequestIDHeader) != seen {
		t.Fatalf("context id %q, header %q", seen, w.Header().Get(RequestIDHeader))
	}
}

func TestRequestIDKeepsSafeClientIDAndReplacesUnsafe(t *testing.T) {
	cases := map[string]bool{
		"abc-123.def:4":           true,
		"bad id with spaces":      false,
		"evil\nlog-injection":     false,
		strings.Repeat("a", 129):  false,
		"0b4e3f2a-1c4d-4e9b-9c33": true,
	}
	for in, keep := range cases {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(RequestIDHeader, in)
		w := httptest.NewRecorder()
		RequestID(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(w, req)
		got := w.Header().Get(RequestIDHeader)
		if keep && got != in {
			t.Errorf("safe id %q replaced with %q", in, got)
		}
		if !keep && got == in {
			t.Errorf("unsafe id %q was trusted", in)
		}
	}
}

func TestRecoverHidesPanicValue(t *testing.T) {
	h := Recover(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("db password is hunter2")
	}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("want 500 got %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "hunter2") {
		t.Fatal("panic value leaked to the client")
	}
}

func observedRouter() http.Handler {
	r := chi.NewRouter()
	r.Use(RequestID, Observe, Recover)
	r.Get("/api/ingestion/{jobId}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})
	r.Get("/boom", func(http.ResponseWriter, *http.Request) { panic("x") })
	r.Get("/stream", func(w http.ResponseWriter, _ *http.Request) {
		if _, ok := w.(http.Flusher); !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	return r
}

func TestObserveLabelsByRoutePatternNotPath(t *testing.T) {
	router := observedRouter()
	before := testutil.ToFloat64(metrics.HTTPRequests.WithLabelValues("GET", "/api/ingestion/{jobId}", "418"))
	for _, id := range []string{"a", "b", "c"} {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/ingestion/"+id, nil))
	}
	after := testutil.ToFloat64(metrics.HTTPRequests.WithLabelValues("GET", "/api/ingestion/{jobId}", "418"))
	if after-before != 3 {
		t.Fatalf("expected 3 requests under the route pattern, got %v", after-before)
	}
}

func TestObserveCountsRecoveredPanicsAs500(t *testing.T) {
	router := observedRouter()
	before := testutil.ToFloat64(metrics.HTTPRequests.WithLabelValues("GET", "/boom", "500"))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/boom", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("want 500 got %d", w.Code)
	}
	if got := testutil.ToFloat64(metrics.HTTPRequests.WithLabelValues("GET", "/boom", "500")) - before; got != 1 {
		t.Fatalf("panic not counted as 500: %v", got)
	}
}

func TestObservePreservesFlusherForSSE(t *testing.T) {
	w := httptest.NewRecorder()
	observedRouter().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/stream", nil))
	if w.Code != http.StatusOK {
		t.Fatal("handler did not receive an http.Flusher; SSE would buffer")
	}
}
