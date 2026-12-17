"""Shared PostgreSQL access helpers.

A small ``psycopg_pool`` pool is used for health checks, schema verification
and chat history. ``PGVectorStore`` keeps its own pool internally; this module
deliberately avoids reaching into it.
"""

from __future__ import annotations

import asyncio

import structlog
from psycopg import OperationalError
from psycopg_pool import AsyncConnectionPool

from app.core.config import get_settings

logger = structlog.get_logger()

_pool: AsyncConnectionPool | None = None
_pool_lock = asyncio.Lock()


def connection_string() -> str:
    settings = get_settings()
    return (
        f"postgresql://{settings.db_username}:{settings.db_password}"
        f"@{settings.db_hostname}:{settings.db_port}/{settings.db_database}"
    )


async def get_pool() -> AsyncConnectionPool:
    """Return an open pool, creating/reopening it as needed.

    ``psycopg_pool`` reconnects broken connections on its own; recreating the
    pool here covers the case where the pool itself was closed (e.g. after a
    previous fatal database error).
    """
    global _pool
    async with _pool_lock:
        if _pool is None or _pool.closed:
            settings = get_settings()
            pool = AsyncConnectionPool(
                conninfo=connection_string(),
                min_size=settings.chat_history_pool_min_size,
                max_size=settings.chat_history_pool_max_size,
                open=False,
                check=AsyncConnectionPool.check_connection,
                timeout=settings.chat_history_pool_timeout_sec,
            )
            await pool.open(wait=True, timeout=settings.chat_history_pool_timeout_sec)
            _pool = pool
            logger.info("Database pool opened")
        return _pool


async def reset_pool() -> None:
    """Close and forget the current pool so the next call reconnects."""
    global _pool
    async with _pool_lock:
        pool, _pool = _pool, None
    if pool is not None and not pool.closed:
        try:
            await pool.close()
        except Exception:  # noqa: BLE001
            logger.warning("Failed to close database pool", exc_info=True)


async def close_pool() -> None:
    await reset_pool()


async def db_healthy() -> bool:
    """Best-effort ``SELECT 1`` liveness probe."""
    try:
        pool = await get_pool()
        async with pool.connection() as conn:
            await conn.execute("SELECT 1")
        return True
    except Exception as e:  # noqa: BLE001
        logger.warning("Database health check failed", error=str(e))
        return False


async def fetch_one(query: str, params: dict | tuple | None = None):
    """Run a single-row query, reconnecting once on a broken connection."""
    for attempt in range(2):
        try:
            pool = await get_pool()
            async with pool.connection() as conn:
                cur = await conn.execute(query, params)
                return await cur.fetchone()
        except OperationalError:
            if attempt == 1:
                raise
            logger.warning("Database operation failed, reconnecting", query=query)
            await reset_pool()
    return None
