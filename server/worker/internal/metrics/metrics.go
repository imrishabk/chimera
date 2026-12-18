// Package metrics holds the worker's Prometheus collectors (spec 05, OPS-03).
//
// Labels never include user, session or job IDs: HTTP routes are chi
// patterns (e.g. /api/ingestion/{jobId}), so cardinality stays bounded.
package metrics

import (
	"crypto/subtle"
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Registry is private to the worker so tests and multiple instances in one
// process do not collide with the global default registry.
var Registry = prometheus.NewRegistry()

var (
	HTTPRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "chimera_http_requests_total",
		Help: "HTTP requests handled, by method, route pattern and status code.",
	}, []string{"method", "route", "status"})

	HTTPDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "chimera_http_request_duration_seconds",
		Help:    "HTTP request latency by method and route pattern.",
		Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60},
	}, []string{"method", "route"})

	HTTPInFlight = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "chimera_http_in_flight",
		Help: "HTTP requests currently being served.",
	})

	IngestJobs = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "chimera_ingest_jobs_total",
		Help: "Ingest job status transitions.",
	}, []string{"status"})

	IngestQueueDepth = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "chimera_ingest_queue_depth",
		Help: "Upload/URL jobs queued or processing in this worker.",
	})

	IngestDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "chimera_ingest_duration_seconds",
		Help:    "Time to process an ingest job, by outcome.",
		Buckets: []float64{0.1, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300, 600},
	}, []string{"status"})

	GRPCRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "chimera_grpc_requests_total",
		Help: "Worker to AI Core gRPC calls, by method and status code.",
	}, []string{"method", "code"})

	GRPCDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "chimera_grpc_request_duration_seconds",
		Help:    "Worker to AI Core gRPC latency (unary calls; streams until close).",
		Buckets: []float64{0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300},
	}, []string{"method"})

	ChatStreamsActive = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "chimera_chat_streams_active",
		Help: "Chat answer streams currently open.",
	})
)

func init() {
	Registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		HTTPRequests, HTTPDuration, HTTPInFlight,
		IngestJobs, IngestQueueDepth, IngestDuration,
		GRPCRequests, GRPCDuration,
		ChatStreamsActive,
	)
}

// Handler serves the registry in the Prometheus text format. When token is
// non-empty the request must carry "Authorization: Bearer <token>".
func Handler(token string) http.Handler {
	h := promhttp.HandlerFor(Registry, promhttp.HandlerOpts{})
	if token == "" {
		return h
	}
	want := "Bearer " + token
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("Authorization")
		if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="metrics"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
}
