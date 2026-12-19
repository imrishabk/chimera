import asyncio
import signal
import sys

import structlog

from app.core.config import get_settings
from app.core.logging import configure_logging
from app.grpc.server import serve_grpc
from app.migrate import pending_versions
from app.services.db import close_pool
from app.services.vector_store import verify_embedding_dimension

logger = structlog.get_logger()


async def validate_startup() -> None:
    """Fail fast on a stale schema or an embedding-dimension mismatch."""
    pending = await pending_versions()
    if pending:
        raise RuntimeError(
            "pending migrations: "
            + ", ".join(pending)
            + "; run `python -m app.migrate` before starting AI Core"
        )
    await verify_embedding_dimension()


async def main():
    configure_logging()
    settings = get_settings()
    logger.info("Starting AI Core service", version=settings.version)

    try:
        await validate_startup()
    except Exception as exc:  # noqa: BLE001
        logger.error("Startup validation failed", error=str(exc))
        await close_pool()
        sys.exit(1)

    server = await serve_grpc(port=settings.grpc_port, settings=settings)

    stop_event = asyncio.Event()

    def shutdown():
        logger.info("Shutdown signal received")
        stop_event.set()

    loop = asyncio.get_running_loop()
    for sig in (signal.SIGTERM, signal.SIGINT):
        loop.add_signal_handler(sig, shutdown)

    await stop_event.wait()
    logger.info("Shutting down AI Core service")
    await server.stop(grace=5)
    await close_pool()
    logger.info("gRPC server stopped")


if __name__ == "__main__":
    asyncio.run(main())
