# syntax=docker/dockerfile:1

# --- Protobuf generation ---------------------------------------------------
# Generated Python stubs are gitignored in this repository, so regenerate them
# from the canonical contract on every build. This keeps the image and
# proto/ai_core/v1/ai_core.proto from drifting. The build context must be the
# repository root (see docker-compose.yml) so proto/ is available.
FROM python:3.11-slim AS protogen

COPY --from=ghcr.io/astral-sh/uv:latest /uv /uvx /bin/

WORKDIR /src

COPY proto ./proto

RUN mkdir -p /out \
    && uv run --no-project --with grpcio-tools==1.85.4 python -m grpc_tools.protoc \
        -I proto \
        --python_out=/out \
        --pyi_out=/out \
        --grpc_python_out=/out \
        proto/ai_core/v1/ai_core.proto \
    && find /out -type d -exec touch {}/__init__.py \;

# --- Runtime ---------------------------------------------------------------
FROM python:3.11-slim AS runtime

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PYTHONPATH=/app \
    UV_COMPILE_BYTECODE=1 \
    UV_LINK_MODE=copy

COPY --from=ghcr.io/astral-sh/uv:latest /uv /uvx /bin/

WORKDIR /app

# Install dependencies from the lockfile only; never install the dev group in
# the runtime image.
COPY server/ai-core/pyproject.toml server/ai-core/uv.lock ./
RUN uv sync --frozen --no-dev

COPY server/ai-core/app ./app
COPY server/ai-core/migrations ./migrations
COPY server/ai-core/grpc_gen/__init__.py ./grpc_gen/__init__.py
COPY --from=protogen /out ./grpc_gen/generated

# Compose healthcheck. grpcio-health-checking is a runtime dependency; until
# spec 05 (OPS-02) registers grpc.health.v1 we fall back to the custom
# AIService.Health RPC.
RUN cat > /usr/local/bin/ai-core-healthcheck <<'PY'
#!/usr/bin/env python3
"""Probe the local AI Core gRPC server and exit 0 (SERVING) or 1."""

import sys

import grpc
from grpc_health.v1 import health_pb2, health_pb2_grpc


def main() -> int:
    address = sys.argv[1] if len(sys.argv) > 1 else "127.0.0.1:50051"

    with grpc.insecure_channel(address) as channel:
        # Preferred: standard gRPC health service (registered by spec 05).
        try:
            stub = health_pb2_grpc.HealthStub(channel)
            response = stub.Check(health_pb2.HealthCheckRequest(service=""), timeout=3)
            return 0 if response.status == health_pb2.HealthCheckResponse.SERVING else 1
        except grpc.RpcError:
            pass

        # Fallback: custom AIService.Health RPC (current implementation).
        try:
            from grpc_gen import ai_core_pb2, ai_core_pb2_grpc

            stub = ai_core_pb2_grpc.AIServiceStub(channel)
            response = stub.Health(ai_core_pb2.HealthRequest(), timeout=3)
        except Exception as exc:  # noqa: BLE001 - report any probe failure
            print(f"ai-core healthcheck failed: {exc}", file=sys.stderr)
            return 1

        if response.status != "healthy":
            print(f"ai-core unhealthy: {response.status}", file=sys.stderr)
            return 1
        return 0


if __name__ == "__main__":
    sys.exit(main())
PY

RUN chmod 0755 /usr/local/bin/ai-core-healthcheck

ENV PATH="/app/.venv/bin:$PATH"

EXPOSE 50051

CMD ["python", "-m", "app.main"]
