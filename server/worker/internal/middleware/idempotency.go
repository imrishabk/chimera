package middleware

import (
	"bytes"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/imrishabk/chimera/server/worker/internal/auth"
)

// IdempotencyHeader lets a client retry a POST safely (spec 07 §6.3).
const IdempotencyHeader = "Idempotency-Key"

type idemEntry struct {
	done        bool
	status      int
	contentType string
	body        []byte
	expires     time.Time
}

// IdempotencyStore remembers successful responses per (user, route, key).
//
// It is in-memory and per instance, like the rate limiters: a retry that
// lands on another worker instance is still protected for uploads by the
// (session, checksum) dedup, but not byte-for-byte replayed.
type IdempotencyStore struct {
	mu         sync.Mutex
	ttl        time.Duration
	maxEntries int
	entries    map[string]*idemEntry
	now        func() time.Time
}

func NewIdempotencyStore(ttl time.Duration, maxEntries int) *IdempotencyStore {
	return &IdempotencyStore{ttl: ttl, maxEntries: maxEntries, entries: map[string]*idemEntry{}, now: time.Now}
}

func (s *IdempotencyStore) sweepLocked(now time.Time) {
	for k, e := range s.entries {
		if now.After(e.expires) {
			delete(s.entries, k)
		}
	}
}

// Middleware replays the stored response for a repeated key. A request that
// reuses a key while the first is still running gets 409. Only 2xx responses
// are stored, so a failed attempt can be retried with the same key.
func (s *IdempotencyStore) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSpace(r.Header.Get(IdempotencyHeader))
		if key == "" {
			next.ServeHTTP(w, r)
			return
		}
		if len(key) > 128 {
			writeJSONErr(w, r, http.StatusBadRequest, "Idempotency-Key must be at most 128 characters")
			return
		}
		user := "anonymous"
		if uid, ok := auth.UserID(r.Context()); ok {
			user = uid.String()
		}
		id := user + "|" + r.Method + " " + r.URL.Path + "|" + key

		s.mu.Lock()
		now := s.now()
		if e, ok := s.entries[id]; ok && now.Before(e.expires) {
			s.mu.Unlock()
			if !e.done {
				writeJSONErr(w, r, http.StatusConflict, "a request with this Idempotency-Key is still in progress")
				return
			}
			if e.contentType != "" {
				w.Header().Set("Content-Type", e.contentType)
			}
			w.Header().Set("Idempotent-Replayed", "true")
			w.WriteHeader(e.status)
			//nolint:errcheck
			w.Write(e.body)
			return
		}
		if len(s.entries) >= s.maxEntries {
			s.sweepLocked(now)
		}
		if len(s.entries) >= s.maxEntries {
			s.mu.Unlock()
			// Full of live entries: serve without idempotency rather than fail.
			next.ServeHTTP(w, r)
			return
		}
		s.entries[id] = &idemEntry{expires: now.Add(s.ttl)}
		s.mu.Unlock()

		rec := &recordingWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		s.mu.Lock()
		defer s.mu.Unlock()
		if rec.status >= 200 && rec.status < 300 {
			s.entries[id] = &idemEntry{
				done:        true,
				status:      rec.status,
				contentType: rec.Header().Get("Content-Type"),
				body:        rec.buf.Bytes(),
				expires:     s.now().Add(s.ttl),
			}
		} else {
			delete(s.entries, id)
		}
	})
}

// recordingWriter tees the response so it can be replayed.
type recordingWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	buf         bytes.Buffer
}

func (r *recordingWriter) WriteHeader(code int) {
	if !r.wroteHeader {
		r.status = code
		r.wroteHeader = true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recordingWriter) Write(b []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	r.buf.Write(b)
	return r.ResponseWriter.Write(b)
}

func writeJSONErr(w http.ResponseWriter, r *http.Request, status int, msg string) {
	writeAPIError(w, r, status, msg)
}
