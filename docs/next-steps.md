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

## Left to do

Highest value first.

1. **Observability (spec 05):** worker `/ready` (DB + AI Core) and Prometheus
   `/metrics`. Structured access logs with request IDs on the worker.
2. **API contract (spec 07):** update `docs/openapi.yaml` for the new session
   routes and the SSE event schema. Rename the Go module from
   `services/worker` to `server/worker` (API-03). Decide on `/api/v1`.
3. **Agents and automation (spec 10):** not started.
4. **Smaller items:**
   - Regenerate/stop: a "truncate last turn" endpoint so Retry doesn't
     duplicate the user turn in stored history.
   - The client shows raw document metadata keys in the sources panel. It
     could also deep-link a citation to the document once a viewer exists.
   - Rate limits are in-memory per instance (Redis for multi-instance).
   - Temp-file retention sweep for staged uploads that outlive a crash
     (spec 04 LIFE-05). Request handlers already clean up after themselves.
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
