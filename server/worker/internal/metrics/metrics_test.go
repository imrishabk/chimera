package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerRequiresTokenWhenSet(t *testing.T) {
	h := Handler("s3cret")
	cases := map[string]int{"": 401, "Bearer wrong": 401, "Bearer s3cret": 200}
	for header, want := range cases {
		req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("Authorization %q: want %d got %d", header, want, w.Code)
		}
	}
}

func TestHandlerExposesChimeraMetrics(t *testing.T) {
	HTTPInFlight.Set(0)
	w := httptest.NewRecorder()
	Handler("").ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := w.Body.String()
	for _, name := range []string{"chimera_http_in_flight", "chimera_ingest_queue_depth", "chimera_chat_streams_active", "go_goroutines"} {
		if !strings.Contains(body, name) {
			t.Errorf("metric %s missing", name)
		}
	}
}
