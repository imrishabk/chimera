# Spec 09 — Testing Strategy & End-to-End Quality

**Priority:** P3
**Backlog IDs:** `TEST-01` … `TEST-06`
**Depends on:** `01`–`08`
**Blocks:** confident releases; `10-agents-automation`

---

## 1. Goal

A test suite that proves the product works end-to-end and that security
boundaries hold, runs in CI on every PR, and stays fast enough to use locally.

## 2. Non-goals

- 100% coverage for its own sake.
- Chaos engineering / formal verification.
- Testing third-party provider behavior beyond mocked failure modes.

---

## 3. Current state

| Suite | State |
|---|---|
| Go unit/handler | Good: `internal/handler/*_test.go`, `internal/service/*_test.go`, `internal/ingest/*_test.go` |
| Go repo/integration | Some (`repo_test.go`, `chat_integration_test.go`, `session_integration_test.go`); likely require a live DB |
| Go golden extractors | Good: `internal/ingest/testdata/*` + `golden_test.go` |
| Python | Two tests: `test_grpc_integration.py`, `test_ingest_metadata.py` |
| Client | None |
| Contract | None (no OpenAPI/proto breaking) |
| Security | None (no IDOR/SSRF/rate-limit tests) |
| E2E | None |
| Load | None |

Gaps: no client tests, no cross-service E2E, no ownership matrix, no CI wiring.

---

## 4. Test pyramid

```
        ┌──────────────────────────┐
        │ E2E (Playwright, compose)│  few, critical journeys
        ├──────────────────────────┤
        │ Contract (OpenAPI/proto) │  every route/RPC
        ├──────────────────────────┤
        │ Integration (real DB)    │  repos, vector store, gRPC
        ├──────────────────────────┤
        │ Unit (pure + mocks)      │  many, fast
        └──────────────────────────┘
```

Coverage targets (guidance, not gates): Go 70%, Python 70%, client 60% for
changed code. CI enforces no drop rather than an absolute number.

---

## 5. Unit tests

### 5.1 Go

- `internal/ingest`: already strong; add edge cases:
  - empty file, NUL-only, invalid UTF-8, BOM;
  - encrypted PDF, scanned PDF (no text), >`MAX_PAGES_PDF`;
  - docx zip-slip, >1000 entries, zip bomb ratio;
  - CSV delimiter sniffing (`;`, `\t`), quoted newlines;
  - HTML readability fallback, `<script>`/`<nav>` removal;
  - split at `MaxSectionChars` preserves paragraph boundaries;
  - truncation at `MaxCharsPerFile`.
- `internal/handler`: table-driven request/response, validation errors, body
  limits, content types, 404/401 mapping.
- `internal/service`: ownership checks (spec 01), RAG option mapping, dedup,
  queue-full, partial extraction failures, shutdown drain.
- `internal/middleware`: request ID, access log fields, panic recovery, CORS,
  rate limits.
- `internal/repo`: SQL with a real DB (integration tag), including
  `SetDocIDs`, `ListSessionByUserID` title, delete cascades.

Use fakes/interfaces; no network. Freeze time and UUIDs where assertions depend
on them.

### 5.2 Python

- `chunker`: chunk sizes, overlap, separators, per-document `chunk_index`,
  metadata propagation.
- `vector_store`: dimension check, table init, delete-by-session/doc,
  list-documents grouping.
- `chat_history`: add/get/paginate/clear, reconnect, concurrency.
- `llm`: timeout/retry/fallback with a mocked client; no real provider calls.
- `grpc server`: chat/stream/ingest/query with mocked LLM/store/history;
  error codes; sources frame; partial persistence on disconnect.
- `exceptions`: unary errors raise, streaming errors set code and stop.

### 5.3 Client

- `lib/api`: envelope parsing, 401 redirect, network errors, abort.
- `lib/stream`: SSE parser across chunk boundaries, CRLF, unknown events,
  multiple `data:` lines.
- `lib/auth`: token restore, refresh rotation, logout.
- Components with MSW: login validation, chat send/stream/stop, citation
  mapping, job polling transitions, empty/error states.
- Accessibility: keyboard navigation, focus trap, `aria-live`.

---

## 6. Integration tests (`TEST-01`, `TEST-02`)

### 6.1 Go

- Use `testcontainers-go` with `pgvector/pgvector:pg17` (or a compose service
  with `//go:build integration`).
- Run goose migrations once per suite.
- Cover: auth/session CRUD, ingest job lifecycle, dedup, delete cascades,
  ownership, pagination.
- gRPC: use a fake `AIService` server (bufconn) to test client/service wiring,
  including `Unavailable` retry and stream errors.

### 6.2 Python

- Real Postgres+pgvector container; deterministic embeddings (a tiny fake
  embedding function returning fixed vectors of `EMBED_DIM`).
- Ingest → query → delete flows; verify rows, counts, metadata.
- Chat with mocked LLM stream; verify history persistence.
- Migration runner on an empty DB.

### 6.3 Cross-service

- Start AI Core + Postgres; run worker integration tests against it (no HTTP
  client needed for some; use the real gRPC client).
