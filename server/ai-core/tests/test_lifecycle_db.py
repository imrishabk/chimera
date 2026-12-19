"""Lifecycle SQL against a real pgvector database.

Run with CHIMERA_DB_TESTS=1 and DB_* pointing at a migrated database
(``python -m app.migrate``). Skipped otherwise.
"""

import json
import os
import uuid

import pytest

from app.services import lifecycle
from app.services.db import close_pool, get_pool

pytestmark = pytest.mark.skipif(
    os.getenv("CHIMERA_DB_TESTS") != "1", reason="set CHIMERA_DB_TESTS=1 with DB_* env"
)


async def _dim(conn) -> int:
    cur = await conn.execute(
        "SELECT format_type(atttypid, atttypmod) FROM pg_attribute "
        "WHERE attrelid = 'public.rag_vec'::regclass AND attname = 'embedding'"
    )
    (type_name,) = await cur.fetchone()
    return int(type_name.split("(")[1].rstrip(")"))


async def test_session_cleanup_and_listing():
    sid = str(uuid.uuid4())
    other = str(uuid.uuid4())
    pool = await get_pool()
    try:
        async with pool.connection() as conn:
            dim = await _dim(conn)
            vector = "[" + ",".join(["0"] * dim) + "]"
            for session, doc, idx in [
                (sid, "d1", 0),
                (sid, "d1", 1),
                (sid, "d2", 0),
                (other, "d9", 0),
            ]:
                await conn.execute(
                    "INSERT INTO rag_vec (langchain_id, content, embedding, session_id, source,"
                    " source_type, doc_id, chunk_index, langchain_metadata)"
                    " VALUES (%s, %s, %s::vector, %s, %s, %s, %s, %s, %s)",
                    (
                        str(uuid.uuid4()),
                        "text",
                        vector,
                        session,
                        f"{doc}.md",
                        "markdown",
                        doc,
                        idx,
                        json.dumps({"page_title": doc.upper()}),
                    ),
                )
            await conn.execute(
                "INSERT INTO chat_history (session_id, message) VALUES (%s::uuid, %s)",
                (sid, json.dumps({"type": "human", "data": {"content": "hi"}})),
            )

        docs = await lifecycle.list_documents(sid)
        assert [(d.doc_id, d.chunk_count, d.page_title) for d in docs] == [
            ("d1", 2, "D1"),
            ("d2", 1, "D2"),
        ]

        assert await lifecycle.delete_documents(sid, ["d2"]) == 1
        assert await lifecycle.delete_session_data(sid) == (2, 1)
        assert await lifecycle.delete_session_data(sid) == (0, 0)
        assert await lifecycle.list_documents(sid) == []
        assert [d.doc_id for d in await lifecycle.list_documents(other)] == ["d9"]
    finally:
        await lifecycle.delete_session_data(other)
        await close_pool()
