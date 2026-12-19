# Spec 06 — Docker, Compose, CI & Developer Workflow

**Priority:** P2
**Backlog IDs:** `CI-01` … `CI-04`
**Depends on:** `05-observability-ops` (healthchecks), `07-api-contract`
**Blocks:** `09-testing-e2e`, `10-agents-automation`

---

## 1. Goal

A clean checkout plus a `.env` should run the whole stack with one command, and
every push should be checked automatically (Go, Python, client, proto, OpenAPI,
security, images). No more "works on my machine".

## 2. Non-goals

- Kubernetes manifests/Helm (compose for v1).
- Production TLS/ingress (document a reverse-proxy example).
- Multi-arch images (add `linux/arm64` later if needed).

---

## 3. Current state

- No `Dockerfile`, `docker-compose.yml`, `.github/`, `Makefile`, `buf.gen.yaml`,
  or pre-commit config anywhere.
- `server/worker/cmd/worker/main.go:28` and `cmd/migrations/main.go:17` call
  `godotenv.Load("../../.env")` and **fatal if missing** — this breaks in a
  container where env vars are injected.
- `cmd/migrations` is the only migration runner; it reads the same relative
  `.env`.
- Worker listens on hardcoded `:8000` (`cmd/worker/main.go:110`).
- `go.mod` module path is still `github.com/imrishabk/chimera/services/worker`
  after the `services/` → `server/` rename.
- AI Core creates its tables at startup (`app/main.py:21`); there is no
  migration step for `rag_vec`/`chat_history`.

---

## 4. Container images (`CI-01`)

### 4.1 Worker (`server/worker/Dockerfile`)

```dockerfile
# syntax=docker/dockerfile:1
FROM golang:1.26.3 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/worker ./cmd/worker
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrations

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/worker /worker
COPY --from=build /out/migrate /migrate
USER nonroot:nonroot
EXPOSE 8000
ENTRYPOINT ["/worker"]
```

Changes required:
- Make `godotenv.Load` optional (`_ = godotenv.Load(...)`) or remove it; rely on
  env vars in containers.
- Read `HTTP_ADDR` (default `:8000`) instead of hardcoding.
- Use `TMPDIR` for upload staging; ensure the distroless image has a writable
  `/tmp` (it does) or mount a volume.

### 4.2 AI Core (`server/ai-core/Dockerfile`)

```dockerfile
# syntax=docker/dockerfile:1
FROM python:3.11-slim AS base
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
COPY --from=ghcr.io/astral-sh/uv:latest /uv /uvx /bin/
WORKDIR /app
COPY pyproject.toml uv.lock ./
RUN uv sync --frozen --no-dev
COPY app ./app
COPY grpc_gen ./grpc_gen
ENV PATH="/app/.venv/bin:$PATH"
EXPOSE 50051
CMD ["python", "-m", "app.main"]
```

- Generated `grpc_gen` is committed; if not, run `grpcio-tools` in the build.
- Add a `grpc_health_probe` binary or a tiny Python healthcheck for compose.

### 4.3 Client (`client/Dockerfile`)

```dockerfile
# syntax=docker/dockerfile:1
FROM oven/bun:1 AS build
WORKDIR /app
COPY package.json bun.lock ./
RUN bun install --frozen-lockfile
COPY . .
ARG PUBLIC_API_BASE_URL=/api
ENV PUBLIC_API_BASE_URL=$PUBLIC_API_BASE_URL
RUN bun run build

FROM nginx:1.27-alpine
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist /usr/share/nginx/html
EXPOSE 80
```

`client/nginx.conf`:
- Serve `/` with `try_files $uri $uri/ /index.html;`.
- Proxy `/api/` to `http://worker:8000/api/` (keeps the browser same-origin,
  avoids CORS in production).
- Cache immutable assets; no cache for `index.html`.
- Security headers + a strict CSP.

> Astro is static (`output: 'static'`). For deep links, prefer
> `/chat?session=<id>` (see spec 03) or add an nginx fallback to the app shell.
> A dynamic `/chat/[sessionId]` route cannot be statically generated without
> `getStaticPaths`.

---

## 5. Compose stack (`CI-01`)

`docker-compose.yml` (repo root):

