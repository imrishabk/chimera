package middleware

import (
	"net/http"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"charm.land/log/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/imrishabk/chimera/services/worker/internal/metrics"
	"github.com/imrishabk/chimera/services/worker/internal/reqctx"
)

// RequestIDHeader is accepted from clients/proxies and echoed on responses.
const RequestIDHeader = "X-Request-Id"

// Only short, plain IDs are trusted from the client; anything else is replaced
// so a caller cannot inject log-breaking or oversized values.
var safeRequestID = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

// RequestID assigns every request a correlation ID (spec 05, OPS-01). It is
// stored in the context, echoed as X-Request-Id and forwarded to AI Core.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get(RequestIDHeader))
		if !safeRequestID.MatchString(id) {
			id = uuid.NewString()
		}
		r.Header.Set(RequestIDHeader, id)
		w.Header().Set(RequestIDHeader, id)
		next.ServeHTTP(w, r.WithContext(reqctx.With(r.Context(), &reqctx.Info{ID: id})))
	})
}

// Recover turns a handler panic into a generic 500 and logs the stack with
// the request ID. The panic value is never sent to the client.
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if rec == http.ErrAbortHandler {
				panic(rec) // deliberate abort: let net/http handle it
			}
			log.Error("panic recovered",
				"request_id", reqctx.ID(r.Context()),
				"method", r.Method,
				"route", routePattern(r),
				"panic", rec,
				"stack", string(debug.Stack()),
			)
			if sw, ok := w.(*statusWriter); ok && sw.wroteHeader {
				return // too late to send an error body
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			//nolint:errcheck
			w.Write([]byte(`{"success":false,"error":["internal server error"]}`))
		}()
		next.ServeHTTP(w, r)
	})
}

// statusWriter records the status and size while preserving http.Flusher, so
// SSE responses still stream through it.
type statusWriter struct {
	http.ResponseWriter
	status      int
	bytes       int
	wroteHeader bool
}

func (s *statusWriter) WriteHeader(code int) {
	if !s.wroteHeader {
		s.status = code
		s.wroteHeader = true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(b []byte) (int, error) {
	if !s.wroteHeader {
		s.WriteHeader(http.StatusOK)
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += n
	return n, err
}

func (s *statusWriter) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// routePattern is the matched chi pattern, never the raw path, so IDs do not
// leak into logs or metric labels.
func routePattern(r *http.Request) string {
	if rc := chi.RouteContext(r.Context()); rc != nil {
		if p := rc.RoutePattern(); p != "" {
			return p
		}
	}
	return "unmatched"
}

var quietRoutes = map[string]bool{
	"/api/health": true,
	"/api/ready":  true,
	"/metrics":    true,
}

// Observe writes one structured access log line and records HTTP metrics for
// every request. Query strings are never logged (they can carry tokens).
func Observe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		metrics.HTTPInFlight.Inc()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			metrics.HTTPInFlight.Dec()
			elapsed := time.Since(start)
			route := routePattern(r)
			status := sw.status
			metrics.HTTPRequests.WithLabelValues(r.Method, route, strconv.Itoa(status)).Inc()
			metrics.HTTPDuration.WithLabelValues(r.Method, route).Observe(elapsed.Seconds())

			if quietRoutes[route] && status < 400 {
				return
			}
			fields := []interface{}{
				"method", r.Method,
				"route", route,
				"status", status,
				"duration_ms", elapsed.Milliseconds(),
				"bytes", sw.bytes,
				"request_id", reqctx.ID(r.Context()),
				"remote_ip", clientIP(r),
			}
			if info := reqctx.From(r.Context()); info != nil {
				if uid := info.UserID(); uid != "" {
					fields = append(fields, "user_id", uid)
				}
			}
			switch {
			case status >= 500:
				log.Error("request", fields...)
			case status == http.StatusUnauthorized || status == http.StatusNotFound:
				log.Debug("request", fields...)
			case status >= 400:
				log.Warn("request", fields...)
			default:
				log.Info("request", fields...)
			}
		}()
		next.ServeHTTP(sw, r)
	})
}

func clientIP(r *http.Request) string {
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i > 0 {
		host = host[:i]
	}
	return strings.Trim(host, "[]")
}
