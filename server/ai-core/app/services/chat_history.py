"""Chat history persistence backed by a reconnecting connection pool.

The public proto shape is unchanged (no pagination fields); ``get_messages_page``
is an internal helper for future use and for tests.
"""

from __future__ import annotations

from collections.abc import Awaitable, Callable
from typing import TypeVar

import structlog
from langchain_core.messages import BaseMessage, messages_from_dict
from langchain_postgres import PostgresChatMessageHistory
from psycopg import OperationalError

from app.services.db import get_pool, reset_pool

logger = structlog.get_logger()

CHAT_HISTORY_TABLE = "chat_history"

T = TypeVar("T")


async def _with_connection(
    operation: Callable[[object], Awaitable[T]],
) -> T:
    """Run ``operation`` with a pooled connection, reconnecting once."""
    for attempt in range(2):
        try:
            pool = await get_pool()
            async with pool.connection() as conn:
                return await operation(conn)
        except OperationalError:
            if attempt == 1:
                raise
            logger.warning("Chat history connection failed, reconnecting")
            await reset_pool()
    raise RuntimeError("unreachable")


async def get_chat_history(session_id: str, connection=None) -> PostgresChatMessageHistory:
    if connection is None:

        async def _build(conn):
            return PostgresChatMessageHistory(CHAT_HISTORY_TABLE, session_id, async_connection=conn)

        return await _with_connection(_build)
    return PostgresChatMessageHistory(CHAT_HISTORY_TABLE, session_id, async_connection=connection)


async def add_message(session_id: str, messages: list[BaseMessage]) -> None:
    async def _add(conn) -> None:
        history = PostgresChatMessageHistory(CHAT_HISTORY_TABLE, session_id, async_connection=conn)
        await history.aadd_messages(messages)

    await _with_connection(_add)


async def get_messages(session_id: str) -> list[BaseMessage]:
    async def _get(conn) -> list[BaseMessage]:
        history = PostgresChatMessageHistory(CHAT_HISTORY_TABLE, session_id, async_connection=conn)
        return await history.aget_messages()

    return await _with_connection(_get)


async def get_messages_page(
    session_id: str, limit: int | None = None, offset: int = 0
) -> list[BaseMessage]:
    """Return messages ordered oldest-first, optionally paginated.

    ``limit=0|None`` returns the full history. Pagination is applied over the
    newest messages (``ORDER BY id DESC``) and then reversed, so callers always
    receive oldest-first (matching ``GetChatHistory`` today).
    """
    if limit is not None and limit < 0:
        raise ValueError("limit must be >= 0")
    offset = max(0, offset)

    async def _fetch(conn) -> list[BaseMessage]:
        if not limit:
            cursor = await conn.execute(
                f"SELECT message FROM {CHAT_HISTORY_TABLE} "
                "WHERE session_id = %(session_id)s ORDER BY id",
                {"session_id": session_id},
            )
        else:
            cursor = await conn.execute(
                f"SELECT message FROM {CHAT_HISTORY_TABLE} "
                "WHERE session_id = %(session_id)s "
                "ORDER BY id DESC LIMIT %(limit)s OFFSET %(offset)s",
                {"session_id": session_id, "limit": limit, "offset": offset},
            )
        rows = await cursor.fetchall()
        return messages_from_dict([row[0] for row in rows])

    messages = await _with_connection(_fetch)
    if limit:
        messages.reverse()
    return messages


async def clear_history(session_id: str) -> None:
    async def _clear(conn) -> None:
        history = PostgresChatMessageHistory(CHAT_HISTORY_TABLE, session_id, async_connection=conn)
        await history.aclear()

    await _with_connection(_clear)
