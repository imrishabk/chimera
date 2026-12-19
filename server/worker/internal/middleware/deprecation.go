package middleware

import (
	"fmt"
	"net/http"
)

// DeprecatedPrefix marks responses from a legacy URL prefix (RFC 9745
// Deprecation header) and points clients at the successor prefix.
func DeprecatedPrefix(successor string) func(http.Handler) http.Handler {
	link := fmt.Sprintf("<%s>; rel=\"successor-version\"", successor)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Deprecation", "true")
			w.Header().Add("Link", link)
			next.ServeHTTP(w, r)
		})
	}
}
