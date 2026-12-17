package middleware

import (
	"net/http"
	"strconv"
	"strings"
)

// SecurityHeaders sets conservative response headers on every response.
// The API returns JSON only, so a strict, content-free policy is appropriate.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
		h.Set("Cross-Origin-Resource-Policy", "same-site")
		next.ServeHTTP(w, r)
	})
}

// MaxBodyBytes caps the request body size. Oversized bodies cause subsequent
// reads to fail with *http.MaxBytesError, which handlers map to 413.
//
// Multipart requests are skipped: uploads enforce their own per-file and
// per-request limits inside the upload handler.
func MaxBodyBytes(limit int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/") {
				next.ServeHTTP(w, r)
				return
			}
			// Reject declared-oversized bodies before reading them. A chunked
			// body has ContentLength == -1 and is caught by MaxBytesReader.
			if r.ContentLength > limit {
				writeBodyTooLarge(w, limit)
				return
			}
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, limit)
			}
			next.ServeHTTP(w, r)
		})
	}
}

func writeBodyTooLarge(w http.ResponseWriter, _ int64) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusRequestEntityTooLarge)
	//nolint:errcheck
	w.Write([]byte(`{"success":false,"error":["request body too large"]}`))
}

// RetryAfterSeconds is a small helper used by rate limiting middleware.
func RetryAfterSeconds(v int) string {
	if v < 1 {
		v = 1
	}
	return strconv.Itoa(v)
}
