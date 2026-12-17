import socket

import grpc
import pytest
from fakes import FakeContext
from grpc_health.v1 import health_pb2

from app.core.config import Settings
from app.grpc import health as health_module
from app.grpc.health import DatabaseHealthServicer
from app.grpc.server import serve_grpc
from grpc_gen import ai_core_pb2, ai_core_pb2_grpc


def free_port() -> int:
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def test_reflection_only_outside_production():
    assert Settings(_env_file=None, app_env="development").reflection_enabled is True
    assert Settings(_env_file=None, app_env="production").reflection_enabled is False
    assert (
        Settings(_env_file=None, app_env="production", grpc_reflection=True).reflection_enabled
        is True
    )


async def test_health_servicer_reports_serving(monkeypatch):
    async def healthy():
        return True

    monkeypatch.setattr(health_module, "db_healthy", healthy)
    response = await DatabaseHealthServicer().Check(
        health_pb2.HealthCheckRequest(service=""), FakeContext()
    )
    assert response.status == health_pb2.HealthCheckResponse.SERVING


async def test_health_servicer_reports_not_serving(monkeypatch):
    async def unhealthy():
        return False

    monkeypatch.setattr(health_module, "db_healthy", unhealthy)
    response = await DatabaseHealthServicer().Check(
        health_pb2.HealthCheckRequest(service=""), FakeContext()
    )
    assert response.status == health_pb2.HealthCheckResponse.NOT_SERVING


async def test_health_servicer_rejects_unknown_service(monkeypatch):
    async def healthy():
        return True

    monkeypatch.setattr(health_module, "db_healthy", healthy)
    context = FakeContext()
    from fakes import AbortError

    with pytest.raises(AbortError):
        await DatabaseHealthServicer().Check(
            health_pb2.HealthCheckRequest(service="other.Service"), context
        )
    assert context.aborted[0] == grpc.StatusCode.NOT_FOUND


async def test_grpc_requires_shared_secret():
    settings = Settings(
        _env_file=None,
        ai_core_shared_secret="s3cret",
        grpc_max_message_bytes=1024 * 1024,
    )
    port = free_port()
    server = await serve_grpc(port=port, settings=settings)
    try:
        async with grpc.aio.insecure_channel(f"127.0.0.1:{port}") as channel:
            stub = ai_core_pb2_grpc.AIServiceStub(channel)
            request = ai_core_pb2.ChatRequest(
                session_id="session-1",
                messages=[ai_core_pb2.Message(role="user", content="hi")],
            )
            with pytest.raises(grpc.aio.AioRpcError) as exc_info:
                await stub.Chat(request)
            assert exc_info.value.code() == grpc.StatusCode.UNAUTHENTICATED
    finally:
        await server.stop(0)


async def test_grpc_rejects_oversized_messages():
    settings = Settings(
        _env_file=None,
        ai_core_shared_secret="",
        grpc_max_message_bytes=1024,
    )
    port = free_port()
    server = await serve_grpc(port=port, settings=settings)
    try:
        async with grpc.aio.insecure_channel(f"127.0.0.1:{port}") as channel:
            stub = ai_core_pb2_grpc.AIServiceStub(channel)
            request = ai_core_pb2.ChatRequest(
                session_id="session-1",
                messages=[ai_core_pb2.Message(role="user", content="x" * 4096)],
            )
            with pytest.raises(grpc.aio.AioRpcError) as exc_info:
                await stub.Chat(request)
            assert exc_info.value.code() == grpc.StatusCode.RESOURCE_EXHAUSTED
    finally:
        await server.stop(0)
