# Chimera — Remaining Work Roadmap

> Status baseline: `master` @ `67ac422` (2026-11-28).
> Scope: everything between the current code and a shippable
> "Multi-Agent Research & Automation Platform" v1.

This roadmap is the index for the specs in `docs/specs/`. Each spec is
implementation-ready: goal, non-goals, current state with file references,
design, API/data changes, tests, acceptance criteria, and a checklist.

---

## 1. Current state at a glance

| Area | State | Evidence |
|---|---|---|
| Proto contract | ✅ Done | `proto/ai_core/v1/ai_core.proto` — 6 RPCs |
| AI Core (Python) | ✅ Core done | gRPC server, chat/stream/history, ingest → chunk → pgvector, RAG query, health |
| Worker (Go) | ✅ Core done | auth, sessions, chat, ingestion, query, CORS, validation, migrations |
| Ingestion pipeline | ✅ Done | 7 extractors + URL fetch + SSRF guards + dedup + golden tests |
| Client (Astro) | ❌ Not started | `client/src/pages/index.astro` is the Astro starter |
| AuthN | ✅ Basic | token issue/validate/refresh/logout |
| AuthZ | ⚠️ Unsafe | token validated but identity discarded; IDOR on sessions/chat/ingest/query |
| RAG-grounded chat | ❌ Not wired | `Chat` never retrieves; `/query` is a separate non-streaming call |
| Session/document lifecycle | ❌ Missing | no delete/rename/cascade; no document listing |
| Observability | ❌ Missing | static `/health`, no request IDs/logging/metrics |
| Docker / CI | ❌ Missing | no `Dockerfile`, no `.github/` |
| API docs | ⚠️ Partial | README drift (`services/` vs `server/`), no OpenAPI |
| Tests | ⚠️ Partial | Go/Python unit + some integration; no client/E2E/security/load |
| Agents & automation | ❌ Not started | product name promises it; code is single-agent RAG chat |

---

## 2. Gap summary

### 2.1 Blocking correctness & safety
- **IDOR**: any authenticated user can list/read any session's history, ingest
  into any session, query any session's vectors, and read any ingest job.
  See `server/worker/internal/middleware/auth.go:44` (identity dropped),
  `server/worker/internal/handler/ingest.go:90` (`X-User-Id` trusted),
  `server/worker/internal/handler/session.go:54`,
  `server/worker/internal/handler/chat.go:47`,
  `server/worker/internal/handler/query.go:24`.
- **Chat is not grounded**: `server/ai-core/app/grpc/server.py:44` sends raw
  history to the LLM; retrieval only happens in `QueryRAG`
  (`server/ai-core/app/grpc/server.py:198`). There is no citation stream.
- **No lifecycle**: deleting a session/user leaves vectors, chat history, and
  jobs behind. No `DELETE` routes at all (`server/worker/internal/routes/routes.go`).

### 2.2 Product completeness
- **Client**: auth, chat, ingestion dashboard, query UI, settings — all absent.
- **Agents/automation**: no planner, tools, workflows, schedules, or runs.

### 2.3 Operability
- No container images, compose stack, CI, lint gates, request logs, metrics,
  readiness probes, or API contract.

---

## 3. Phases and priority

| Phase | Theme | Specs | Exit criteria |
|---|---|---|---|
| **P0** | Safety + contract | `01-authz-security`, `07-api-contract` | Two users are fully isolated; OpenAPI published; error/pagination conventions frozen |
| **P1** | Core product | `02-grounded-chat`, `03-client-app` | Chat streams answers grounded in the session's documents with citations; a usable web app ships |
| **P2** | Lifecycle + operability | `04-data-lifecycle`, `05-observability-ops`, `06-ci-docker` | Delete/cascade works; `docker compose up` runs the stack; CI is green |
| **P3** | Hardening + quality | `08-ai-core-hardening`, `09-testing-e2e` | Config-safe embeddings, resilient LLM calls, E2E + security + load tests in CI |
| **P4** | Vision | `10-agents-automation` | A research workflow and a scheduled automation run end-to-end |

Recommended order:

```mermaid
flowchart LR
  SEC[01 AuthZ/Security] --> CHAT[02 Grounded chat]
  API[07 API contract] --> UI[03 Client app]
  SEC --> UI
  CHAT --> UI
  UI --> LIFE[04 Lifecycle]
  SEC --> LIFE
  LIFE --> OPS[05 Observability]
  OPS --> CI[06 CI/Docker]
  CI --> AI[08 AI Core hardening]
  CI --> TEST[09 Testing/E2E]
  AI --> AGENT[10 Agents/Automation]
  TEST --> AGENT
```

> The client can start against the current API, but the auth changes in `01`
> alter request semantics (user comes from the token, not the body). Land `01`
> first to avoid rework.

---

## 4. Backlog (IDs used by the specs)

### P0 — Safety & contract
- `SEC-01` Put authenticated identity in request context; remove `X-User-Id` trust.
- `SEC-02` Enforce session ownership on session/chat/ingest/query/job routes.
- `SEC-03` Rate limits, body caps, security headers, prod CORS.
- `SEC-04` Harden token/refresh lifecycle and stop logging token prefixes.
- `SEC-05` Authenticate worker → AI Core gRPC.
- `API-01` OpenAPI 3.1 for the worker REST API.
- `API-02` Error catalog + pagination + idempotency conventions.
- `API-03` Fix module path (`services/worker` → `server/worker`) and README drift.

