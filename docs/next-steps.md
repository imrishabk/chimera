# Next steps

Handoff notes from the 2026-12-17 working session. The roadmap
([`roadmap.md`](roadmap.md)) and specs remain the source of truth; this file
lists what changed and what is still open.

## Done in this session

**Client (Astro + React)**
- Built every screen in spec 03: sign in/register, the chat desk (session rail,
  streaming answers, citation chips, sources panel, rename/delete, mobile
  drawers), the ingestion dashboard (dropzone with progress, URL fetch, job
  ledger with polling and a detail drawer), one-off query, and settings
  (profile, password, sign out everywhere).
- Fixed the broken `Layout.astro` frontmatter and the type errors, so
  `bun run check` and `bun run build` pass.
- Fixed the zero-height citation chips (`line-height: 0`), the sign-out
  redirect race, the dev-mode React hydration (`optimizeDeps`), and the mobile
  chat header overflow.
- Production image: nginx no longer drops the port on redirects
  (`absolute_redirect off`). A strict CSP is now generated at build time
  (`scripts/csp.mjs`) with hashes for Astro's inline scripts. Before this, the
  production build could not hydrate at all.
- Tests: 31 Vitest unit/component tests, plus a Playwright suite (`e2e/`) that
  covers register → upload → grounded answer with citation → refresh → query
  → rename → delete → sign out.

**Grounded chat (spec 02)**
- Proto (additive): `ChatRequest.use_rag/rag_k/filter`,
  `ChatResponse.sources/warning`.
- AI Core retrieves session evidence in `Chat`/`ChatStream`, sends sources on
  the first frame, and degrades to an ungrounded answer plus a warning when
  search fails. It also uses the fallback model and token-budget helpers.
  `QueryRAG` shares the retrieval policy, and the malformed `[Source N` prompt
  was fixed.
- Worker SSE contract: `meta` (once, before tokens), token frames, `warning`,
  `done`, and `error` with sanitised messages (no raw gRPC errors). Requests
  accept `rag`, `k` and `filter`.

**Session lifecycle (spec 04, session scope)**
- New RPCs: `DeleteSessionData`, `DeleteDocuments`, `ListDocuments`
  (idempotent).
- Worker: `PATCH/DELETE /session/{id}` and `GET /session/{id}/documents`.
  Sessions now have `title` and `updated_at` (migration
  `20261217000000_session_lifecycle.sql`) and are titled after the first
  question. Delete removes AI Core data first and keeps the row if that fails.
- Fixed: listing sessions for a new user returned 404 instead of `[]`.

**Backend fixes**
- Go: a broken `routes_test.go` import. Python: 5 failing tests (fake cursor
  rows, mid-stream error mapping).
- AI Core could not import its generated stubs outside pytest
  (`ModuleNotFoundError: ai_core`), which included the Docker image.
  `grpc_gen/__init__.py` now fixes the path.
- CI: the Python job now generates gRPC stubs (they are gitignored). The E2E
  workflow runs compose with `docker-compose.e2e.yml`, which swaps the model
  provider for a deterministic stub (`server/ai-core/tools/fake_openai.py`).

### Follow-up (2026-12-18)
- Fixed a race in AI Core `ChatStream`: the reply was saved only after the
  terminal `done` frame. A client that reloads right after an answer could
  find the question in history without the answer. It's now saved before
  `done`.
- Fixed lost partial replies on disconnect: the gRPC error wrapper never
  closed the inner stream, so the handler's `finally` didn't run. It now
  uses `contextlib.aclosing`.
- The e2e compose overlay disables rate limits, as CI does. The Playwright
  suite passes 16/16 (`--repeat-each 8`) against the Docker stack.
- **Job and account lifecycle (spec 04 §6.2–6.3):** jobs record the AI Core
  `doc_ids` they write (migration `20261218000000_ingest_job_doc_ids.sql`).
  `DELETE /ingestion/{jobId}` removes a finished job's vectors, then its row,
  and refuses running jobs with 409. `DELETE /auth/{userId}` needs the
  current password, clears every session in AI Core, and only then deletes
  the user (cascade). Both keep the rows if AI Core fails, so a retry is safe.
  The UI has Delete job in the job drawer and Delete account in Settings.
- **Fixed:** Settings → Save profile always failed. The handler compared two
  empty password fields ("old and new password cannot be same"), and the
  service demanded the current password even for username/email edits.
- **Fixed:** an empty job list serialised as `null` instead of `[]`. JSON
  ingest without `doc_id`s (or pasted `content`) now gets UUIDs instead of
  being rejected by AI Core.
- A third Playwright test covers job deletion, a profile edit, and account
  deletion. A database check after the runs found no orphaned vectors or
  chat history.

- **Observability (spec 05, OPS-01–03):** `X-Request-Id` on every request
  (safe client values kept, others replaced), forwarded to AI Core as
  `x-request-id` and present in both services' logs. One structured access
  log per request (route pattern, status, duration, user ID; never query
  strings or tokens), panic recovery to a generic 500, `/api/ready` (DB +
  AI Core, 503 on failure), and Prometheus `/metrics` on the worker root
  (not proxied by nginx; `METRICS_TOKEN` bearer optional). Metrics cover
  HTTP, gRPC calls including streams, the ingest queue, job transitions and
  durations, and active chat streams.
