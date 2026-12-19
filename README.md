# Chimera

**Chimera** is a multi-agent research and automation platform: ingest your
documents, ask questions grounded in them, and (on the roadmap) run agentic
research workflows and scheduled automations.

The name comes from the mythological creature with a lion's front, a goat's
head, and a serpent's tail — like a project that combines **Go**, **Python**,
and **TypeScript**.

> [!IMPORTANT]
> This repository is mid-build. The worker API, ingestion pipeline, and AI Core
> RAG service work. The browser client, grounded chat with citations, lifecycle
> operations, and agents are specified but not finished. Each section below
> labels **current** vs **planned**. See [`docs/roadmap.md`](docs/roadmap.md) for
> the authoritative status and [`docs/specs/`](docs/specs/) for designs.

<p align="center">
  <em>Screenshot / demo GIF placeholder — the client app is still the Astro starter.</em>
</p>

## What works today

| Area | Status | Notes |
|---|---|---|
| Proto contract | ✅ Current | `proto/ai_core/v1/ai_core.proto`, 6 RPCs |
| AI Core (Python) | ✅ Current | gRPC chat/stream/history, ingest → chunk → pgvector, `QueryRAG`, health |
| Worker (Go) | ✅ Current | Auth, sessions, chat proxy, ingestion, query, health |
| Ingestion pipeline | ✅ Current | 7 extractors, URL fetch with SSRF guards, dedup, golden tests |
| AuthZ hardening | ✅ Current (working tree) | Identity from token, session/job ownership, rate limits, body caps, security headers |
| Docker Compose | ✅ Current (working tree) | `docker compose up` runs db, worker/AI Core migrations, AI Core, worker, client |
| AI Core migrations | ✅ Current (working tree) | Versioned `server/ai-core/migrations/` + startup dimension check |
| Client app | ✅ Current | Auth, chat desk with citations, ingestion dashboard, query, settings |
| RAG-grounded chat | ✅ Current | Chat retrieves session evidence and streams sources (`meta` SSE event) |
| Session/document lifecycle | ✅ Current | Rename/delete sessions, list documents, delete jobs and accounts with cascade |
| Observability | ✅ Current | Request IDs end to end, access logs, `/api/ready`, Prometheus `/metrics` |
| CI workflows | ✅ Current (working tree) | `.github/workflows/{ci,e2e,release}.yml` |
| Agents & automation | 🚧 Planned | Product vision only |

## Architecture

```mermaid
flowchart LR
  subgraph Browser
    UI[Astro client<br/>planned UI]
  end

  UI -->|REST + SSE<br/>/api| Worker
  Browser -.->|direct during dev| Worker

  Worker[Go worker :8000<br/>auth · sessions · ingestion · query proxy]
  AI[AI Core :50051<br/>gRPC chat/stream/ingest/query]
  DB[(PostgreSQL 17<br/>+ pgvector)]

  Worker -->|pgx| DB
  Worker -->|gRPC| AI
  AI -->|SQLAlchemy / psycopg| DB
  AI -->|HTTPS| LLM[OpenAI-compatible LLM<br/>chat + embeddings]

  Worker -. planned lifecycle RPCs .-> AI
  UI -. planned agent UI .-> Worker
```

- **Worker** owns users, sessions, ingest jobs, upload staging, URL fetching,
  and the public HTTP API.
- **AI Core** owns chunking, embeddings, `rag_vec`, and `chat_history`.
- **Postgres + pgvector** is the single database; the worker uses goose
  migrations, while AI Core has versioned SQL migrations (`python -m app.migrate`)
  and verifies the embedding dimension on startup.
- The browser only talks to the worker. AI Core is internal and reached over
  gRPC.

More detail, data ownership, and sequence diagrams:
[`docs/architecture.md`](docs/architecture.md).

## Quickstart (Docker Compose)

**Current.** Requires Docker with Compose v2 and an OpenAI-compatible provider
key (OpenRouter by default).

```bash
git clone https://github.com/imrishabk/chimera.git
cd chimera
cp .env.example .env
```

Edit `.env` and set at least:

```dotenv
DB_USERNAME=chimera
DB_PASSWORD=change-me
DB_DATABASE=chimera
MODEL_PROVIDER=https://openrouter.ai/api/v1
PROVIDER_API_KEY=sk-placeholder
CHAT_MODEL=your-chat-model
EMBED_MODEL=your-embedding-model
```

