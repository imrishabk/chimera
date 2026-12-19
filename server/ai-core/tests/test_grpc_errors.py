import grpc
import pytest
from fakes import AbortError, FakeContext

from app.core.exceptions import (
    UnavailableError,
    ValidationError,
    handle_grpc_errors,
)


class UnaryService:
    @handle_grpc_errors
    async def fail(self, request, context):
        raise ValidationError("bad input")

    @handle_grpc_errors
    async def explode(self, request, context):
        raise RuntimeError("secret internals")


class StreamService:
    @handle_grpc_errors
    async def partial(self, request, context):
        yield "first"
        raise UnavailableError("provider down")

    @handle_grpc_errors
    async def explode(self, request, context):
        yield "first"
        raise RuntimeError("secret internals")


async def test_unary_error_aborts_rpc():
    context = FakeContext()
    with pytest.raises(AbortError):
        await UnaryService().fail(None, context)

    assert context.aborted[0] == grpc.StatusCode.INVALID_ARGUMENT
    assert context.aborted[1] == "bad input"


async def test_unary_unexpected_error_is_internal_and_not_leaked():
    context = FakeContext()
    with pytest.raises(AbortError):
        await UnaryService().explode(None, context)

    assert context.aborted[0] == grpc.StatusCode.INTERNAL
    assert context.aborted[1] == "Internal server error"
    assert "secret internals" not in context.aborted[1]


async def test_stream_error_sets_code_and_stops():
    context = FakeContext()
    chunks = [chunk async for chunk in StreamService().partial(None, context)]

    assert chunks == ["first"]
    assert context.code() == grpc.StatusCode.UNAVAILABLE
    assert context.details == "provider down"


async def test_stream_unexpected_error_sets_internal_without_fake_success():
    context = FakeContext()
    chunks = [chunk async for chunk in StreamService().explode(None, context)]

    assert chunks == ["first"]
    assert context.code() == grpc.StatusCode.INTERNAL
    assert context.details == "Internal server error"


async def test_stream_success_has_no_error_code():
    class OkService:
        @handle_grpc_errors
        async def stream(self, request, context):
            yield "one"
            yield "two"

    context = FakeContext()
    chunks = [chunk async for chunk in OkService().stream(None, context)]
    assert chunks == ["one", "two"]
    assert context.code() is None
