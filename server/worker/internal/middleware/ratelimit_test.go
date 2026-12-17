package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/imrishabk/chimera/services/worker/internal/auth"
	"github.com/imrishabk/chimera/services/worker/internal/model"
)

func TestLimiterReturns429WithRetryAfter(t *testing.T) {
	lim := NewLimiter(5, 2)
	h := lim.Middleware(KeyByIP)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{}`))
		req.RemoteAddr = "203.0.113.7:1234"
		w := httptest.NewRecorder()
		h(next).ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("request %d: want 200 got %d", i+1, w.Code)
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{}`))
	req.RemoteAddr = "203.0.113.7:1234"
	w := httptest.NewRecorder()
	h(next).ServeHTTP(w, req)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("N+1 request: want 429 got %d", w.Code)
	}
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("429 missing Retry-After")
	}
	if !strings.Contains(w.Body.String(), `"success":false`) {
		t.Fatalf("unexpected body %s", w.Body.String())
	}
}

func TestLimiterIsolatesKeys(t *testing.T) {
	lim := NewLimiter(5, 1)
	h := lim.Middleware(KeyByIP)
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })

	req1 := httptest.NewRequest(http.MethodPost, "/", nil)
	req1.RemoteAddr = "203.0.113.1:1"
	h(next).ServeHTTP(httptest.NewRecorder(), req1)

	req2 := httptest.NewRequest(http.MethodPost, "/", nil)
	req2.RemoteAddr = "203.0.113.2:1"
	w2 := httptest.NewRecorder()
	h(next).ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("different IP should have its own bucket, got %d", w2.Code)
	}
}

func TestKeyByUsernameOrUser(t *testing.T) {
	body := `{"username":"Alice","password":"x"}`
	req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(body))
	if got := KeyByUsernameOrUser(req); got != "username:alice" {
		t.Fatalf("username key = %q", got)
	}
	// The body must remain readable for the handler.
	buf := make([]byte, len(body))
	if _, err := req.Body.Read(buf); err != nil {
		t.Fatalf("body was not restored: %v", err)
	}
	if string(buf) != body {
		t.Fatalf("restored body = %q", string(buf))
	}

	uid := uuid.New()
	ctx := auth.WithSession(req.Context(), &model.UserSession{UserID: uid})
	req = req.WithContext(ctx)
	if got := KeyByUsernameOrUser(req); got != "user:"+uid.String() {
		t.Fatalf("authenticated key = %q", got)
	}
}
