import grpc
import pytest
import structlog
from fakes import FakeContext

from app.core.config import get_settings


@pytest.fixture(autouse=True)
def clear_settings_cache():
    get_settings.cache_clear()
    structlog.contextvars.clear_contextvars()
    yield
    get_settings.cache_clear()
    structlog.contextvars.clear_contextvars()


@pytest.fixture
def fake_context():
    return FakeContext()


@pytest.fixture
def status_ok():
    return grpc.StatusCode.OK
