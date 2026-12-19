SHELL := /bin/bash
.DEFAULT_GOAL := help

.PHONY: help up down logs ps migrate test lint fmt build proto proto-python e2e clean docker-build

help: ## Show available targets
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-16s\033[0m %s\n", $$1, $$2}'

up: ## Build and start the full stack in the background
	docker compose up --build -d

down: ## Stop the stack and remove volumes
	docker compose down -v --remove-orphans

logs: ## Follow logs from all services
	docker compose logs -f --tail=100

ps: ## Show service status
	docker compose ps

migrate: ## Run database migrations in a one-shot container
	docker compose run --rm migrate

docker-build: ## Build all images without starting the stack
	docker compose build

test: ## Run worker, AI Core and client test suites
	cd server/worker && go test -race ./...
	cd server/ai-core && uv run --frozen pytest -q
	cd client && bun run test

lint: ## Run linters for all components
	cd server/worker && go vet ./...
	@if command -v golangci-lint >/dev/null 2>&1; then \
		cd server/worker && golangci-lint run; \
	else \
		echo "golangci-lint not installed; skipping"; \
	fi
	cd server/ai-core && uv run --frozen --with ruff ruff check .
	cd server/ai-core && uv run --frozen --with ruff ruff format --check .
	@if grep -q '"lint"' client/package.json; then \
		cd client && bun run lint; \
	else \
		cd client && bun run check; \
	fi
	@if command -v buf >/dev/null 2>&1; then \
		buf lint proto; \
	else \
		echo "buf not installed; skipping proto lint"; \
	fi

fmt: ## Format Go, Python and client sources
	cd server/worker && gofmt -w .
	cd server/ai-core && uv run --frozen --with ruff ruff format .
	@if grep -q '"format"' client/package.json; then \
		cd client && bun run format; \
	else \
		echo "no client format script; skipping"; \
	fi

build: ## Build worker binaries and the client bundle
	cd server/worker && go build ./...
	cd client && bun run build

proto: ## Regenerate Go and Python protobuf code
	buf generate
	$(MAKE) proto-python

proto-python: ## Regenerate Python stubs (pb2, pyi, gRPC) with grpcio-tools
	cd server/ai-core && uv run --frozen --with grpcio-tools==1.85.4 python -m grpc_tools.protoc \
		-I ../../proto \
		--python_out=grpc_gen/generated \
		--pyi_out=grpc_gen/generated \
		--grpc_python_out=grpc_gen/generated \
		../../proto/ai_core/v1/ai_core.proto
	cd server/ai-core && for d in $$(find grpc_gen/generated -type d); do touch "$$d/__init__.py"; done

e2e: ## Start the stack and run Playwright end-to-end tests
	docker compose up --build -d
	@echo "Waiting for worker health ..."
	@for i in $$(seq 1 60); do \
		if curl -fsS http://localhost:8000/health >/dev/null 2>&1 \
			|| curl -fsS http://localhost:8000/api/health >/dev/null 2>&1; then break; fi; \
		sleep 2; \
	done
	cd client && bun run test:e2e

clean: ## Stop the stack and remove build output
	docker compose down -v --remove-orphans
	rm -rf client/dist client/.astro
