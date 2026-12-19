"""Session and document lifecycle over the AI Core tables (spec 04).

``rag_vec.session_id`` is VARCHAR while ``chat_history.session_id`` is UUID, so
the history delete casts explicitly. Every operation is idempotent.
"""

from __future__ import annotations

from dataclasses import dataclass

import structlog
from psycopg import OperationalError

from app.services.chat_history import CHAT_HISTORY_TABLE
from app.services.db import get_pool, reset_pool
from app.services.vector_store import RAG_TABLE

logger = structlog.get_logger()


@dataclass
class DocumentRow:
    doc_id: str
    source: str
    source_type: str
    page_title: str
    chunk_count: int


async def _run(operation):
    """Run ``operation(conn)`` inside a transaction, reconnecting once."""
    for attempt in range(2):
        try:
            pool = await get_pool()
            async with pool.connection() as conn, conn.transaction():
                return await operation(conn)
        except OperationalError:
            if attempt == 1:
                raise
            logger.warning("Lifecycle query failed, reconnecting")
            await reset_pool()
    raise RuntimeError("unreachable")


async def _table_exists(conn, table: str) -> bool:
    cur = await conn.execute("SELECT to_regclass(%s)", (f"public.{table}",))
    row = await cur.fetchone()
    return bool(row and row[0])


async def delete_session_data(session_id: str) -> tuple[int, int]:
    """Delete a session's vectors and chat history. Returns (vectors, messages)."""

    async def op(conn) -> tuple[int, int]:
        vectors = messages = 0
        if await _table_exists(conn, RAG_TABLE):
            cur = await conn.execute(
                f"DELETE FROM {RAG_TABLE} WHERE session_id = %s", (session_id,)
            )
            vectors = cur.rowcount or 0
        if await _table_exists(conn, CHAT_HISTORY_TABLE):
            cur = await conn.execute(
                f"DELETE FROM {CHAT_HISTORY_TABLE} WHERE session_id = %s::uuid",
                (session_id,),
            )
            messages = cur.rowcount or 0
        return vectors, messages

    vectors, messages = await _run(op)
    logger.info(
        "Session data deleted",
        session_id=session_id,
        vectors=vectors,
        messages=messages,
    )
    return vectors, messages


async def delete_documents(session_id: str, doc_ids: list[str]) -> int:
    if not doc_ids:
        return 0

    async def op(conn) -> int:
        if not await _table_exists(conn, RAG_TABLE):
            return 0
        cur = await conn.execute(
            f"DELETE FROM {RAG_TABLE} WHERE session_id = %s AND doc_id = ANY(%s)",
            (session_id, list(doc_ids)),
        )
        return cur.rowcount or 0

    deleted = await _run(op)
    logger.info("Documents deleted", session_id=session_id, vectors=deleted)
    return deleted


async def list_documents(session_id: str) -> list[DocumentRow]:
    async def op(conn) -> list[DocumentRow]:
        if not await _table_exists(conn, RAG_TABLE):
            return []
        cur = await conn.execute(
            f"""
            SELECT doc_id,
                   COALESCE(MAX(source), '') AS source,
                   COALESCE(MAX(source_type), '') AS source_type,
                   COALESCE(MAX(langchain_metadata->>'page_title'), '') AS page_title,
                   COUNT(*) AS chunk_count
            FROM {RAG_TABLE}
            WHERE session_id = %s
            GROUP BY doc_id
            ORDER BY MAX(source), doc_id
            """,
            (session_id,),
        )
        rows = await cur.fetchall()
        return [
            DocumentRow(
                doc_id=str(row[0] or ""),
                source=row[1],
                source_type=row[2],
                page_title=row[3],
                chunk_count=int(row[4]),
            )
            for row in rows
        ]

    return await _run(op)