### P1 — Core product
- `CHAT-01` Add retrieval options to `ChatRequest` and `sources` to `ChatResponse` (additive proto).
- `CHAT-02` AI Core retrieves top-k, injects context, streams tokens + sources.
- `CHAT-03` Worker `/api/chat/stream` emits a stable SSE event schema (meta/token/done/error).
- `CHAT-04` Non-streaming `/api/chat` uses the same grounded path.
- `UI-01` Client foundation: env, API client, auth store, layouts, design system.
- `UI-02` Auth pages + guarded routes.
- `UI-03` Chat UI: sessions, history, streaming, markdown, citations, stop/regenerate.
- `UI-04` Ingestion dashboard: upload, URL fetch, job polling, errors.
- `UI-05` Query/RAG view with sources.
- `UI-06` Settings: profile, logout, logout-all.
- `UI-07` Client tests (Vitest + Playwright).

### P2 — Lifecycle & operability
- `LIFE-01` Session title/updated_at/archived migration + rename/pin.
- `LIFE-02` Delete session with cascade (vectors, history, jobs).
- `LIFE-03` Track doc IDs per job; delete job + its vectors.
- `LIFE-04` List documents for a session.
- `LIFE-05` User deletion with full cascade; temp-file/retention cleanup.
- `OPS-01` Request ID + structured access logs + panic recovery.
- `OPS-02` `/health` (liveness) and `/ready` (DB + gRPC + AI Core).
- `OPS-03` Prometheus metrics (HTTP, gRPC, ingest queue/jobs).
- `OPS-04` Startup config validation and graceful drain of ingest jobs.
- `CI-01` Dockerfiles + `docker-compose.yml` (pgvector, ai-core, worker, client, migrations).
- `CI-02` Makefile / task runner.
- `CI-03` GitHub Actions: Go, Python, client, proto, security, docker build.
- `CI-04` Pre-commit hooks.

### P3 — Hardening & quality
- `AI-01` Embedding dimension from config; verify against existing table.
- `AI-02` Versioned migrations for `rag_vec` / `chat_history`.
- `AI-03` gRPC interceptors: logging, request ID, auth, timeouts, health, reflection.
- `AI-04` LLM resilience: timeouts, retries, fallback, token budget.
- `AI-05` Retrieval quality: configurable k, score threshold, optional rerank/MMR/hybrid.
- `AI-06` Ingest idempotency and partial-failure semantics.
- `AI-07` gRPC status codes + structured logs.
- `AI-08` Remove unused FastAPI (or add a REST gateway deliberately).
- `TEST-01` Go repo integration tests (testcontainers/compose).
- `TEST-02` Python integration tests (pgvector, mocked LLM).
- `TEST-03` Contract tests (proto breaking, OpenAPI, SSE schema).
- `TEST-04` Security tests (IDOR matrix, SSRF, upload fuzz, auth throttle).
- `TEST-05` Load tests (chat stream, upload).
- `TEST-06` CI coverage gates.

### P4 — Vision
- `AGENT-01` Agent runtime + tool registry.
- `AGENT-02` Orchestrator (planner → researcher → writer → critic) with budgets.
- `AGENT-03` Research workflow with citations and saved reports.
- `AGENT-04` Automation: schedules, triggers, runs, run history.
- `AGENT-05` Agent/workflow/run UI.

---

## 5. Global definition of done

A phase is done only when all of the following hold:

1. `go vet ./...`, `go test -race ./...` clean in `server/worker`.
2. `ruff check`, `pytest` clean in `server/ai-core`.
3. `bun run build` and client tests clean in `client`.
4. `docker compose up` brings the full stack to a working state from a clean
   checkout + `.env`.
5. OpenAPI validates and matches registered routes.
6. New/changed endpoints have ownership tests proving cross-user isolation.
7. No secrets in git; `.env.example` documents every required variable.
8. Logs contain `request_id`, `user_id`, `session_id`, `job_id` where relevant,
   and never contain tokens or file content.
9. README quickstart works verbatim.

---

## 6. Open decisions (resolve before/within P0)

| ID | Decision | Options | Recommendation |
|---|---|---|---|
| D1 | Browser token storage | `localStorage` vs memory + httpOnly cookie (BFF) | MVP: memory + `sessionStorage`; P2: httpOnly cookie via worker BFF |
| D2 | Grounded chat placement | Worker orchestrates QueryRAG→Chat vs AI Core retrieves inside Chat | AI Core retrieves inside `ChatStream` (one LLM call, sources in stream) |
| D3 | AI Core transport | gRPC only vs add REST | gRPC only; browser talks to worker |
| D4 | Worker ↔ AI Core auth | network isolation vs shared-secret metadata vs mTLS | shared-secret metadata now, mTLS later |
| D5 | Vector dimension | hardcoded 2048 vs env + startup verification | env `EMBED_DIM`, verify table on boot |
| D6 | Multi-tenancy | single-tenant vs per-user isolation | per-user isolation (already modeled by `sessions.user_id`) |
| D7 | Deployment target | compose on a VM vs Kubernetes | compose for v1; K8s manifests later |
| D8 | Session deletion semantics | soft delete vs hard delete | hard delete with explicit confirmation; soft delete later if needed |

---

## 7. Spec index

- [`01-authz-security.md`](specs/01-authz-security.md)
- [`02-grounded-chat.md`](specs/02-grounded-chat.md)
- [`03-client-app.md`](specs/03-client-app.md)
- [`04-data-lifecycle.md`](specs/04-data-lifecycle.md)
- [`05-observability-ops.md`](specs/05-observability-ops.md)
- [`06-ci-docker.md`](specs/06-ci-docker.md)
- [`07-api-contract.md`](specs/07-api-contract.md)
- [`08-ai-core-hardening.md`](specs/08-ai-core-hardening.md)
- [`09-testing-e2e.md`](specs/09-testing-e2e.md)
- [`10-agents-automation.md`](specs/10-agents-automation.md)
