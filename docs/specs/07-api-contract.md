# Spec 07 — API Contract, Versioning & Documentation

**Priority:** P0 (contract) / P1 (docs)
**Backlog IDs:** `API-01` … `API-03`
**Depends on:** `01-authz-security` (final auth semantics)
**Blocks:** `03-client-app`, `06-ci-docker` (OpenAPI lint), `09-testing-e2e`

---

## 1. Goal

Freeze and document the HTTP contract so the client, tests, and future agents
build against a stable interface. Publish an OpenAPI 3.1 spec, an error catalog,
pagination/idempotency conventions, and a route inventory that CI checks for
drift.

## 2. Non-goals

- Public developer platform / API keys for third parties.
- GraphQL.
- Generated server stubs (the spec is documentation + validation, not codegen
  for handlers in v1).

---

## 3. Current state

- Routes are defined in `server/worker/internal/routes/routes.go`; there is no
  OpenAPI file.
- Envelope: `{"success":true,"data":...}` and
  `{"success":false,"error":["..."]}` (`internal/model/response.go`).
- Errors are sentinel values in `internal/errors/response_error.go`; status
  mapping in `errors.go`.
- List endpoints return bare arrays (`session/list`, `ingestion/list`, chat
  history) with no pagination metadata.
- README references `services/worker` but the directory is now `server/worker`;
  `go.mod` still says `github.com/imrishabk/chimera/services/worker`.
- No `GET /auth/me`; the client cannot resolve the current user without
  decoding the token (which is opaque).
- No documented SSE schema.

---

## 4. Versioning (`API-01`)

- Introduce `/api/v1/*` as the canonical prefix.
- Keep `/api/*` mounted to the same router for one release, marked deprecated in
  docs and with a `Deprecation: true` response header.
- Breaking changes require a new `/api/v2`; additive fields are allowed in v1.
- Proto: additive fields only; `buf breaking` enforces it.

Implementation: mount `routes.Configure` twice (`/api` and `/api/v1`) or add a
small middleware that rewrites the prefix. Prefer mounting twice to keep chi
route patterns accurate for metrics.

---

## 5. OpenAPI (`API-01`)

Create `docs/openapi.yaml` (OpenAPI 3.1). Structure:

```
openapi: 3.1.0
info: { title: Chimera API, version: 1.0.0 }
servers: [{ url: http://localhost:8000/api/v1 }]
security: [{ bearerAuth: [] }]
components:
  securitySchemes: { bearerAuth: { type: http, scheme: bearer } }
  schemas: APIResponse, APIError, User, Session, ChatMessage, IngestJob,
           DocumentSummary, Source, QueryResult, SSEMeta, SSEToken, SSEDone, SSEError
paths: ...
```

Requirements:
- Every route below has a path, method, auth requirement, request schema,
  response schema, and at least one error response.
- SSE endpoints document `text/event-stream` and the event payloads.
- Multipart upload documents fields, limits, and `413`/`503`.
- Examples use realistic values (UUIDs, statuses).
- `spectral lint docs/openapi.yaml` is a CI gate.

### 5.1 Route inventory (target)