```yaml
services:
  db:
    image: pgvector/pgvector:pg17
    environment:
      POSTGRES_USER: ${DB_USERNAME}
      POSTGRES_PASSWORD: ${DB_PASSWORD}
      POSTGRES_DB: ${DB_DATABASE}
    volumes: [pgdata:/var/lib/postgresql/data]
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U $${POSTGRES_USER} -d $${POSTGRES_DB}"]
      interval: 5s
      timeout: 3s
      retries: 10
    networks: [backend]

  migrate:
    build: ./server/worker
    entrypoint: ["/migrate", "up"]
    env_file: .env
    environment:
      DB_HOSTNAME: db
    depends_on:
      db: { condition: service_healthy }
    restart: "no"
    networks: [backend]

  ai-core:
    build: ./server/ai-core
    env_file: .env
    environment:
      DB_HOSTNAME: db
    depends_on:
      db: { condition: service_healthy }
      migrate: { condition: service_completed_successfully }
    expose: ["50051"]
    healthcheck:
      # Add grpc_health_probe to the image (recommended), or ship a
      # scripts/healthcheck.py that calls the grpc_health_v1 service.
      test: ["CMD", "grpc_health_probe", "-addr=:50051"]
      interval: 10s
      timeout: 5s
      retries: 10
    networks: [backend]

  worker:
    build: ./server/worker
    env_file: .env
    environment:
      DB_HOSTNAME: db
      GRPC_AI_HOST: ai-core:50051
      HTTP_ADDR: ":8000"
    depends_on:
      ai-core: { condition: service_healthy }
      migrate: { condition: service_completed_successfully }
    ports: ["8000:8000"]
    healthcheck:
      # Add a -healthcheck flag to cmd/worker that GETs localhost:8000/ready
      # and exits 0/1 (distroless has no curl/wget).
      test: ["CMD", "/worker", "-healthcheck"]
      interval: 10s
      timeout: 3s
      retries: 10
    networks: [backend]

  client:
    build:
      context: ./client
      args: { PUBLIC_API_BASE_URL: /api }
    depends_on:
      worker: { condition: service_healthy }
    ports: ["4321:80"]
    networks: [backend]

volumes:
  pgdata:

networks:
  backend:
    driver: bridge
```

Notes:
- Only `worker` and `client` publish ports; `db` and `ai-core` stay on the
  internal network.
- `ai-core` must not publish `50051`.
- Add `restart: unless-stopped` to long-running services.
- Add a `prometheus`/`grafana` profile (optional) from spec 05.
- Once AI Core migrations exist (spec 08), add an `ai-core-migrate` one-shot
  service (`python -m app.migrate`) and make `ai-core` depend on it. Until then
  AI Core keeps auto-creating its tables at startup.

### 5.1 Environment

- Root `.env` (gitignored) is the single source; `.env.example` documents every
  key.
- Add: `APP_ENV`, `LOG_FORMAT`, `HTTP_ADDR`, `CORS_ALLOWED_ORIGINS`,
  `AI_CORE_SHARED_SECRET`, `EMBED_DIM`, `SHUTDOWN_GRACE_SEC`.
- Compose must not bake secrets into images.

---

## 6. Makefile (`CI-02`)

Root `Makefile`:

```make
.PHONY: dev up down logs ps migrate test lint fmt build proto e2e clean

up:        ; docker compose up --build -d
down:      ; docker compose down -v
logs:      ; docker compose logs -f --tail=100
ps:        ; docker compose ps
migrate:   ; docker compose run --rm migrate

test:      ; $(MAKE) -C server/worker test && $(MAKE) -C server/ai-core test && $(MAKE) -C client test
lint:      ; ... # go vet/golangci-lint, ruff, eslint/biome, buf lint, spectral
fmt:       ; ... # gofmt, ruff format, prettier
build:     ; ... # go build, bun run build
proto:     ; buf generate
e2e:       ; docker compose up -d && cd client && bun run test:e2e
clean:     ; docker compose down -v --remove-orphans && rm -rf client/dist
```

Sub-Makefiles are optional; document the raw commands in README too.

---

## 7. Proto generation

Add `buf.gen.yaml`:

