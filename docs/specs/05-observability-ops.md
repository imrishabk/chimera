# Spec 05 — Observability & Operations

**Priority:** P2
**Backlog IDs:** `OPS-01` … `OPS-04`
**Depends on:** `01-authz-security`, `04-data-lifecycle`
**Blocks:** `06-ci-docker` (healthchecks), `09-testing-e2e`

---

## 1. Goal

Make the system diagnosable and operable: every request traceable by ID,
structured logs with the right fields, real liveness/readiness probes, useful
metrics, validated configuration, and a shutdown that does not drop work.

## 2. Non-goals

- Full OpenTelemetry tracing across Go/Python (can be added later; request IDs
  are the v1 correlation mechanism).
- Hosted APM/Sentry integration.
- Multi-region/high-availability design.

---

## 3. Current state

- `GET /health` is a static `{"success":true,"status":"healthy"}` and does not
  check the DB or AI Core (`server/worker/internal/routes/routes.go:79`).
- No request IDs, no access logs, no panic recovery.
- Logging is ad hoc `charm.land/log/v2` calls; `middleware/auth.go:52` logs a
  token prefix.
- AI Core `Health` checks the DB (`server/ai-core/app/grpc/server.py:255`) but
  is not registered as the standard gRPC health service; no metrics.
- Worker shutdown calls `srv.Shutdown`, but in-flight ingestion goroutines are
  not awaited (`cmd/worker/main.go:71`).
- Config is read with `os.Getenv` in several places; missing values surface as
  confusing runtime errors.

---

## 4. Request correlation (`OPS-01`)

Add `internal/middleware/requestid.go`:

```go
type ctxKey struct{}
func RequestID(next http.Handler) http.Handler
func ID(ctx context.Context) string
```

- Use incoming `X-Request-ID` if present and sane (≤128 chars), else generate a
  UUIDv7/ULID.
- Set it in context and echo `X-Request-ID` on the response.
- Pass it to AI Core as gRPC metadata `x-request-id`; Python logs it.
- Include it in every log line and in error responses (optional field
  `request_id`).

## 5. Access logging + recovery (`OPS-01`)

`internal/middleware/accesslog.go`:

- Wrap `ResponseWriter` to capture status and bytes; **preserve
  `http.Flusher`** so SSE still works.
- Log after the handler:
  ```
  method, route (chi pattern, not raw path), status, duration_ms, bytes,
  request_id, user_id, remote_ip, user_agent
  ```
- Do not log query strings that may contain tokens; redact `token`, `password`,
  `authorization`.
- Skip or sample `/health` and `/ready` (e.g. log only failures).
- Log level: 5xx error, 4xx warn (except expected 401/404 at debug), 2xx info.

`internal/middleware/recover.go`:

- Recover panics, log stack + request ID, return
  `500 {"success":false,"error":["internal server error"]}`.
- Do not expose the panic value.

## 6. Health & readiness (`OPS-02`)

Worker:

| Route | Semantics | Checks |
|---|---|---|
| `GET /health` | liveness | process is up; always 200 unless shutting down |
| `GET /ready` | readiness | DB `Ping` (1s), AI Core `Health` (2s) |

Response:

```json
{"success":true,"status":"ready","checks":{"db":"ok","ai_core":"ok"}}
```

- On failure: `503` with the failing check and a short reason.
- Do not call AI Core on every liveness probe (cheap only).
- Add `?verbose=1` for component details in non-production.

AI Core:
- Register the standard `grpc_health_v1` health service and set
  `SERVING`/`NOT_SERVING` from a DB check.
- Keep the custom `Health` RPC for version/timestamp.
- Add a small HTTP `/health` only if a load balancer requires it (optional;
  gRPC health is enough for compose).

## 7. Metrics (`OPS-03`)

Add `prometheus/client_golang` to the worker, expose `GET /metrics` (protected
by network policy or a bearer token in production; public in dev).

Metrics:

| Metric | Type | Labels |
|---|---|---|
| `chimera_http_requests_total` | counter | `method`, `route`, `status` |
| `chimera_http_request_duration_seconds` | histogram | `method`, `route` |
| `chimera_http_in_flight` | gauge | — |
| `chimera_ingest_jobs_total` | counter | `status` (`pending/processing/completed/failed`) |
| `chimera_ingest_queue_depth` | gauge | — |
| `chimera_ingest_duration_seconds` | histogram | `source_type` |
| `chimera_grpc_requests_total` | counter | `method`, `code` |
| `chimera_grpc_request_duration_seconds` | histogram | `method` |
| `chimera_chat_streams_active` | gauge | — |

Rules:
- Use the chi route pattern (`/api/ingestion/{jobId}`), never the raw path.
- Do not label by user/session/job ID (high cardinality).
- Instrument the gRPC client with an interceptor.
- Update ingest metrics in `processUpload` / `UpdateStatus`.
- AI Core: expose Prometheus via `prometheus_client` on a private port, or
  export through the worker later. v1: worker metrics are the priority.

