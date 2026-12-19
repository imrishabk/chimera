package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"charm.land/log/v2"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"

	"github.com/imrishabk/chimera/server/worker/internal/database"
	grpcclient "github.com/imrishabk/chimera/server/worker/internal/grpc/client"
	"github.com/imrishabk/chimera/server/worker/internal/handler"
	"github.com/imrishabk/chimera/server/worker/internal/metrics"
	"github.com/imrishabk/chimera/server/worker/internal/middleware"
	"github.com/imrishabk/chimera/server/worker/internal/repo"
	"github.com/imrishabk/chimera/server/worker/internal/routes"
	"github.com/imrishabk/chimera/server/worker/internal/service"
)

func init() {
	// .env is a developer convenience only. Containers and production
	// deployments inject configuration through the process environment, so a
	// missing .env must not be fatal.
	_ = godotenv.Load("../../.env")
}

func main() {
	healthcheck := flag.Bool("healthcheck", false, "probe the local /health endpoint and exit 0 (healthy) or 1 (unhealthy)")
	flag.Parse()

	if *healthcheck {
		os.Exit(runHealthcheck())
	}

	pool, err := createDatabasePool()
	if err != nil {
		log.Fatal("Failed to connect to database", "error", err)
	}
	defer pool.Close()
	log.Info("Successfully created database pool")

	grpcClient, err := createGRPCClient()
	if err != nil {
		grpcClient = nil
		log.Fatal("AI Core gRPC not available", "error", err)
	}
	defer func() {
		if err := grpcClient.Close(); err != nil {
			log.Warn("Error while closing GRPC Client", "error", err)
		}
	}()
	log.Info("Successfully created GRPC client")

	srv := initializeServer(pool, grpcClient)
	log.Info("Starting server", "addr", srv.Addr, "db_connected", true)
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal("failed to start server", "error", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	sig := <-quit

	log.Info("Signal received to shutdown server", "signal", sig)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		log.Fatal("forced shutdown", "error", err)
	}
	log.Info("Server shutdown gracefully", "error", nil)
}

func initializeServer(pool *pgxpool.Pool, grpcClient *grpcclient.Client) *http.Server {
	repositories := repo.New(pool)

	services := service.NewServices(repositories)
	if grpcClient != nil {
		rag := service.NewRAGService(grpcClient)
		services.RAG = rag
		services.IngestJob = service.NewIngestJobService(repositories.IngestJob, rag)
	}
	// Agents (spec 10). A nil client keeps the routes up (history stays
	// readable) while new runs report that AI Core is unavailable.
	var agentClient service.AgentClient
	if grpcClient != nil {
		agentClient = grpcClient
	}
	agents := service.NewAgentService(repositories.Agent, services.Chat, agentClient)
	services.Agent = agents
	agents.RecoverInterrupted(context.Background())
	// The scheduler lives for the process lifetime, like session cleanup.
	go agents.RunScheduler(context.Background(), 30*time.Second)

	handlers := handler.NewHandlers(services)
	handlers.Ready = handler.NewReadyHandler(!isProduction(), readinessChecks(pool, grpcClient)...)

	r := chi.NewRouter()
	// Order matters: request ID first, then the access log/metrics, then
	// panic recovery so a recovered 500 is still logged and counted.
	r.Use(middleware.RequestID, middleware.Observe, middleware.Recover)

	// Prometheus metrics live outside /api so the client's /api reverse proxy
	// never exposes them. Set METRICS_TOKEN to require a bearer token.
	metricsToken := os.Getenv("METRICS_TOKEN")
	if metricsToken == "" && isProduction() {
		log.Warn("METRICS_TOKEN is not set; /metrics is unauthenticated. Keep the worker port private.")
	}
	r.Method(http.MethodGet, "/metrics", metrics.Handler(metricsToken))

	r.HandleFunc("/", defaultRoute)
	// /api/v1 is canonical (spec 07). /api serves the same router instance,
	// so rate limiters are shared, and marks responses deprecated.
	api := routes.Configure(services, handlers)
	r.Mount("/api/v1", api)
	r.With(middleware.DeprecatedPrefix("/api/v1")).Mount("/api", api)

	log.Info("Registering Routes")
	err := chi.Walk(r, func(method, route string, handler http.Handler, middlewares ...func(http.Handler) http.Handler) error {
		log.Info("\t",
			"method", method,
			"route", route,
			"middlewares", len(middlewares),
		)
		return nil
	})
	if err != nil {
		log.Error("failed to walk through logs", "error", err)
	} else {
		log.Info("Successfully registered all routes")
	}

	srv := &http.Server{
		Addr:    httpAddr(),
		Handler: middleware.CORS(r),
	}
	return srv
}

func isProduction() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production")
}