```yaml
version: v2
plugins:
  - remote: buf.build/protocolbuffers/go
    out: server/worker/internal/grpc
    opt: paths=source_relative
  - remote: buf.build/grpc/go
    out: server/worker/internal/grpc
    opt: paths=source_relative
  - local: protoc-gen-python
    out: server/ai-core/grpc_gen/generated
```

- `make proto` regenerates Go + Python.
- CI runs `buf lint` and `buf breaking --against '.git#branch=master'`.
- Commit generated files so builds do not need the toolchain.
- Adjust `go_package` in `proto/ai_core/v1/ai_core.proto` after the module rename
  (`server/worker`).

---

## 8. GitHub Actions (`CI-03`)

`.github/workflows/ci.yml`:

| Job | Steps |
|---|---|
| `go` | setup-go 1.26 + cache → `go vet ./...` → `go test -race ./...` → `golangci-lint run` |
| `python` | `astral-sh/setup-uv` → `uv sync --frozen` → `ruff check` → `ruff format --check` → `pytest -q` |
| `client` | `oven-sh/setup-bun` → `bun install --frozen-lockfile` → `bun run lint` → `bun run test` → `bun run build` |
| `proto` | `buf lint` → `buf breaking --against '.git#branch=master'` |
| `openapi` | `spectral lint docs/openapi.yaml` |
| `docker` | `docker/build-push-action` matrix (worker, ai-core, client), `push: false` |
| `security` | `gosec`, `govulncheck`, `pip-audit`, `bun audit`, `trivy fs` |

Use `paths` filters so a docs-only PR skips builds. Cache Go modules, uv, bun.

`.github/workflows/e2e.yml`:
- `docker compose up -d --build` with a CI `.env`.
- Wait for `/ready`.
- `cd client && bun run test:e2e`.
- Upload Playwright traces/screenshots on failure.
- `docker compose logs` on failure.

`.github/workflows/release.yml`:
- On `v*` tag: build and push images to GHCR
  (`ghcr.io/imrishabk/chimera-worker`, `-ai-core`, `-client`) with `sha` and
  semver tags.
- Generate an SBOM (`syft`) and attach it.

Required checks on `master`: `go`, `python`, `client`, `proto`, `openapi`.

---

## 9. Pre-commit (`CI-04`)

`.pre-commit-config.yaml`:

```yaml
repos:
  - repo: https://github.com/pre-commit/pre-commit-hooks
    rev: v4.6.0
    hooks: [trailing-whitespace, end-of-file-fixer, check-yaml, check-merge-conflict, detect-private-key]
  - repo: local
    hooks:
      - id: gofmt
        name: gofmt
        entry: gofmt -w
        language: system
        files: \.go$
      - id: go-vet
        name: go vet
        entry: bash -c 'cd server/worker && go vet ./...'
        language: system
        pass_filenames: false
      - id: ruff
        name: ruff
        entry: ruff check --fix
        language: system
        files: \.py$
      - id: buf-lint
        name: buf lint
        entry: buf lint
        language: system
        pass_filenames: false
```

Also add `.editorconfig` and a `CONTRIBUTING.md` with the workflow.

---

## 10. Acceptance criteria

1. `cp .env.example .env` + `docker compose up --build` starts db, migrations,
   AI Core, worker, and client; `http://localhost:4321` loads the app and
   `http://localhost:8000/ready` is 200.
2. `make test` runs all three suites locally.
3. CI is green on a PR and blocks merge on the required checks.
4. Images build reproducibly; no secrets in layers; worker image is distroless.
5. `buf generate` reproduces committed generated code.
6. `docker compose down -v` leaves no state.

## 11. Checklist

- [ ] Make dotenv optional; `HTTP_ADDR` config
- [ ] Worker Dockerfile (multi-stage, distroless)
- [ ] AI Core Dockerfile (uv, healthcheck)
- [ ] Client Dockerfile + nginx config (proxy, SPA fallback, CSP)
- [ ] `docker-compose.yml` with healthchecks + migrate job
- [ ] `.dockerignore` for each context
- [ ] Root `Makefile`
- [ ] `buf.gen.yaml` + `make proto`
- [ ] CI workflows (ci, e2e, release, security)
- [ ] Pre-commit + `.editorconfig` + `CONTRIBUTING.md`
- [ ] README quickstart verified from a clean clone
- [ ] Optional Prometheus/Grafana profile