- **Fixed:** every failed sign-in (unknown user or wrong password) returned
  500 "internal server error". It's now 401 "invalid username or password",
  with a dummy bcrypt check so timing doesn't reveal which usernames exist.

### 2026-12-19
- **API contract (spec 07):** `/api/v1` is canonical; `/api` serves the same
  router (shared rate limiters) with `Deprecation`/`Link` headers. The client,
  compose and CI build against `/api/v1`. Error envelopes carry `request_id`
  everywhere, including middleware errors. List endpoints return
  `meta {limit, offset, has_more}` (default 20, max 100, bad values → 400).
  `DELETE` of an already-gone session or job is a 204 no-op.
  `Idempotency-Key` on upload and URL fetch replays the stored 2xx response
  for 24h (per user, per instance) and returns 409 for an in-flight duplicate.
  Trailing slashes are normalised. The Go module is now
  `github.com/imrishabk/chimera/server/worker`. `docs/openapi.yaml` matches
  the router, enforced by `internal/routes/contract_test.go`, and passes
  Spectral.

- **Agents backend (spec 10, AGENT-01..05 minus web search):** AI Core
  `RunAgentStream` runs planner → `rag_search` per sub-question →
  writer → critic (at most one revision) and emits a cited Markdown
  artifact. Budgets (sub-questions, tool calls, time), cancellation, a
  deterministic citation check, and an SSRF-guarded `fetch_url` that is off
  by default and only fetches URLs from the user's request (never from
  document text). The worker stores runs, steps, artifacts and schedules
  (migration `20261219000000_agent_runs.sql`), runs at most two at once,
  marks runs interrupted by a restart as failed, streams steps over SSE
  with replay/resume, and runs cron schedules (timezones, minimum 15 min,
  `FOR UPDATE SKIP LOCKED` claiming, skip firings missed by over an hour,
  disable after 3 consecutive failures). All routes are owner-scoped and
  in `docs/openapi.yaml`. v1 uses fixed `research`/`digest` templates
  instead of an `agents` table.

- **CI/CD green-up:** `go` job: 42 golangci-lint v2 findings fixed (unused
  SQLSTATE constants removed, deferred closes and best-effort writes made
  explicit, validator registration now fails loudly, staticcheck
  simplifications). `security`: Go 1.26.3 → 1.26.12 (go.mod and Dockerfile),
  `x/net` → v0.65.0 and gRPC → v1.86.0 (govulncheck and Trivy clean);
  client lockfile upgraded within ranges (30 advisories fixed; CI fails on
  high/critical, and the 3 remaining moderate ones are build-time only, via
  `css-what`); `certifi`/`urllib3` upgraded; `orjson` (unfixed
  memory-safety advisories) dropped via a uv override, so LangSmith uses its
  stdlib-json fallback. `pip-audit` audits the exact hashed lockfile pins.
  `proto`: `buf breaking` compares against the remote base branch and checks
  wire/JSON compatibility; lint uses `STANDARD`.

## Left to do

Highest value first.

1. **Agents UI (spec 10 §11).** The backend is done and verified by unit
   tests (see below); the client has no Research page yet. Build: start a
   run (session + question), a live step timeline from
   `GET /api/v1/runs/{id}/events` (reuse `SSEParser`), cancel, the report
   reader (`GET /artifacts/{id}`, Markdown + `[Source N]` chips mapped to
   `sources`), and a schedules list (create, enable/disable, delete). Then
   add a Playwright test, and run the agent flow end to end on the compose
   stack (the fake model in `tools/fake_openai.py` needs a planner/critic
   branch: answer `ROLE: planner` with `{"subquestions": [...]}` and
   `ROLE: critic` with `{"ok": true, "issues": []}`).
2. **Smaller items:**
   - Agents: digest mode re-researches the topic; it does not yet limit
     itself to documents added since the last run. Web search tool and
     cost/token display (AGENT-05) are not built.
   - Regenerate/stop: a "truncate last turn" endpoint so Retry doesn't
     duplicate the user turn in stored history.
   - The client shows raw document metadata keys in the sources panel. It
     could also deep-link a citation to the document once a viewer exists.
   - Rate limits are in-memory per instance (Redis for multi-instance).
   - Temp-file retention sweep for staged uploads that outlive a crash
     (spec 04 LIFE-05). Request handlers already clean up after themselves.
   - Observability extras: AI Core's own Prometheus metrics, and an optional
     compose profile with Prometheus and Grafana plus a starter dashboard.
     Startup config validation (OPS-04) and draining in-flight ingest jobs
     on shutdown.
   - Load and security test suites (spec 09: TEST-04/05), and coverage gates.
   - Add ESLint/Prettier (or Biome) to the client; `make lint` falls back to
     `astro check`.

## How to verify locally

```bash
# unit tests
cd server/worker && go test -race ./...
cd server/ai-core && uv run pytest -q
cd client && bun run check && bun run test && bun run build

# full stack with the deterministic model stub, then Playwright
docker compose -f docker-compose.yml -f docker-compose.e2e.yml up -d --build
cd client && E2E_BASE_URL=http://localhost:4321 E2E_NO_WEB_SERVER=1 bun run test:e2e
```

DB-backed tests: set `DB_*` (and `CHIMERA_DB_TESTS=1` for AI Core) against a
migrated pgvector database.