// readinessChecks probes the dependencies a request needs: the database and
// AI Core. AI Core being down makes the worker not ready, not dead.
func readinessChecks(pool *pgxpool.Pool, grpcClient *grpcclient.Client) []handler.ReadinessCheck {
	return []handler.ReadinessCheck{
		{
			Name:    "db",
			Timeout: time.Second,
			Fn: func(ctx context.Context) error {
				if pool == nil {
					return errors.New("database pool not initialised")
				}
				return pool.Ping(ctx)
			},
		},
		{
			Name:    "ai_core",
			Timeout: 2 * time.Second,
			Fn: func(ctx context.Context) error {
				if grpcClient == nil {
					return errors.New("AI Core client not configured")
				}
				resp, err := grpcClient.Health(ctx)
				if err != nil {
					return err
				}
				if resp.GetStatus() != "healthy" {
					return fmt.Errorf("AI Core reports %q", resp.GetStatus())
				}
				return nil
			},
		},
	}
}

// httpAddr returns the listen address for the HTTP server.
// HTTP_ADDR defaults to :8000 for backwards compatibility.
func httpAddr() string {
	if addr := os.Getenv("HTTP_ADDR"); addr != "" {
		return addr
	}
	return ":8000"
}

// runHealthcheck performs a single liveness probe against the local worker.
// It exists because the distroless runtime image has no curl or wget.
//
// It deliberately probes liveness (/api/health), not readiness: an AI Core
// outage should take the worker out of rotation via /api/ready, not restart
// a healthy process.
func runHealthcheck() int {
	client := &http.Client{Timeout: 3 * time.Second}
	urls := []string{healthcheckURL(), healthcheckURLForPath("/api/health")}

	for _, url := range urls {
		resp, err := client.Get(url) //nolint:noctx // short-lived probe with its own timeout
		if err != nil {
			fmt.Fprintf(os.Stderr, "healthcheck: GET %s: %v\n", url, err)
			continue
		}
		status := resp.StatusCode
		_ = resp.Body.Close()
		if status == http.StatusOK {
			return 0
		}
		fmt.Fprintf(os.Stderr, "healthcheck: GET %s: status %d\n", url, status)
	}
	return 1
}

// healthcheckURL builds the probe URL from HTTP_ADDR, normalising wildcard
// bind addresses (":8000", "0.0.0.0:8000", "[::]:8000") to loopback.
func healthcheckURL() string {
	return healthcheckURLForPath("/health")
}

func healthcheckURLForPath(path string) string {
	addr := httpAddr()
	switch {
	case strings.HasPrefix(addr, ":"):
		addr = "127.0.0.1" + addr
	case strings.HasPrefix(addr, "0.0.0.0:"):
		addr = "127.0.0.1:" + strings.TrimPrefix(addr, "0.0.0.0:")
	case strings.HasPrefix(addr, "[::]:"):
		addr = "127.0.0.1:" + strings.TrimPrefix(addr, "[::]:")
	}
	return "http://" + addr + path
}

func createDatabasePool() (*pgxpool.Pool, error) {
	dbHost := os.Getenv("DB_HOSTNAME")
	dbPort := os.Getenv("DB_PORT")
	dbUser := os.Getenv("DB_USERNAME")
	dbPass := os.Getenv("DB_PASSWORD")
	dbName := os.Getenv("DB_DATABASE")

	if dbHost == "" {
		dbHost = "127.0.0.1"
	}
	if dbPort == "" {
		dbPort = "5432"
	}
	log.Info("Creating database pool on", "host", dbHost, "port", dbPort, "database", dbName)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	connString := fmt.Sprintf("postgresql://%s:%s@%s:%s/%s",
		dbUser, dbPass, dbHost, dbPort, dbName)
	pool, err := database.NewPostgresConnectionPool(ctx, connString)
	return pool, err
}

func createGRPCClient() (*grpcclient.Client, error) {
	grpcHost := os.Getenv("GRPC_AI_HOST")
	log.Info("Creating GRPC client on", "host", grpcHost)
	grpcClient, grpcErr := grpcclient.NewClient(grpcHost)
	return grpcClient, grpcErr
}

func defaultRoute(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	//There is no point in checking error of w.Write()
	//nolint:errcheck
	w.Write([]byte(`<body style="background:#1e1e1e;color:#d4d4d4"><pre>
		99 104 105 109 101 114 97

		██████╗██╗  ██╗██╗███╗   ███╗███████╗██████╗  █████╗
		██╔════╝██║  ██║██║████╗ ████║██╔════╝██╔══██╗██╔══██╗
		██║     ███████║██║██╔████╔██║█████╗  ██████╔╝███████║
		██║     ██╔══██║██║██║╚██╔╝██║██╔══╝  ██╔══██╗██╔══██║
		╚██████╗██║  ██║██║██║ ╚═╝ ██║███████╗██║  ██║██║  ██║
		╚═════╝╚═╝  ╚═╝╚═╝╚═╝     ╚═╝╚══════╝╚═╝  ╚═╝╚═╝  ╚═╝
		
		Welcome to chimera API.
		do visit 
		<a href="https://github.com/imrishabk/chimera">github</a>
		for more info.
		</pre></body>
		`))
}