| Method | Path | Auth | Ownership | Notes |
|---|---|---|---|---|
| POST | `/auth/register` | public | — | 200 user |
| POST | `/auth/login` | public | — | 200 `{token}` |
| POST | `/auth/refresh` | bearer | self | rotates token |
| POST | `/auth/logout` | bearer | self | idempotent |
| POST | `/auth/logout/all` | bearer | self | all devices |
| GET | `/auth/me` | bearer | self | **new** |
| PUT | `/auth/{userId}` | bearer | self | profile/password |
| DELETE | `/auth/{userId}` | bearer | self | **new**, cascade |
| POST | `/session` | bearer | self | create |
| GET | `/session/list` | bearer | self | **new canonical** |
| GET | `/session/list/{userId}` | bearer | self | deprecated |
| GET | `/session/{sessionId}` | bearer | owner | |
| PATCH | `/session/{sessionId}` | bearer | owner | **new**, title |
| DELETE | `/session/{sessionId}` | bearer | owner | **new**, cascade |
| GET | `/session/{sessionId}/documents` | bearer | owner | **new** |
| POST | `/chat` | bearer | session owner | grounded, non-stream |
| POST | `/chat/stream` | bearer | session owner | SSE |
| GET | `/chat?session_id=` | bearer | session owner | history |
| POST | `/ingestion` | bearer | session owner | JSON push |
| POST | `/ingestion/upload` | bearer | session owner | multipart |
| POST | `/ingestion/fetch` | bearer | session owner | URL fetch |
| GET | `/ingestion/{jobId}` | bearer | job owner | |
| GET | `/ingestion/list/{sessionId}` | bearer | session owner | |
| DELETE | `/ingestion/{jobId}` | bearer | job owner | **new** |
| POST | `/query` | bearer | session owner | one-off RAG |
| GET | `/health` | public | — | liveness |
| GET | `/ready` | public | — | readiness (**new**) |
| GET | `/metrics` | restricted | — | Prometheus (**new**) |

---

## 6. Conventions (`API-02`)

### 6.1 Envelope

Success:

```json
{ "success": true, "data": { } }
```

Error:

```json
{ "success": false, "error": ["human readable message"] }
```

- `error` is always an array of strings; clients render them in order.
- Do not include stack traces, SQL, or internal paths.
- Add optional `request_id` at the top level for support:
  `{"success":false,"error":[...],"request_id":"..."}` (additive).

### 6.2 Pagination

For list endpoints, keep backward compatibility by adding `meta`:

```json
{
  "success": true,
  "data": [ ... ],
  "meta": { "limit": 20, "offset": 0, "has_more": true, "total": 42 }
}
```

- Query params: `limit` (default 20, max 100), `offset` (default 0).
- `total` is optional (expensive); include when cheap.
- New endpoints must support pagination from day one.

### 6.3 Idempotency

- Uploads already dedup by `(session_id, checksum)`. Additionally accept
  `Idempotency-Key: <uuid>` on `POST /ingestion/upload` and
  `POST /ingestion/fetch`; store key + response hash for 24h and return the
  original response on replay.
- `DELETE` endpoints are idempotent: deleting an already-deleted resource
  returns `204` (or `404` consistently — choose 204 for retries).
- `POST /auth/logout` is idempotent.

### 6.4 Content types & sizes

- JSON: `application/json`; max 1 MiB.
- Upload: `multipart/form-data`; limits from env.
- SSE: `text/event-stream`; `Cache-Control: no-cache`.
- All timestamps RFC 3339 UTC.
- IDs are UUID strings.
- Normalize trailing slashes: today `POST /session/` and `POST /session` can
  differ because chi registers the former. Add `middleware.RedirectSlashes` or
  register both so `/session`, `/chat`, and `/ingestion` behave identically.

### 6.5 Error catalog

| HTTP | When | Example message |
|---|---|---|
| 400 | invalid body/param/query, validation | `session_id: this field is required` |
| 401 | missing/invalid/expired token, bad login | `invalid token` |
| 403 | authenticated but forbidden (rare; prefer 404) | `forbidden` |
| 404 | not found or not owned | `session not found` |
| 409 | duplicate username/email, identical ingest | `email already registered` |
| 413 | file/request too large | `file exceeds per-file size limit` |
| 429 | rate limit | `too many requests` |
| 500 | unexpected | `internal server error` |
| 502 | AI Core/upstream failure | `failed to send request to ingestion service` |
| 503 | AI Core unavailable, queue full, not ready | `ingestion queue full, try again later` |

Document retryability: 429/502/503 are retryable with backoff; 4xx others are
not.

### 6.6 SSE schema