- Assert proto compatibility: Go client ↔ Python server.

---

## 7. Contract tests (`TEST-03`)

- **OpenAPI ↔ routes:** `chi.Walk` vs `docs/openapi.yaml`; fail on drift.
- **Schema validation:** validate representative responses with `kin-openapi`.
- **Proto:** `buf lint`, `buf breaking --against master`.
- **SSE:** golden test for `meta` → tokens → `done`; error path.
- **Error catalog:** table test mapping sentinel errors to status + message.

---

## 8. Security tests (`TEST-04`)

Ownership matrix (two users A/B):

| Resource | A accesses B | Expect |
|---|---|---|
| `GET /session/{id}` | B's | 404 |
| `GET /chat?session_id=` | B's | 404 |
| `POST /chat/stream` | B's | 404 |
| `POST /ingestion/upload` | B's session | 404 |
| `GET /ingestion/{jobId}` | B's job | 404 |
| `POST /query` | B's session | 404 |
| `PATCH/DELETE /session/{id}` | B's | 404 |
| `PUT /auth/{userId}` | B | 403/404 |
| spoof `X-User-Id` | any | ignored |

Other:
- SSRF: URL fetch blocks `127.0.0.1`, `169.254.169.254`, `10/8`,
  `192.168/16`, `::1`, DNS rebinding, redirect to private, >3 redirects,
  >5MB, non-http(s).
- Upload fuzz: double extensions, MIME mismatch, zip slip, encrypted PDF,
  oversized, zero-byte, NUL, decompression bomb.
- Auth: brute-force rate limit, expired/revoked token, refresh replay,
  logout-all invalidates other tokens.
- Headers: no token in logs; CORS rejects unknown origins; security headers
  present.
- gRPC: missing shared secret → `UNAUTHENTICATED`.

---

## 9. End-to-end (`TEST-05`)

Playwright against `docker compose`:

1. Register a fresh user (unique email per run).
2. Login; create a session.
3. Upload `server/worker/internal/ingest/testdata/sample.txt`.
4. Wait for the job to reach `completed` (poll UI).
5. Ask a question whose answer is in the sample; assert the streamed answer
   contains the fact and a citation chip.
6. Open the source panel; assert source metadata.
7. Upload `sample.pdf`; assert a second job completes.
8. Ask a cross-document question; assert citations from both.
9. Delete the job; assert its document disappears and queries no longer cite it.
10. Logout; protected route redirects to login.
11. Mobile viewport smoke: chat + upload usable at 390px.

Runner: `docker compose up -d --build` + wait `/ready`; `bun run test:e2e`;
upload traces/screenshots on failure; `docker compose logs` artifact.

Use a dedicated test database (compose override) and clean volumes between runs.

---

## 10. Load tests (`TEST-05`)

k6 (or `hey`) scripts in `tests/load/`:

- `chat_stream.js`: 20 VUs, 2 minutes, one session each with a seeded doc;
  thresholds: p95 first-token < 2s, error rate < 1%.
- `upload.js`: 10 VUs uploading 1MB files; assert 202 rate and queue behavior.
- `query.js`: 20 VUs, p95 < 3s.
- Document expected provider limits; run nightly, not on every PR.

---

## 11. CI wiring (`TEST-06`)

- PR: unit + contract + security matrix + client tests + build + OpenAPI/proto
  lint.
- PR (optional path-filtered): integration with pgvector service container.
- Nightly: E2E, load, dependency audit.
- Upload coverage; fail on a coverage drop for changed packages.
- Flaky policy: E2E retries max 1; quarantine with an issue link; never retry
  unit tests.
- Test artifacts: Playwright traces, compose logs, coverage reports.

---

## 12. Test data & hygiene

- Keep golden fixtures in `internal/ingest/testdata/`; add:
  `sample-encrypted.pdf`, `sample-scanned.pdf`, `zip-slip.docx`,
  `oversize.txt`, `nul.txt`, `sample.psv`.
- Generate large fixtures at test time, not in git.
- Each integration test uses a unique user/session; clean up in `t.Cleanup`.
- No real provider calls in CI; use mocks/fakes with recorded shapes.
- No secrets in fixtures.

## 13. Acceptance criteria

1. `make test` runs unit + integration locally and is green.
2. CI runs unit, contract, security, client, and build on every PR.
3. E2E covers register → upload → grounded chat → delete → logout.
4. Ownership matrix passes for every protected route.
5. SSRF/upload fuzz suites pass.
6. Nightly load test meets thresholds or files a regression.
7. No test depends on a real LLM/embedding provider.

## 14. Checklist

- [ ] Integration harness (testcontainers or compose)
- [ ] Go ownership matrix tests
- [ ] Go ingest edge cases
- [ ] Python unit + pgvector integration
- [ ] Client unit/component tests (MSW)
- [ ] SSE parser tests
- [ ] OpenAPI route coverage test
- [ ] Proto breaking + buf lint
- [ ] Security suites (SSRF, upload, auth)
- [ ] Playwright E2E + compose override
- [ ] k6 load scripts
- [ ] CI jobs + artifacts + coverage
- [ ] Flaky-test policy documented
