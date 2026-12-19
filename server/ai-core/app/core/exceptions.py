import inspect
from collections.abc import Callable
from contextlib import aclosing
from functools import wraps

import grpc
import structlog

logger = structlog.get_logger()


class AIServiceError(Exception):
    """Base exception for AI service errors.

    Subclasses map to a gRPC status code. The error message is exposed to the
    caller, so it must never contain secrets, prompts, or document content.
    """

    grpc_code = grpc.StatusCode.INTERNAL


class ValidationError(AIServiceError):
    grpc_code = grpc.StatusCode.INVALID_ARGUMENT


class NotFoundError(AIServiceError):
    grpc_code = grpc.StatusCode.NOT_FOUND


class ExternalServiceError(AIServiceError):
    grpc_code = grpc.StatusCode.UNAVAILABLE


class UnavailableError(ExternalServiceError):
    """Provider/database/vector store is unavailable."""


class ResourceExhaustedError(AIServiceError):
    grpc_code = grpc.StatusCode.RESOURCE_EXHAUSTED


def handle_grpc_errors(method: Callable) -> Callable:
    """Translate service exceptions into gRPC failures.

    Unary handlers must fail the RPC (never return an empty success message).
    Streaming handlers set the status and stop iterating; they must not emit a
    fake terminal ``done=True`` frame after an error.
    """

    if inspect.isasyncgenfunction(method):

        @wraps(method)
        async def stream_wrapper(self, request, context: grpc.aio.ServicerContext):
            try:
                # aclosing: when the client disconnects, close the handler
                # deterministically so its finally blocks (e.g. persisting a
                # partial reply) run now, not at garbage collection.
                async with aclosing(method(self, request, context)) as stream:
                    async for item in stream:
                        yield item
            except AIServiceError as e:
                _set_error(context, e.grpc_code, str(e))
                logger.warning(
                    "Service error",
                    method=method.__name__,
                    code=e.grpc_code.name,
                    error=str(e),
                )
                return
            except Exception as e:  # noqa: BLE001
                _set_error(context, grpc.StatusCode.INTERNAL, "Internal server error")
                logger.exception("Unhandled error", method=method.__name__, error=str(e))
                return

        return stream_wrapper

    @wraps(method)
    async def unary_wrapper(self, request, context: grpc.aio.ServicerContext):
        try:
            return await method(self, request, context)
        except AIServiceError as e:
            logger.warning(
                "Service error",
                method=method.__name__,
                code=e.grpc_code.name,
                error=str(e),
            )
            await _abort(context, e.grpc_code, str(e))
        except Exception as e:  # noqa: BLE001
            logger.exception("Unhandled error", method=method.__name__, error=str(e))
            await _abort(context, grpc.StatusCode.INTERNAL, "Internal server error")

    return unary_wrapper


def _set_error(
    context: grpc.aio.ServicerContext | None,
    code: grpc.StatusCode,
    details: str,
) -> None:
    if context is None:
        return
    context.set_code(code)
    context.set_details(details)


async def _abort(
    context: grpc.aio.ServicerContext | None,
    code: grpc.StatusCode,
    details: str,
) -> None:
    """Abort the RPC. ``context.abort`` raises, so this never returns."""
    if context is None:
        raise AIServiceError(details)
    await context.abort(code, details)
    # ``abort`` is expected to raise; guard against a non-conforming context.
    raise AIServiceError(details)
