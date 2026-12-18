package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// ReadinessCheck probes one dependency. Fn returns nil when healthy.
type ReadinessCheck struct {
	Name    string
	Timeout time.Duration
	Fn      func(ctx context.Context) error
}

// ReadyHandler serves GET /ready (spec 05, OPS-02): 200 when every
// dependency answers, 503 otherwise. Liveness stays on /health and never
// touches dependencies.
type ReadyHandler struct {
	checks []ReadinessCheck
	// allowVerbose exposes error text with ?verbose=1 (non-production only).
	allowVerbose bool
}

func NewReadyHandler(allowVerbose bool, checks ...ReadinessCheck) *ReadyHandler {
	return &ReadyHandler{checks: checks, allowVerbose: allowVerbose}
}

type readyResponse struct {
	Success bool              `json:"success"`
	Status  string            `json:"status"`
	Checks  map[string]string `json:"checks"`
	Details map[string]string `json:"details,omitempty"`
}

func (h *ReadyHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	verbose := h.allowVerbose && r.URL.Query().Get("verbose") == "1"
	resp := readyResponse{Success: true, Status: "ready", Checks: map[string]string{}}
	if verbose {
		resp.Details = map[string]string{}
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, check := range h.checks {
		wg.Add(1)
		go func(c ReadinessCheck) {
			defer wg.Done()
			timeout := c.Timeout
			if timeout <= 0 {
				timeout = 2 * time.Second
			}
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			err := c.Fn(ctx)

			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				resp.Checks[c.Name] = "ok"
				return
			}
			resp.Success = false
			resp.Status = "not_ready"
			resp.Checks[c.Name] = "unavailable"
			if verbose {
				resp.Details[c.Name] = err.Error()
			}
		}(check)
	}
	wg.Wait()

	status := http.StatusOK
	if !resp.Success {
		status = http.StatusServiceUnavailable
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	//nolint:errcheck
	json.NewEncoder(w).Encode(resp)
}
