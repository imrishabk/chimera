package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/imrishabk/chimera/services/worker/internal/auth"
)

// Limiter is an in-memory, per-instance token-bucket rate limiter.
//
// This is intentionally simple: multi-instance deployments need a shared
// backend (Redis) before these limits hold globally. See docs/specs/01.
type Limiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	limit   rate.Limit
	burst   int
	now     func() time.Time
}

type bucket struct {
	lim  *rate.Limiter
	seen time.Time
}

// NewLimiter creates a limiter allowing `perMinute` requests per minute with
// the given burst. Results are rounded so a value like 5 yields 5/min.
func NewLimiter(perMinute int, burst int) *Limiter {
	if perMinute <= 0 {
		perMinute = 1
	}
	if burst <= 0 {
		burst = perMinute
	}
	return &Limiter{
		buckets: make(map[string]*bucket),
		limit:   rate.Limit(float64(perMinute) / 60.0),
		burst:   burst,
		now:     time.Now,
	}
}

func (l *Limiter) allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{lim: rate.NewLimiter(l.limit, l.burst)}
		l.buckets[key] = b
	}
	b.seen = now

	// Opportunistic cleanup keeps the map bounded on long-running instances.
	if len(l.buckets) > 4096 {
		for k, v := range l.buckets {
			if now.Sub(v.seen) > 10*time.Minute {
				delete(l.buckets, k)
			}
		}
	}

	if b.lim.AllowN(now, 1) {
		return true, 0
	}
	// Time until one token is available again.
	wait := time.Duration(float64(time.Second) / float64(l.limit))
	return false, wait
}

// Middleware rejects requests over the limit with 429 and Retry-After.
func (l *Limiter) Middleware(keyFn func(*http.Request) string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ok, retry := l.allow(keyFn(r))
			if ok {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Retry-After", RetryAfterSeconds(int(retry.Seconds())))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			//nolint:errcheck
			w.Write([]byte(`{"success":false,"error":["rate limit exceeded"]}`))
		})
	}
}

// KeyByIP derives the rate-limit key from the client address.
func KeyByIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// KeyByUser derives the rate-limit key from the authenticated user.
func KeyByUser(r *http.Request) string {
	if id, ok := auth.UserID(r.Context()); ok {
		return "user:" + id.String()
	}
	return "ip:" + KeyByIP(r)
}

// KeyByUsernameOrUser limits login/register by the username in the JSON body
// and refresh (already authenticated) by user ID. IP is the fallback.
func KeyByUsernameOrUser(r *http.Request) string {
	if id, ok := auth.UserID(r.Context()); ok {
		return "user:" + id.String()
	}
	if username := peekUsername(r); username != "" {
		return "username:" + strings.ToLower(username)
	}
	return "ip:" + KeyByIP(r)
}

// peekUsername reads at most 64 KiB of a JSON body to extract `username`,
// then restores the body for the handler. It never logs or retains the body.
func peekUsername(r *http.Request) string {
	if r.Body == nil {
		return ""
	}
	const maxPeek = 64 << 10
	buf, err := io.ReadAll(io.LimitReader(r.Body, maxPeek))
	if err != nil {
		return ""
	}
	// Restore the consumed prefix followed by whatever remains.
	r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(buf), r.Body))
	var req struct {
		Username string `json:"username"`
	}
	if err := json.Unmarshal(buf, &req); err != nil {
		return ""
	}
	return strings.TrimSpace(req.Username)
}