```
event: meta
data: {"session_id":"...","sources":[{"content":"...","metadata":{"source":"...","doc_id":"...","page_title":"..."},"score":0.82}]}

data: {"token":"...","content":"...","role":"assistant","done":false,"session_id":"..."}

event: warning
data: {"warning":"retrieval unavailable; answering without sources"}

event: done
data: {"done":true,"session_id":"..."}

event: error
data: {"error":"..."}
```

- `meta` is always first.
- Terminal event is `done` or `error`.
- Clients must ignore unknown events/fields.

---

## 7. Documentation (`API-03`)

### 7.1 README rewrite

Replace the current README with:

1. What Chimera is (one paragraph) + a screenshot/GIF placeholder.
2. Architecture diagram (Mermaid) showing client → worker → AI Core → Postgres/pgvector.
3. Quickstart: prerequisites, `.env`, `docker compose up`, URLs, demo flow.
4. Local development without Docker (Go, uv, bun).
5. API summary table + link to OpenAPI.
6. Configuration table (every env var, default, required).
7. Testing commands.
8. Troubleshooting (links to `docs/operations.md`).
9. Project layout.
10. License/contributing links.

### 7.2 Additional docs

- `docs/architecture.md` — components, request flows (chat, ingest, delete),
  data ownership, failure modes, Mermaid sequence diagrams.
- `docs/operations.md` — runbook from spec 05.
- `docs/development.md` — setup, migrations, proto generation, debugging.
- `docs/security.md` — threat model, authz rules, secrets, reporting.
- Keep `docs/ingestion-pipeline-spec.md`; mark it implemented.

### 7.3 Module path cleanup (`API-03`)

The directory was renamed `services/` → `server/` (PR #9), but:

- `server/worker/go.mod` still declares
  `module github.com/imrishabk/chimera/services/worker`.
- All Go imports use `.../services/worker/...`.
- Proto `go_package` uses `.../services/worker/internal/grpc`.
- README/spec references still say `services/worker` in places.

Do one mechanical commit:

1. `go.mod`: `module github.com/imrishabk/chimera/server/worker`.
2. Replace imports `github.com/imrishabk/chimera/services/worker` →
   `github.com/imrishabk/chimera/server/worker`.
3. Proto `go_package` → `.../server/worker/internal/grpc;aicorepb`.
4. Regenerate protobuf.
5. Update docs/README paths.
6. `go build ./...`, `go test ./...` must pass.

---

## 8. Contract tests (`API-01`)

- Add a test that walks the chi router (`chi.Walk`) and compares
  `method + pattern` against `docs/openapi.yaml` paths; fail on missing/extra.
- Validate example payloads against the OpenAPI schemas (e.g. `kin-openapi`).
- SSE: a golden test asserts `meta` first and terminal `done`.
- Proto: `buf breaking` in CI.

## 9. Acceptance criteria

1. `docs/openapi.yaml` validates and covers every registered route.
2. CI fails if a route is added without spec coverage.
3. Error envelope and status codes match the catalog in tests.
4. Pagination metadata is returned on list endpoints without breaking existing
   array consumers.
5. `GET /auth/me` returns the current user.
6. README quickstart works from a clean clone.
7. `go.mod`/imports/proto use `server/worker`; build and tests pass.
8. SSE schema is documented and tested.

## 10. Checklist

- [ ] Decide and implement `/api/v1` aliasing
- [ ] Write `docs/openapi.yaml` for all routes
- [ ] Spectral lint in CI
- [ ] Add `GET /auth/me`
- [ ] Add pagination `meta` to list handlers
- [ ] Add `Idempotency-Key` handling
- [ ] Document SSE schema
- [ ] Route-vs-OpenAPI contract test
- [ ] Error catalog doc + tests
- [ ] Module path rename commit
- [ ] README rewrite + architecture/development/security docs
- [ ] Update ingestion spec status to implemented
