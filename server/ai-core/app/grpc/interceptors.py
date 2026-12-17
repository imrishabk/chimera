"""gRPC interceptors: shared-secret auth, request ids and structured logs."""

from __future__ import annotations

import hmac
import time
import uuid

import grpc
import structlog

logger = structlog.get_logger()

_AUTH_METADATA_KEYS = ("authorization", "x-ai-core-secret", "x-shared-secret")
_REQUEST_ID_METADATA_KEYS = ("x-request-id", "x-correlation-id")
_EXEMPT_PREFIXES = (
    "/grpc.health.v1.Health/",
    "/grpc.reflection.",
)


def _metadata_value(context: grpc.aio.ServicerContext, keys: tuple[str, ...]) -> str:
    values: dict[str, str] = {}
    for key, value in context.invocation_metadata():
        values[key.lower()] = value
    for key in keys:
        if key in values:
            return values[key]
    return ""


def _is_exempt(method: str | None) -> bool:
    return bool(method and method.startswith(_EXEMPT_PREFIXES))


def _wrap_handler(handler, unary_wrapper, stream_wrapper):
    """Return a copy of ``handler`` with our wrappers applied."""
    if handler is None:
        return None
    if getattr(handler, "unary_unary", None) is not None:
        handler = handler._replace(unary_unary=unary_wrapper(handler.unary_unary))
    if getattr(handler, "unary_stream", None) is not None:
        handler = handler._replace(unary_stream=stream_wrapper(handler.unary_stream))
    return handler


def _extract_bearer(value: str) -> str:
    if value.lower().startswith("bearer "):
        return value[7:].strip()
    return value.strip()


class AuthInterceptor(grpc.aio.ServerInterceptor):
    """Reject calls that do not present ``AI_CORE_SHARED_SECRET``.

    Health and server-reflection methods are exempt so orchestrators can probe
    the process. An empty secret disables authentication (development only).
    """

    def __init__(self, secret: str | None = None) -> None:
        from app.core.config import get_settings

        self._secret = secret if secret is not None else get_settings().ai_core_shared_secret

    async def intercept_service(self, continuation, handler_call_details):
        handler = await continuation(handler_call_details)
        method = handler_call_details.method
        if not self._secret or _is_exempt(method):
            return handler

        async def check(context: grpc.aio.ServicerContext) -> None:
            supplied = _extract_bearer(_metadata_value(context, _AUTH_METADATA_KEYS))
            if not supplied or not hmac.compare_digest(supplied, self._secret):
                logger.warning("gRPC authentication failed", method=method)
                await context.abort(
                    grpc.StatusCode.UNAUTHENTICATED,
                    "missing or invalid shared secret",
                )

        def unary_wrapper(behavior):
            async def wrapper(request, context):
                await check(context)
                return await behavior(request, context)

            return wrapper

        def stream_wrapper(behavior):
            async def wrapper(request, context):
                await check(context)
                async for item in behavior(request, context):
                    yield item

            return wrapper

        return _wrap_handler(handler, unary_wrapper, stream_wrapper)


class RequestIDInterceptor(grpc.aio.ServerInterceptor):
    """Bind ``x-request-id`` (or a generated id) to structlog context."""

    async def intercept_service(self, continuation, handler_call_details):
        handler = await continuation(handler_call_details)

        def request_id_for(context: grpc.aio.ServicerContext) -> str:
            value = _metadata_value(context, _REQUEST_ID_METADATA_KEYS).strip()
            if not value or len(value) > 128:
                return uuid.uuid4().hex
            return value

        def unary_wrapper(behavior):
            async def wrapper(request, context):
                structlog.contextvars.bind_contextvars(request_id=request_id_for(context))
                try:
                    return await behavior(request, context)
                finally:
                    structlog.contextvars.unbind_contextvars("request_id")

            return wrapper

        def stream_wrapper(behavior):
            async def wrapper(request, context):
                structlog.contextvars.bind_contextvars(request_id=request_id_for(context))
                try:
                    async for item in behavior(request, context):
                        yield item
                finally:
                    structlog.contextvars.unbind_contextvars("request_id")

            return wrapper

        return _wrap_handler(handler, unary_wrapper, stream_wrapper)


class LoggingInterceptor(grpc.aio.ServerInterceptor):
    """Log method, duration, status and identifiers. Never message content."""

    async def intercept_service(self, continuation, handler_call_details):
        handler = await continuation(handler_call_details)
        method = handler_call_details.method or "unknown"

        def log(
            context: grpc.aio.ServicerContext,
            request,
            started: float,
            error: BaseException | None = None,
        ) -> None:
            code = context.code()
            status = code.name if code is not None else "UNKNOWN"
            if error is not None and code is None:
                status = grpc.StatusCode.INTERNAL.name
            logger.info(
                "grpc.request",
                method=method,
                duration_ms=round((time.perf_counter() - started) * 1000, 2),
                status=status,
                session_id=getattr(request, "session_id", None) or None,
                request_id=structlog.contextvars.get_contextvars().get("request_id"),
            )

        def unary_wrapper(behavior):
            async def wrapper(request, context):
                started = time.perf_counter()
                try:
                    response = await behavior(request, context)
                    log(context, request, started)
                    return response
                except BaseException as exc:  # noqa: BLE001
                    log(context, request, started, error=exc)
                    raise

            return wrapper

        def stream_wrapper(behavior):
            async def wrapper(request, context):
                started = time.perf_counter()
                try:
                    async for item in behavior(request, context):
                        yield item
                    log(context, request, started)
                except BaseException as exc:  # noqa: BLE001
                    log(context, request, started, error=exc)
                    raise

            return wrapper

        return _wrap_handler(handler, unary_wrapper, stream_wrapper)