Optional compose profile: Prometheus + Grafana with a starter dashboard
(request rate, p95 latency, ingest failures, queue depth).

## 8. Configuration validation (`OPS-04`)

Create a single `internal/config` loader used by `main.go`:

```go
type Config struct {
  HTTPAddr string
  DB       DBConfig
  GRPC     GRPCConfig
  Ingest   IngestConfig
  Auth     AuthConfig
  Log      LogConfig
}
func Load() (*Config, error) // returns all missing/invalid keys at once
```

- Required: `DB_HOSTNAME`, `DB_USERNAME`, `DB_PASSWORD`, `DB_DATABASE`,
  `GRPC_AI_HOST`.
- Validate: `USER_SESSION_TOKEN_BYTES >= 32`, `POOL_MAX_CONNECTION > 0`,
  upload limits > 0, `CORS_ALLOWED_ORIGINS` set when `APP_ENV=production`.
- Fail fast with a message like:
  `missing required env: DB_PASSWORD, GRPC_AI_HOST`.
- AI Core `Settings` already uses pydantic; add validators for
  `provider_api_key` (required unless a local model), `grpc_port`, `embed_dim`.
- Log the effective config at startup with secrets redacted.

## 9. Graceful shutdown (`OPS-04`)

Worker:
1. Stop accepting new connections (`srv.Shutdown`).
2. Stop accepting new ingest jobs (close a `draining` flag; return 503).
3. Wait for in-flight jobs with `sync.WaitGroup` / semaphore drain up to
   `SHUTDOWN_GRACE_SEC` (default 30).
4. Jobs still running: mark `failed` with `"server shutting down"` so they are
   visible, not stuck in `processing`.
5. Close the gRPC client and DB pool last.

AI Core:
- `server.stop(grace=SHUTDOWN_GRACE_SEC)` (default 10).
- Close the psycopg connection and PGEngine pool.
- Persist partial streamed replies (already done in `ChatStream`'s `finally`).

## 10. Logging standards

- Dev: human console; prod: JSON (`LOG_FORMAT=json`).
- Required fields where applicable: `request_id`, `user_id`, `session_id`,
  `job_id`, `route`, `status`, `duration_ms`, `error`.
- Never log: tokens, passwords, full file content, full prompts/answers.
  Log lengths and IDs instead.
- Use one logger instance; avoid `log.Fatal` inside request paths.
- Python: `structlog` with the same field names; bind `request_id` in the gRPC
  interceptor.

## 11. Runbook (short)

| Symptom | Check | Action |
|---|---|---|
| `/ready` 503, `db` fails | DB up? pool exhausted? | restart pool, check `pg_stat_activity` |
| `/ready` 503, `ai_core` fails | AI Core container/logs | restart AI Core, check provider key |
| Uploads 503 "queue full" | `chimera_ingest_queue_depth` | raise `INGEST_QUEUE_SIZE` or scale workers |
| Jobs stuck `processing` | worker restart? timeout? | `INGEST_WORKER_TIMEOUT_MIN`; requeue manually |
| Chat streams stall | AI Core/provider latency | check `chimera_grpc_request_duration_seconds`, provider status |
| Embedding dimension error | model changed | re-create `rag_vec` or set `EMBED_DIM` to match |
| 401 storm | token expiry/clock | check client refresh, server time |

## 12. Tests

- Request ID is generated/echoed and propagated to gRPC metadata.
- Access log captures status/bytes and preserves SSE flushing.
- Panic returns 500 JSON and logs a stack, not the panic value.
- `/ready` returns 503 when DB ping fails or AI Core is down (mocked).
- Metrics endpoint exposes expected metric names; route labels use patterns.
- Config loader reports all missing keys in one error.
- Shutdown marks in-flight jobs failed and waits.

## 13. Acceptance criteria

1. Every response carries `X-Request-ID`; the same ID appears in worker and
   AI Core logs.
2. `/ready` reflects DB and AI Core health; orchestrators can use it.
3. Prometheus scrapes worker metrics; no high-cardinality labels.
4. Startup fails fast with a clear message when config is missing.
5. A restart during ingestion does not leave jobs stuck in `processing`.
6. Logs never contain tokens, passwords, or document content.

## 14. Checklist

- [ ] Request ID middleware + gRPC metadata propagation
- [ ] Access log + response writer preserving `Flusher`
- [ ] Panic recovery
- [ ] `/health` + `/ready` with DB/gRPC checks
- [ ] `grpc_health_v1` in AI Core
- [ ] Prometheus metrics + `/metrics`
- [ ] Ingest metrics + queue depth
- [ ] Central config loader + validation
- [ ] Graceful drain + mark-stuck-jobs-failed
- [ ] Log format/redaction standards
- [ ] Optional Prometheus/Grafana compose profile
- [ ] Runbook in `docs/operations.md`
- [ ] Tests