Then:

```bash
docker compose up --build -d
# or: make up
docker compose ps
```

| Service | URL | Notes |
|---|---|---|
| Worker API | <http://localhost:8000/api> | `GET /api/health` |
| Client | <http://localhost:4321> | Astro starter page until the UI lands |
| AI Core | internal `ai-core:50051` | Not published to the host |
| Postgres | internal `db:5432` | Data in the `pgdata` volume |

Smoke test:

```bash
curl -s http://localhost:8000/api/health
# {"success":true,"status":"healthy"}

curl -s -X POST http://localhost:8000/api/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"username":"ada.lovelace","email":"ada@example.com","password":"CorrectHorse9!"}'

TOKEN=$(curl -s -X POST http://localhost:8000/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"ada.lovelace","password":"CorrectHorse9!"}' \
  | sed -E 's/.*"token":"([^"]+)".*/\1/')

curl -s -X POST http://localhost:8000/api/session \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d '{}'
```

Stop the stack with `make down` (removes volumes) or
`docker compose down`.

> [!NOTE]
> The canonical `/api/v1` prefix is planned. Current builds mount the same
> router at `/api`; use `/api` until the alias lands.

## Local development (no Docker)

**Current.** Prerequisites:

- Go **1.26.3** (see `server/worker/go.mod`)
- Python **3.11+** and [uv](https://docs.astral.sh/uv/)
- Bun **1.x** (client)
- PostgreSQL **17** with the `pgvector` extension
- Optional: `buf`, `protoc`, `golangci-lint`, `ruff`

1. **Database.** Start Postgres with pgvector, for example:

   ```bash
   docker run --rm -d --name chimera-db \
     -e POSTGRES_USER=chimera \
     -e POSTGRES_PASSWORD=change-me \
     -e POSTGRES_DB=chimera \
     -p 5432:5432 \
     pgvector/pgvector:pg17
   ```

2. **Environment.** Copy `.env.example` to `.env` at the repo root and point
   `DB_HOSTNAME=127.0.0.1`, `GRPC_AI_HOST=localhost:50051`.

3. **Migrations.** Run from `server/worker` (the runner loads `../../.env`):

   ```bash
   cd server/worker
   go run ./cmd/migrations up
   ```

4. **AI Core.** Apply its versioned migrations, then start the service:

   ```bash
   cd server/ai-core
   uv sync
   uv run python -m app.migrate        # creates rag_vec + chat_history
   uv run python -m app.main
   ```

5. **Worker** (second terminal):

   ```bash
   cd server/worker
   go run ./cmd/worker
   ```

6. **Client** (third terminal):

   ```bash
   cd client
   bun install
   bun run dev
   ```

See [`docs/development.md`](docs/development.md) for migrations, proto
generation, tests, and debugging.

## API

The target contract is [OpenAPI 3.1](docs/openapi.yaml). Operations tagged
`x-status: planned` are not implemented yet; the same file is the source of
truth for error envelopes, pagination, SSE payloads, and ownership rules.

Current builds serve everything under `/api`; the table uses the planned
canonical `/api/v1` prefix.

| Method | Path (v1 target) | Auth | Purpose | Status |
|---|---|---|---|---|
| POST | `/auth/register` | public | Create an account | current |
| POST | `/auth/login` | public | Get an opaque token | current |
| POST | `/auth/refresh` | bearer | Rotate the token | current |
| POST | `/auth/logout` | bearer | Revoke the current token | current |
| POST | `/auth/logout/all` | bearer | Revoke all tokens | current |
| GET | `/auth/me` | bearer | Current user profile | current |
| PUT | `/auth/{userId}` | bearer (self) | Update profile/password | current |
| DELETE | `/auth/{userId}` | bearer (self) | Delete account + cascade (password required) | current |
| POST | `/session` | bearer | Create a session | current |
| GET | `/session/list` | bearer | List sessions | current |
| GET | `/session/list/{userId}` | bearer (self) | Deprecated list form | deprecated |
| GET | `/session/{sessionId}` | bearer (owner) | Get a session | current |
| PATCH | `/session/{sessionId}` | bearer (owner) | Rename a session | current |
| DELETE | `/session/{sessionId}` | bearer (owner) | Delete session + cascade | current |
| GET | `/session/{sessionId}/documents` | bearer (owner) | List documents | current |
| GET | `/chat?session_id=` | bearer (owner) | Chat history | current |
| POST | `/chat` | bearer (owner) | Send a message | current |
| POST | `/chat/stream` | bearer (owner) | SSE token stream | current |
| POST | `/ingestion` | bearer (owner) | Push JSON documents | current |
| POST | `/ingestion/upload` | bearer (owner) | Multipart file upload | current |
| POST | `/ingestion/fetch` | bearer (owner) | Fetch and ingest URLs | current |
| GET | `/ingestion/{jobId}` | bearer (owner) | Poll an ingest job | current |
| GET | `/ingestion/list/{sessionId}` | bearer (owner) | List session jobs | current |
| DELETE | `/ingestion/{jobId}` | bearer (owner) | Delete job + vectors | current |
| POST | `/query` | bearer (owner) | One-shot RAG query | current |
| GET | `/health` | public | Liveness | current |
| GET | `/ready` | public | Readiness (DB + AI Core); `?verbose=1` outside production | current |
| GET | `/metrics` (worker root, not under `/api`) | `METRICS_TOKEN` bearer if set | Prometheus metrics | current |

### Authentication

```http
Authorization: Bearer <opaque-token>
```

`X-Session-Token` is accepted for legacy clients. Identity is always taken from
the validated token; `X-User-Id` and body `user_id` are not trusted.

### SSE contract

`POST /chat/stream` returns `text/event-stream`:

```
event: meta
data: {"session_id":"...","sources":[{"content":"...","metadata":{"source":"report.pdf","doc_id":"..."},"score":0.82}]}

data: {"token":"The","content":"The","role":"assistant","done":false,"session_id":"..."}

event: done
data: {"done":true,"session_id":"..."}
```

`meta` is planned (spec 02). Current builds emit unnamed token frames and a
terminal inline `{"done":true}` frame, with `event: error` on failure. Clients
must ignore unknown events and fields.

## Configuration

Values are read from the process environment; `.env` at the repo root is loaded
for local development and by Compose. Never commit real secrets.

### Worker (Go)

| Variable | Default | Required | Purpose |
|---|---|---|---|
| `DB_HOSTNAME` | `127.0.0.1` | yes | Postgres host (`db` in Compose) |
| `DB_PORT` | `5432` | no | Postgres port |
| `DB_USERNAME` | — | yes | Postgres user |
| `DB_PASSWORD` | — | yes | Postgres password |
| `DB_DATABASE` | — | yes | Postgres database |
| `POOL_MAX_CONNECTION` | `25` | no | pgx pool size |
| `POOL_MIN_CONNECTION` | `5` | no | pgx minimum connections |
| `POOL_MAX_CONNECTION_IDLE_TIME` | `5` | no | Idle minutes |
| `POOL_MAX_CONNECTION_LIFETIME` | `10` | no | Max connection age (min) |
| `POOL_MAX_CONNECTION_LIFETIME_JITTER` | `3` | no | Lifetime jitter (min) |
| `POOL_HEALTH_CHECK_PERIOD` | `1` | no | Pool health check (min) |
| `GRPC_AI_HOST` | `localhost:50051` | yes | AI Core gRPC address |
| `AI_CORE_SHARED_SECRET` | empty | recommended | Bearer secret sent to AI Core |
| `HTTP_ADDR` | `:8000` | no | Worker listen address |
| `APP_ENV` | `development` | no | Set `production` to disable dev CORS conveniences |
| `CORS_ALLOWED_ORIGINS` | Astro dev ports | prod: yes | Comma-separated allowed origins |
| `USER_SESSION_TOKEN_BYTES` | `32` | no | Entropy per session token |
| `RATE_LIMIT_ENABLED` | `true` | no | Enable in-memory rate limits |
| `RATE_LIMIT_AUTH_IP_PER_MIN` | `5` | no | Login/register/refresh per IP |
| `RATE_LIMIT_AUTH_USERNAME_PER_MIN` | `10` | no | Auth attempts per username |
| `RATE_LIMIT_AUTH_BURST` | `5` | no | Auth burst |
| `RATE_LIMIT_CHAT_PER_MIN` / `_BURST` | `30` / `30` | no | Chat limits per user |
| `RATE_LIMIT_INGEST_PER_MIN` / `_BURST` | `10` / `10` | no | Ingestion limits per user |
| `MAX_JSON_BODY_MB` | `1` | no | JSON body cap |
| `MAX_UPLOAD_MB_PER_FILE` | `25` | no | Per-file upload cap |
| `MAX_FILES_PER_REQUEST` | `10` | no | Files per multipart request |
| `MAX_TOTAL_MB_PER_REQUEST` | `100` | no | Total upload cap |
| `MAX_PAGES_PDF` | `500` | no | PDF page cap |
| `MAX_CHARS_PER_FILE` | `1000000` | no | Extracted text cap |
| `INGEST_WORKER_TIMEOUT_MIN` | `10` | no | Background ingest timeout |
| `INGEST_QUEUE_SIZE` | `100` | no | Concurrent ingest queue |
| `ALLOW_URL_FETCH` | `false` | no | Enable server-side URL fetching |
| `URL_FETCH_TIMEOUT_SEC` | `10` | no | URL fetch timeout |
| `URL_FETCH_MAX_MB` | `5` | no | URL response cap |
| `MAX_URLS_PER_REQUEST` | `10` | no | URLs per fetch request |
| `URL_FETCH_ALLOW_PRIVATE` | `false` | never in prod | Test-only SSRF bypass |

### AI Core (Python)

All values are pydantic settings (uppercase env names). Defaults live in
`server/ai-core/app/core/config.py`.

| Variable | Default | Purpose |
|---|---|---|
| `APP_ENV` | `development` | Environment label |
| `MODEL_PROVIDER` | OpenRouter URL | OpenAI-compatible base URL |
| `PROVIDER_API_KEY` | empty | LLM/embedding provider key |
| `CHAT_MODEL` | provider default | Chat model tag |
| `CHAT_MODEL_FALLBACK` | empty | Fallback chat model |
| `EMBED_MODEL` | provider default | Embedding model tag |
| `EMBED_DIM` | `2048` | Vector dimension; must match `rag_vec` |
| `DB_HOSTNAME` / `DB_PORT` | `127.0.0.1` / `5432` | Postgres |
| `DB_USERNAME` / `DB_PASSWORD` / `DB_DATABASE` | — | Postgres credentials |
| `CHUNK_SIZE` / `CHUNK_OVERLAP` | `1000` / `200` | Chunking |
| `STREAM_TOKENS_PER_CHUNK` | `15` | Tokens per streamed frame |
| `GRPC_PORT` | `50051` | gRPC listen port (internal) |
| `GRPC_MAX_MESSAGE_BYTES` | `16777216` | gRPC message cap |
| `GRPC_MAX_CHAT_SEC` / `GRPC_MAX_INGEST_SEC` | `300` / `120` | RPC deadlines |
| `AI_CORE_SHARED_SECRET` | empty | Bearer secret; enforced when set (empty disables auth) |
| `LLM_TIMEOUT_SEC` / `LLM_MAX_RETRIES` | `60` / `2` | LLM resilience |
| `LLM_MAX_TOKENS` | `0` | 0 = model default |
| `CHAT_HISTORY_MAX_MESSAGES` | `50` | History window |
| `CHAT_MAX_INPUT_TOKENS` | `8000` | Input budget |
| `RAG_DEFAULT_K` / `RAG_MAX_K` | `4` / `20` | Retrieval depth |
| `RAG_MIN_SCORE` | `0.0` | Minimum similarity |
| `RAG_MAX_CONTEXT_CHARS` | `12000` | Prompt context cap |
| `RAG_USE_MMR` / `RAG_MMR_LAMBDA` | `false` / `0.5` | MMR reranking |
| `RAG_MAX_CHUNKS_PER_DOC` | `3` | Per-document cap |
| `EMBED_BATCH_SIZE` | `64` | Embedding batch |
| `INGEST_MAX_METADATA_BYTES` | `8192` | Metadata cap |
| `VERSION` | `0.1.0` | Reported by health |

Client: `PUBLIC_API_BASE_URL` (default `http://localhost:8000/api` in dev,
`/api` behind nginx) — see `client/.env.example`.

## Testing

```bash
make test      # Go (race), Python (pytest), client (vitest)
make lint      # go vet, golangci-lint, ruff, client check, buf lint
make build     # worker binaries + client bundle
```

> [!NOTE]
> The client test harness is configured but no UI specs exist yet, so
> `vitest run` may exit non-zero with "No test files found". Use
> `go test`/`pytest` directly until the client tests in spec 03 land.

Individual suites:

```bash
# Go — unit tests; integration tests skip in short mode
cd server/worker && go vet ./... && go test -race ./...
cd server/worker && go test -short ./...

# Python
cd server/ai-core && uv run pytest -q

# Client
cd client && bun run test
cd client && bun run test:e2e   # Playwright; needs the stack running

# Ingestion golden files
cd server/worker && go test ./internal/ingest/...
```

Integration tests that need Postgres check `DB_*` and skip when the database is
unreachable. `./chat_integration_test.go` and `./session_integration_test.go`
also expect AI Core on `GRPC_AI_HOST`.

## Troubleshooting

| Symptom | Likely cause | Fix |
|---|---|---|
| Worker exits at startup | `.env` missing or DB unreachable | Create `.env` at repo root; check `DB_*`; `docker compose ps` |
| `AI Core gRPC not available` | AI Core not running or wrong host | Start AI Core; set `GRPC_AI_HOST` (`ai-core:50051` in Compose) |
| `/api/health` works but chat fails | AI Core/provider down | Check AI Core logs and `PROVIDER_API_KEY` |
| Upload returns 503 "queue full" | `INGEST_QUEUE_SIZE` exhausted | Wait, raise the limit, or scale workers |
| Upload returns 413 | File or request over cap | Check `MAX_UPLOAD_MB_PER_FILE`, `MAX_TOTAL_MB_PER_REQUEST` |
| `url fetch disabled` | `ALLOW_URL_FETCH=false` | Enable only with SSRF protections reviewed |
| `dimension mismatch` on ingest | `EMBED_DIM` differs from existing `rag_vec` | Recreate the vector table or align `EMBED_DIM` |
| CORS errors in dev | Origin not allowed | Add it to `CORS_ALLOWED_ORIGINS` or use an allowed Astro port |
| 401 storm | Token expired/rotated | Log in again; refresh rotates and invalidates the old token |
| Compose client shows starter page | Client UI is not built yet | Expected; see spec 03 |

## Project layout

```
Chimera/
├── proto/ai_core/v1/ai_core.proto   # gRPC contract (6 RPCs)
├── buf.gen.yaml                     # Go + Python codegen
├── docker-compose.yml               # db, migrate, ai-core, worker, client
├── Makefile                         # up/down/test/lint/proto/e2e
├── server/
│   ├── worker/                      # Go HTTP API + ingestion
│   │   ├── cmd/worker/              # HTTP server entrypoint
│   │   ├── cmd/migrations/          # goose migration runner
│   │   ├── internal/{auth,handler,middleware,routes,service,repo,...}
│   │   ├── internal/ingest/         # extractors, SSRF guard, pipeline
│   │   └── migrations/              # goose SQL
│   └── ai-core/                     # Python gRPC service
│       ├── app/{grpc,services,schemas,core}
│       └── tests/
├── client/                          # Astro (starter; UI planned)
└── docs/
    ├── roadmap.md                   # remaining work + priorities
    ├── specs/                       # implementation-ready specs 01-10
    ├── openapi.yaml                 # API contract (current + planned)
    ├── architecture.md
    ├── development.md
    ├── security.md
    └── ingestion-pipeline-spec.md   # implemented pipeline spec
```

## Documentation

- [Roadmap](docs/roadmap.md) — current state, phases, backlog IDs
- [Specs](docs/specs/) — authz, grounded chat, client, lifecycle, ops,
  Docker/CI, API contract, AI Core hardening, testing, agents
- [API contract](docs/openapi.yaml) — OpenAPI 3.1
- [Architecture](docs/architecture.md) — components, ownership, flows
- [Development](docs/development.md) — setup, migrations, proto, debugging
- [Security](docs/security.md) — authz model, tokens, SSRF/upload protections
- [Ingestion pipeline](docs/ingestion-pipeline-spec.md) — extractors and limits

## Contributing

See [`CONTRIBUTING.md`](CONTRIBUTING.md). There is no license file in this
repository yet; do not assume a license for redistribution.
