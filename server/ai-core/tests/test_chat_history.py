import asyncio
from contextlib import asynccontextmanager

import pytest
from psycopg import OperationalError

from app.services import chat_history


def message_row(role: str, content: str) -> dict:
    return {"type": role, "data": {"content": content, "type": role}}


class FakeCursor:
    def __init__(self, rows):
        self._rows = rows

    async def fetchall(self):
        # psycopg's default row factory yields tuples.
        return [(row,) for row in self._rows]


class FakeConnection:
    def __init__(self, rows):
        self.rows = rows
        self.queries = []

    async def execute(self, query, params=None):
        self.queries.append((query, params))
        return FakeCursor(self.rows)


class FakePool:
    def __init__(self, rows):
        self.conn = FakeConnection(rows)
        self.calls = 0

    @asynccontextmanager
    async def connection(self):
        self.calls += 1
        yield self.conn


async def test_get_messages_page_paginates_oldest_first(monkeypatch):
    rows = [message_row("ai", "two"), message_row("human", "one")]
    pool = FakePool(rows)
    monkeypatch.setattr(chat_history, "get_pool", lambda: _async(pool))

    messages = await chat_history.get_messages_page("session-1", limit=2, offset=0)

    assert [message.content for message in messages] == ["one", "two"]
    query, params = pool.conn.queries[0]
    assert "ORDER BY id DESC" in query
    assert params == {"session_id": "session-1", "limit": 2, "offset": 0}


async def test_get_messages_page_full_history(monkeypatch):
    rows = [message_row("human", "one"), message_row("ai", "two")]
    pool = FakePool(rows)
    monkeypatch.setattr(chat_history, "get_pool", lambda: _async(pool))

    messages = await chat_history.get_messages_page("session-1")

    assert [message.content for message in messages] == ["one", "two"]
    query, _ = pool.conn.queries[0]
    assert "ORDER BY id" in query
    assert "LIMIT" not in query


async def test_get_messages_page_rejects_negative_limit(monkeypatch):
    pool = FakePool([])
    monkeypatch.setattr(chat_history, "get_pool", lambda: _async(pool))

    with pytest.raises(ValueError, match="limit"):
        await chat_history.get_messages_page("session-1", limit=-1)


async def test_connection_failure_reconnects_once(monkeypatch):
    rows = [message_row("human", "one")]

    class FlakyPool:
        def __init__(self):
            self.calls = 0
            self.conn = FakeConnection(rows)

        @asynccontextmanager
        async def connection(self):
            self.calls += 1
            if self.calls == 1:
                raise OperationalError("connection lost")
            yield self.conn

    flaky = FlakyPool()
    resets = {"count": 0}

    async def fake_reset():
        resets["count"] += 1

    monkeypatch.setattr(chat_history, "get_pool", lambda: _async(flaky))
    monkeypatch.setattr(chat_history, "reset_pool", fake_reset)

    messages = await chat_history.get_messages_page("session-1")

    assert [message.content for message in messages] == ["one"]
    assert flaky.calls == 2
    assert resets["count"] == 1


async def test_concurrent_reads_use_pool(monkeypatch):
    pool = FakePool([message_row("human", "one")])
    monkeypatch.setattr(chat_history, "get_pool", lambda: _async(pool))

    results = await asyncio.gather(*(chat_history.get_messages_page("session-1") for _ in range(5)))

    assert all(messages[0].content == "one" for messages in results)
    assert pool.calls == 5


async def _async(value):
    return value
