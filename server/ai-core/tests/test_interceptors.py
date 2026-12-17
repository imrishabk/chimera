from types import SimpleNamespace

import grpc
import pytest
import structlog
from fakes import AbortError, FakeContext
from structlog.testing import capture_logs

from app.grpc.interceptors import (
    AuthInterceptor,
    LoggingInterceptor,
    RequestIDInterceptor,
)


def make_handler(behavior):
    return grpc.unary_unary_rpc_method_handler(behavior)


def details(method):
    return SimpleNamespace(method=method)


def continuation_for(handler):
    async def continuation(_details):
        return handler

    return continuation


async def invoke(interceptor, behavior, method, context):
    handler = await interceptor.intercept_service(
        continuation_for(make_handler(behavior)), details(method)
    )
    return await handler.unary_unary(None, context)


async def test_auth_rejects_missing_secret():
    interceptor = AuthInterceptor("s3cret")
    context = FakeContext()

    async def behavior(request, ctx):
        return "ok"

    with pytest.raises(AbortError):
        await invoke(interceptor, behavior, "/ai_core.v1.AIService/Chat", context)

    assert context.aborted[0] == grpc.StatusCode.UNAUTHENTICATED


async def test_auth_accepts_bearer_and_header():
    interceptor = AuthInterceptor("s3cret")

    async def behavior(request, context):
        return "ok"

    bearer = FakeContext(metadata=(("authorization", "Bearer s3cret"),))
    assert await invoke(interceptor, behavior, "/ai_core.v1.AIService/Chat", bearer) == "ok"

    header = FakeContext(metadata=(("x-ai-core-secret", "s3cret"),))
    assert await invoke(interceptor, behavior, "/ai_core.v1.AIService/Chat", header) == "ok"


async def test_auth_rejects_wrong_secret():
    interceptor = AuthInterceptor("s3cret")
    context = FakeContext(metadata=(("authorization", "Bearer nope"),))

    async def behavior(request, ctx):
        return "ok"

    with pytest.raises(AbortError):
        await invoke(interceptor, behavior, "/ai_core.v1.AIService/Chat", context)
    assert context.aborted[0] == grpc.StatusCode.UNAUTHENTICATED


async def test_auth_exempts_health_and_reflection():
    interceptor = AuthInterceptor("s3cret")

    async def behavior(request, context):
        return "ok"

    health = await invoke(interceptor, behavior, "/grpc.health.v1.Health/Check", FakeContext())
    reflection = await invoke(
        interceptor,
        behavior,
        "/grpc.reflection.v1alpha.ServerReflection/ServerReflectionInfo",
        FakeContext(),
    )
    assert health == "ok"
    assert reflection == "ok"


async def test_auth_disabled_with_empty_secret():
    interceptor = AuthInterceptor("")

    async def behavior(request, context):
        return "ok"

    assert await invoke(interceptor, behavior, "/ai_core.v1.AIService/Chat", FakeContext()) == "ok"


async def test_request_id_is_bound_from_metadata():
    interceptor = RequestIDInterceptor()
    seen = {}

    async def behavior(request, context):
        seen.update(structlog.contextvars.get_contextvars())
        return "ok"

    context = FakeContext(metadata=(("x-request-id", "req-123"),))
    assert await invoke(interceptor, behavior, "/ai_core.v1.AIService/Chat", context) == "ok"
    assert seen["request_id"] == "req-123"
    # Unbound after the call.
    assert "request_id" not in structlog.contextvars.get_contextvars()


async def test_request_id_is_generated_when_missing():
    interceptor = RequestIDInterceptor()
    seen = {}

    async def behavior(request, context):
        seen.update(structlog.contextvars.get_contextvars())
        return "ok"

    await invoke(interceptor, behavior, "/ai_core.v1.AIService/Chat", FakeContext())
    assert len(seen["request_id"]) == 32


async def test_logging_records_status_and_identifiers():
    interceptor = LoggingInterceptor()

    async def behavior(request, context):
        return "ok"

    context = FakeContext()
    context.set_code(grpc.StatusCode.OK)
    request = SimpleNamespace(session_id="session-1")
    handler = await interceptor.intercept_service(
        continuation_for(make_handler(behavior)),
        details("/ai_core.v1.AIService/Chat"),
    )

    with capture_logs() as logs:
        await handler.unary_unary(request, context)

    event = next(item for item in logs if item["event"] == "grpc.request")
    assert event["method"] == "/ai_core.v1.AIService/Chat"
    assert event["status"] == "OK"
    assert event["session_id"] == "session-1"
    assert "duration_ms" in event
    assert "content" not in event


async def test_logging_marks_errors_as_internal_without_exception_text():
    interceptor = LoggingInterceptor()

    async def behavior(request, context):
        raise RuntimeError("secret")

    context = FakeContext()
    handler = await interceptor.intercept_service(
        continuation_for(make_handler(behavior)),
        details("/ai_core.v1.AIService/Chat"),
    )

    with capture_logs() as logs:
        with pytest.raises(RuntimeError):
            await handler.unary_unary(SimpleNamespace(), context)

    event = next(item for item in logs if item["event"] == "grpc.request")
    assert event["status"] == "INTERNAL"
    assert "secret" not in event
