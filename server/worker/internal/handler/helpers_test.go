package handler

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/imrishabk/chimera/services/worker/internal/config"
)

func testIngestConfig() config.IngestConfig {
	return config.DefaultIngestConfig()
}

// withChiParam simulates chi's URL parameters for direct handler tests.
func withChiParam(r *http.Request, key, value string) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add(key, value)
	return r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
}
