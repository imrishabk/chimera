# Contributing to Chimera

Thanks for helping build Chimera. This document covers the local workflow,
checks, and conventions. The user-facing quickstart lives in `README.md`.

## Prerequisites

| Tool | Version | Used for |
|---|---|---|
| Go | 1.26.3+ | worker |
| Python | 3.11+ | AI Core |
| [uv](https://docs.astral.sh/uv/) | latest | Python env + dependencies |
| [Bun](https://bun.sh/) | 1.4+ | client |
| Docker + Compose | recent | full stack, images |
| [buf](https://buf.build/) | 1.50+ | proto lint/generation |
| pre-commit | latest | local commit hooks (optional) |

## First setup

```bash
git clone https://github.com/imrishabk/chimera.git
cd chimera
cp .env.example .env      # fill in DB_* and PROVIDER_API_KEY
make up                   # build + start db, migrate, ai-core, worker, client
```

- App: <http://localhost:4321>
- Worker API: <http://localhost:8000>
- Health (liveness): <http://localhost:8000/health>
- Readiness: `/ready` once spec 05 (OPS-02) lands.

Stop with `make down` (removes the pgdata volume) or `docker compose down`.

## Everyday commands

| Command | What it does |
|---|---|
| `make up` / `make down` | start / stop the composed stack |
| `make logs` / `make ps` | follow logs / show status |
| `make migrate` | run the one-shot migration service |
| `make test` | Go race tests, pytest, client Vitest |
| `make lint` | go vet (+ golangci-lint), ruff, client lint/check, buf lint |
| `make fmt` | gofmt, ruff format, client formatter if configured |
| `make build` | Go binaries + Astro production build |
| `make proto` | regenerate protobuf code (`buf generate`) |
| `make e2e` | compose stack + Playwright |
| `make clean` | stop everything, delete `client/dist` |

Raw commands, if you prefer not to use the Makefile:

```bash
# Worker
cd server/worker
go vet ./...
go test -race ./...

# AI Core
cd server/ai-core
uv sync --frozen
uv run pytest -q
uv run --with ruff ruff check .

# Client
cd client
bun install --frozen-lockfile
bun run test
bun run build
```

## Protobuf changes

The canonical contract is `proto/ai_core/v1/ai_core.proto`.

1. Edit the proto.
2. Run `make proto` from the repo root. It runs `buf generate` for Go and
   `protoc_builtin: python` for Python messages, then `grpcio-tools` (the
   `proto-python` target) for `ai_core_pb2.py`, the `.pyi` stub and the gRPC
   servicer bindings.
3. Commit the generated Go and Python files.

Generated Python stubs live under `server/ai-core/grpc_gen/generated` and are
currently gitignored; the AI Core image regenerates them from `proto/` at build
time as a safety net. CI runs `buf lint proto` and, on pull requests,
`buf breaking proto` against the base branch.

## Pre-commit

```bash
pipx install pre-commit   # or: uv tool install pre-commit
pre-commit install
pre-commit run --all-files
```

Hooks run gofmt, `go vet`, ruff, buf lint, and the standard whitespace/YAML/
secret checks.

## Pull requests

- Keep changes scoped; do not mix refactors with feature work.
- Add or update tests for behaviour changes.
- Update the OpenAPI spec (`docs/openapi.yaml`) when routes change.
- Ensure `make lint` and `make test` pass locally.
- CI must be green for `go`, `python`, `client`, `proto`, and `openapi`.
  `docker` and `security` run on every push but are advisory unless promoted
  to required checks.
- Never commit `.env`, API keys, tokens, or database dumps.

## Code conventions

- **Go:** `gofmt`, `go vet`, wrap errors with context, use `request_id` in logs
  when available. Keep handlers thin; business logic belongs in `internal/service`.
- **Python:** ruff defaults, type hints on public functions, no secrets in logs,
  structured `structlog` fields (`request_id`, `session_id`, `job_id`).
- **Client:** TypeScript, Astro/React islands, no direct provider calls from the
  browser — everything goes through the worker `/api`.
- **Commits:** imperative mood, short subject, body explains the "why".

## Environment keys

`.env.example` is the source of truth. For the compose stack you need at least:

- `DB_USERNAME`, `DB_PASSWORD`, `DB_DATABASE`, `DB_PORT`
- `GRPC_AI_HOST` (compose overrides this to `ai-core:50051`)
- `PROVIDER_API_KEY`, `MODEL_PROVIDER`, `CHAT_MODEL`, `EMBED_MODEL`
- `USER_SESSION_TOKEN_BYTES`
- `EMBED_DIM` (must match the `rag_vec` column)
- `APP_ENV`, `LOG_FORMAT`, `CORS_ALLOWED_ORIGINS`, `AI_CORE_SHARED_SECRET`,
  `HTTP_ADDR`, `SHUTDOWN_GRACE_SEC` once the corresponding specs land.

Service names (`db`, `ai-core`, `worker`) and the internal `DB_PORT=5432` are
set by `docker-compose.yml`; do not point containers at localhost.

## Reporting issues

Include the output of `docker compose ps`, relevant `docker compose logs`, and
the failing command. Redact secrets and document content.
