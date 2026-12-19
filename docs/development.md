# Development

How to build, migrate, test, and debug Chimera locally.

## Prerequisites

| Tool | Version | Used for |
|---|---|---|
| Go | 1.26.3 | Worker (`server/worker/go.mod`) |
| Python | 3.11+ | AI Core |
| [uv](https://docs.astral.sh/uv/) | current | Python env + dependencies |
| Bun | 1.x | Client |
| PostgreSQL | 17 + `pgvector` | Database and vectors |
| Docker + Compose v2 | current | Full-stack run |
| `buf` | current | Proto lint/generation (optional) |
| `protoc-gen-python` | matching `grpcio-tools` | Python stub generation (optional) |

`golangci-lint`, `ruff`, and Playwright browsers are optional but used by the
Makefile and CI once workflows land.

## Repository setup

```bash
git clone https://github.com/imrishabk/chimera.git
cd chimera
cp .env.example .env
```

`.env` lives at the repository root. The worker and AI Core both load
`../../.env` relative to their working directory, so run them from
`server/worker` and `server/ai-core` respectively. In containers, inject
environment variables directly; a missing `.env` is not fatal.

### Environment loading

- Worker: `godotenv.Load("../../.env")` in `cmd/worker/main.go` and
  `cmd/migrations/main.go`. Missing file is ignored; missing required DB values
  surface at startup.
- AI Core: pydantic-settings with `env_file="../../.env"`.
- Compose: `env_file: .env` plus per-service overrides such as
  `DB_HOSTNAME=db`.

See the configuration table in the [README](../README.md#configuration).

## Database

### Start Postgres

```bash
docker compose up -d db
# or, without Compose:
docker run --rm -d --name chimera-db \
  -e POSTGRES_USER=chimera \
  -e POSTGRES_PASSWORD=change-me \
  -e POSTGRES_DB=chimera \
  -p 5432:5432 \
  pgvector/pgvector:pg17
```

### Migrations

Migrations are goose SQL files embedded from
`server/worker/migrations/`. The runner is `server/worker/cmd/migrations`.

Run from `server/worker` so it can find `../../.env`:

```bash
cd server/worker
go run ./cmd/migrations up
go run ./cmd/migrations down   # rolls back one migration
```

Compose runs the same binary as a one-shot `migrate` service before AI Core and
the worker start. To re-run it manually:

```bash
docker compose run --rm migrate
```

### AI Core migrations

AI Core has its own versioned runner over `server/ai-core/migrations/`
(`001_rag_vec.sql`, `002_chat_history.sql`). `${EMBED_DIM}` is substituted from
the environment; applied versions are recorded in `schema_migrations`.

```bash
cd server/ai-core
uv run python -m app.migrate          # apply pending
uv run python -m app.migrate --check  # fail if anything is pending
```

Compose runs this as the one-shot `ai-core-migrate` service. AI Core refuses to
start with pending migrations, and verifies that `rag_vec.embedding` matches
`EMBED_DIM` at boot. Changing embedding models with a different dimension
requires a new table and a re-ingest; there is no in-place dimension change.

### Adding a migration

1. Create `server/worker/migrations/<timestamp>_<name>.sql`.
2. Use goose markers:

   ```sql
   -- +goose Up
   ALTER TABLE sessions ADD COLUMN IF NOT EXISTS title TEXT NOT NULL DEFAULT '';

   -- +goose Down
   ALTER TABLE sessions DROP COLUMN IF EXISTS title;
   ```

3. Prefer additive changes (`IF NOT EXISTS`, new tables) so rolling deploys are
   safe.
4. Run `up`, verify, then run `down` on a scratch database before committing.

AI Core uses its own migration runner (`app/migrate.py`), not goose. See
[AI Core migrations](#ai-core-migrations) above.

## Running services

### AI Core

```bash
cd server/ai-core
uv sync
uv run python -m app.migrate
uv run python -m app.main
```

It listens on `GRPC_PORT` (default `50051`) and expects a reachable database,
applied migrations, and a provider key. It exposes the standard
`grpc.health.v1` service and the custom `AIService.Health` RPC.

### Worker

```bash
cd server/worker
go run ./cmd/worker
```

Listens on `HTTP_ADDR` (default `:8000`). The API is mounted at `/api`; `/api/v1`
is planned. `GET /health` is public.

### Client

```bash
cd client
bun install
bun run dev
```

Astro dev server on <http://localhost:4321>. Set `PUBLIC_API_BASE_URL` (for
example `http://localhost:8000/api`) in `client/.env`. The UI is still the
starter; specs 03 describes the target app.

### Everything with Compose

```bash
make up          # docker compose up --build -d
make logs        # follow logs
make ps          # service status
make down        # stop + remove volumes
```

Only `worker` (`8000`) and `client` (`4321`) publish host ports. `db` and
`ai-core` stay on the private `backend` network.

## Proto generation

The contract is `proto/ai_core/v1/ai_core.proto`. Generated code is committed
for Go and produced at image build time for Python, so builds do not require the
toolchain.

```bash
# Lint the contract
buf lint proto

# Regenerate Go + Python stubs (see buf.gen.yaml)
buf generate
```

`buf.gen.yaml` writes:

- Go: `server/worker/internal/grpc/` (`paths=source_relative`)
- Python: `server/ai-core/grpc_gen/generated/`

Rules:

- Additive proto changes only; run `buf breaking --against '.git#branch=master'`
  before opening a PR.
- Never hand-edit `*.pb.go` or `grpc_gen/generated/**`.
- If you change `go_package`, update imports and the module path together.
- The AI Core Dockerfile regenerates Python stubs from `proto/` on every build.

## Testing

```bash
make test    # Go -race, pytest, vitest
make lint    # go vet, golangci-lint, ruff, client check, buf lint
make build   # worker binaries + Astro bundle
```

### Go

```bash
cd server/worker
go vet ./...
go test -race ./...
go test -short ./...          # skips DB/AI Core integration tests
go test ./internal/ingest/... # extractor golden files
```

Integration tests skip themselves when `DB_HOSTNAME`/`DB_PORT` are unset or the
database is unreachable. `chat_integration_test.go` and
`session_integration_test.go` also expect AI Core on `GRPC_AI_HOST`.

### Python

```bash
cd server/ai-core
uv sync
uv run pytest -q
uv run pytest tests/test_ingest_metadata.py -q
```

`test_grpc_integration.py` expects a live AI Core on `localhost:50051`; it is an
integration script rather than a hermetic unit test.

### Client

```bash
cd client
bun run check         # astro check / TypeScript
bun run test          # vitest
bun run test:e2e      # Playwright; needs a running stack
```

Playwright browser install (once):

```bash
cd client && bun run test:e2e:install
```

### Manual API checks

```bash
# Liveness
curl -s http://localhost:8000/api/health

# Register + login
curl -s -X POST http://localhost:8000/api/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"username":"dev.user","email":"dev@example.com","password":"CorrectHorse9!"}'

TOKEN=$(curl -s -X POST http://localhost:8000/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"dev.user","password":"CorrectHorse9!"}' \
  | sed -E 's/.*"token":"([^"]+)".*/\1/')

# Session
SESSION=$(curl -s -X POST http://localhost:8000/api/session \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d '{}' \
  | sed -E 's/.*"id":"([^"]+)".*/\1/')

# Upload
curl -s -X POST http://localhost:8000/api/ingestion/upload \
  -H "Authorization: Bearer $TOKEN" \
  -F "session_id=$SESSION" \
  -F "files=@README.md"

# Stream (SSE; -N disables buffering)
curl -N -X POST http://localhost:8000/api/chat/stream \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d "{\"session_id\":\"$SESSION\",\"input\":\"What is Chimera?\"}"
```

## Debugging

### Logs

- Worker uses `charm.land/log/v2` to stderr. In Compose:
  `docker compose logs -f worker`.
- AI Core uses `structlog`. `docker compose logs -f ai-core`.
- Every request gets an `X-Request-Id` (a safe client-supplied value is kept,
  otherwise one is generated). It is echoed on the response, forwarded to AI
  Core as `x-request-id` gRPC metadata, and appears in both services' logs, so
  one ID follows a request end to end:
  `docker compose logs worker ai-core | grep <request-id>`.
- The worker writes one access-log line per request: method, chi route
  pattern (never the raw path or query string), status, duration, bytes,
  request ID, user ID and remote IP. 5xx logs at error, other 4xx at warn,
  401/404 at debug. Successful `/api/health`, `/api/ready` and `/metrics`
  calls are not logged.
- Panics are recovered into a generic 500 with the stack logged under the
  request ID; the panic value never reaches the client.
- Never log tokens, passwords, prompts or file content.

### Health, readiness and metrics

```bash
curl localhost:8000/api/health             # liveness: the process is up
curl localhost:8000/api/ready              # readiness: DB + AI Core (503 if not)
curl "localhost:8000/api/ready?verbose=1"  # error detail (not in production)
curl localhost:8000/metrics                # Prometheus (add the bearer token if METRICS_TOKEN is set)
```

Docker health checks probe liveness, so an AI Core outage takes the worker
out of rotation via `/api/ready` without restarting it. Useful series:
`chimera_http_requests_total`, `chimera_http_request_duration_seconds`,
`chimera_grpc_requests_total{method,code}`, `chimera_ingest_jobs_total{status}`,
`chimera_ingest_queue_depth` and `chimera_chat_streams_active`. Labels never
include user, session or job IDs.

### Database inspection

```bash
docker compose exec db psql -U "$DB_USERNAME" -d "$DB_DATABASE"

-- ownership
SELECT id, user_id, created_at FROM sessions ORDER BY created_at DESC LIMIT 5;
SELECT id, session_id, status, doc_count, error FROM ingest_jobs ORDER BY created_at DESC LIMIT 5;

-- AI Core tables
SELECT session_id, count(*) FROM rag_vec GROUP BY session_id;
SELECT session_id, count(*) FROM chat_history GROUP BY session_id;
```

If `rag_vec` is missing, AI Core has not started successfully or lacks
permission to create tables. If ingest fails with a vector dimension error,
`EMBED_DIM` does not match the existing table (default `2048`).

### gRPC

```bash
# From the host (AI Core is not published by Compose; use a port-forward or
# run it locally):
grpcurl -plaintext localhost:50051 ai_core.v1.AIService/Health

# Inside the backend network:
docker compose exec worker /worker -healthcheck
```

`/health` is a process check only. `/ready` (DB + AI Core) is planned.

### Common issues

| Symptom | Check |
|---|---|
| Worker `failed to ping the server` | `DB_HOSTNAME`, port, credentials, Postgres health |
| `AI Core gRPC not available` | AI Core running? `GRPC_AI_HOST` correct? |
| Migrations say relation exists | Another migration ran partially; inspect `goose_db_version` |
| Uploads fail with 415/400 | MIME sniff disagrees with extension; check allowed types |
| SSE arrives all at once | A proxy is buffering; keep `X-Accel-Buffering: no`, disable proxy buffering |
| 429 immediately | In-memory limiter: auth 5/min per IP, chat 30/min, ingest 10/min |
| 413 on JSON | Body cap is 1 MiB; uploads use their own limits |

## Conventions

- Keep the response envelope: `{"success":true,"data":...}` and
  `{"success":false,"error":[...]}`.
- Errors are sentinel values in `internal/errors`; handlers return them instead
  of writing status codes directly.
- Read identity only through `internal/auth` (`currentUserID` in handlers).
- Every new protected route needs an ownership check and a cross-user 404 test.
- New list endpoints support `limit`/`offset` and return `meta`.
- Update [`docs/openapi.yaml`](openapi.yaml) and
  [`docs/architecture.md`](architecture.md) with behavior changes.
- Do not commit `.env`, tokens, provider keys, or generated secrets.

## Related documents

- [Architecture](architecture.md)
- [Security](security.md)
- [API contract](openapi.yaml)
- [Roadmap](roadmap.md)
