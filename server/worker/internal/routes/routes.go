package routes

import (
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"github.com/imrishabk/chimera/server/worker/internal/handler"
	"github.com/imrishabk/chimera/server/worker/internal/middleware"
	"github.com/imrishabk/chimera/server/worker/internal/service"
)

func Configure(svc *service.Services, handlers *handler.Handlers) chi.Router {
	r := chi.NewRouter()

	// "/session/list/" and "/session/list" are the same resource (spec 07 §6.4).
	r.Use(chimw.StripSlashes)

	r.Use(middleware.SecurityHeaders)
	r.Use(middleware.JSONContentType("/stream"))

	authMiddleware := middleware.AuthMiddlewareValidated(svc.Auth)

	// Rate limits are in-memory and per instance. Multi-instance deployments
	// need a shared backend (Redis) before these limits hold globally.
	limitsEnabled := envBool("RATE_LIMIT_ENABLED", true)
	authBurst := envInt("RATE_LIMIT_AUTH_BURST", 5)
	authIPLimiter := middleware.NewLimiter(envInt("RATE_LIMIT_AUTH_IP_PER_MIN", 5), authBurst)
	authUserLimiter := middleware.NewLimiter(envInt("RATE_LIMIT_AUTH_USERNAME_PER_MIN", 10), authBurst)
	chatLimiter := middleware.NewLimiter(
		envInt("RATE_LIMIT_CHAT_PER_MIN", 30),
		envInt("RATE_LIMIT_CHAT_BURST", 30),
	)
	ingestLimiter := middleware.NewLimiter(
		envInt("RATE_LIMIT_INGEST_PER_MIN", 10),
		envInt("RATE_LIMIT_INGEST_BURST", 10),
	)

	jsonOnly := middleware.MaxBodyBytes(jsonBodyLimit())
	limitAuthIP := authIPLimiter.Middleware(middleware.KeyByIP)
	limitAuthUser := authUserLimiter.Middleware(middleware.KeyByUsernameOrUser)
	limitChat := chatLimiter.Middleware(middleware.KeyByUser)
	limitIngest := ingestLimiter.Middleware(middleware.KeyByUser)
	if !limitsEnabled {
		noop := func(next http.Handler) http.Handler { return next }
		limitAuthIP, limitAuthUser, limitChat, limitIngest = noop, noop, noop, noop
	}

	authPreflight := withLimits(jsonOnly, limitAuthIP, limitAuthUser)

	// Idempotency-Key replay for ingest POSTs: 24h, bounded memory.
	idem := middleware.NewIdempotencyStore(24*time.Hour, 10000).Middleware

	r.Route("/auth", func(r chi.Router) {
		r.With(authPreflight).Method(http.MethodPost, "/register", handler.AppHandler(handlers.Auth.Register))
		r.With(authPreflight).Method(http.MethodPost, "/login", handler.AppHandler(handlers.Auth.Login))
		r.Group(func(r chi.Router) {
			r.Use(authMiddleware)
			r.Use(jsonOnly)
			r.Method(http.MethodGet, "/me", handler.AppHandler(handlers.Auth.Me))
			r.Method(http.MethodPut, "/{userId}", handler.AppHandler(handlers.Auth.UpdateUser))
			r.Method(http.MethodDelete, "/{userId}", handler.AppHandler(handlers.Auth.DeleteUser))
			// Refresh is rate limited per IP and per authenticated user.
			r.With(limitAuthIP, limitAuthUser).Method(http.MethodPost, "/refresh", handler.AppHandler(handlers.Auth.Refresh))
			r.Method(http.MethodPost, "/logout", handler.AppHandler(handlers.Auth.Logout))
			r.Method(http.MethodPost, "/logout/all", handler.AppHandler(handlers.Auth.LogoutAll))
		})
	})

	r.Route("/session", func(r chi.Router) {
		r.Use(authMiddleware)
		r.Use(jsonOnly)
		r.Method(http.MethodPost, "/", handler.AppHandler(handlers.Session.Create))
		// Canonical form: the user comes from the token.
		r.Method(http.MethodGet, "/list", handler.AppHandler(handlers.Session.List))
		// Deprecated: kept for one release; rejects a userId that is not the caller.
		r.Method(http.MethodGet, "/list/{userId}", handler.AppHandler(handlers.Session.List))
		r.Method(http.MethodGet, "/{sessionId}", handler.AppHandler(handlers.Session.Get))
		r.Method(http.MethodPatch, "/{sessionId}", handler.AppHandler(handlers.Session.Update))
		r.Method(http.MethodDelete, "/{sessionId}", handler.AppHandler(handlers.Session.Delete))
		r.Method(http.MethodGet, "/{sessionId}/documents", handler.AppHandler(handlers.Session.Documents))
	})

	r.Route("/chat", func(r chi.Router) {
		r.Use(authMiddleware)
		r.With(limitChat, jsonOnly).Method(http.MethodPost, "/", handler.AppHandler(handlers.Chat.Send))
		r.With(limitChat, jsonOnly).Method(http.MethodPost, "/stream", handler.AppHandler(handlers.Chat.Stream))
		r.Method(http.MethodGet, "/", handler.AppHandler(handlers.Chat.List))
	})

	r.Route("/ingestion", func(r chi.Router) {
		r.Use(authMiddleware)
		if handlers.Ingest != nil {
			r.With(limitIngest, jsonOnly).Method(http.MethodPost, "/", handler.AppHandler(handlers.Ingest.Push))
			// Multipart uploads enforce their own limits in the handler.
			r.With(limitIngest, idem).Method(http.MethodPost, "/upload", handler.AppHandler(handlers.Ingest.Upload))
			r.With(limitIngest, jsonOnly, idem).Method(http.MethodPost, "/fetch", handler.AppHandler(handlers.Ingest.FetchURLs))
			r.Method(http.MethodGet, "/{jobId}", handler.AppHandler(handlers.Ingest.Get))
			r.Method(http.MethodDelete, "/{jobId}", handler.AppHandler(handlers.Ingest.Delete))
			r.Method(http.MethodGet, "/list/{sessionId}", handler.AppHandler(handlers.Ingest.List))
		} else {
			r.With(jsonOnly).Method(http.MethodPost, "/", handler.AppHandler(func(w http.ResponseWriter, r *http.Request) error {
				w.WriteHeader(http.StatusServiceUnavailable)
				//nolint:errcheck
				w.Write([]byte(`{"success":false,"error":["ingestion service unavailable — AI Core not connected"]}`))
				return nil
			}))
		}
	})

	r.Group(func(r chi.Router) {
		r.Use(authMiddleware)
		r.Use(jsonOnly)
		if handlers.Query != nil {
			r.Method(http.MethodPost, "/query", handler.AppHandler(handlers.Query.Submit))
		} else {
			r.Method(http.MethodPost, "/query", handler.AppHandler(func(w http.ResponseWriter, r *http.Request) error {
				w.WriteHeader(http.StatusServiceUnavailable)
				//nolint:errcheck
				w.Write([]byte(`{"success":false,"error":["query service unavailable — AI Core not connected"]}`))
				return nil
			}))
		}
	})

	// Agents (spec 10): runs, artifacts, schedules. Owner-scoped.
	if handlers.Agent != nil {
		a := handlers.Agent
		limitRuns := limitChat // starting a run is LLM-heavy, like chat
		r.Group(func(r chi.Router) {
			r.Use(authMiddleware)
			r.With(limitRuns, jsonOnly).Method(http.MethodPost, "/runs", handler.AppHandler(a.StartRun))
			r.Method(http.MethodGet, "/runs", handler.AppHandler(a.ListRuns))
			r.Method(http.MethodGet, "/runs/{runId}", handler.AppHandler(a.GetRun))
			r.With(jsonOnly).Method(http.MethodPost, "/runs/{runId}/cancel", handler.AppHandler(a.CancelRun))
			r.Method(http.MethodGet, "/runs/{runId}/events", handler.AppHandler(a.Events))
			r.Method(http.MethodGet, "/artifacts", handler.AppHandler(a.ListArtifacts))
			r.Method(http.MethodGet, "/artifacts/{artifactId}", handler.AppHandler(a.GetArtifact))
			r.Method(http.MethodDelete, "/artifacts/{artifactId}", handler.AppHandler(a.DeleteArtifact))
			r.With(jsonOnly).Method(http.MethodPost, "/schedules", handler.AppHandler(a.CreateSchedule))
			r.Method(http.MethodGet, "/schedules", handler.AppHandler(a.ListSchedules))
			r.With(jsonOnly).Method(http.MethodPatch, "/schedules/{scheduleId}", handler.AppHandler(a.UpdateSchedule))
			r.Method(http.MethodDelete, "/schedules/{scheduleId}", handler.AppHandler(a.DeleteSchedule))
		})
	}

	// Readiness (public, cheap to call): DB + AI Core.
	if handlers.Ready != nil {
		r.Method(http.MethodGet, "/ready", handlers.Ready)
	}

	// Health Route (public)
	r.Method(http.MethodGet, "/health", handler.AppHandler(func(w http.ResponseWriter, r *http.Request) error {
		w.WriteHeader(http.StatusOK)
		//nolint:errcheck
		w.Write([]byte(`{"success":true,"status":"healthy"}`))
		return nil
	}))

	return r
}

// withLimits composes chi middlewares for a single route.
func withLimits(mws ...func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		for i := len(mws) - 1; i >= 0; i-- {
			next = mws[i](next)
		}
		return next
	}
}

func jsonBodyLimit() int64 {
	mb := envInt("MAX_JSON_BODY_MB", 1)
	if mb <= 0 {
		mb = 1
	}
	return int64(mb) << 20
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}

func envBool(key string, def bool) bool {
	if v := os.Getenv(key); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return def
}
