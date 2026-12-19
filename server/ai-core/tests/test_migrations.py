from contextlib import asynccontextmanager

import pytest

from app import migrate
from app.migrate import (
    MigrationError,
    apply_migrations,
    discover_migrations,
    render_sql,
)


class FakeCursor:
    def __init__(self, rows=None):
        self._rows = rows or []

    async def fetchall(self):
        return self._rows


class FakeConnection:
    """Minimal psycopg async connection good enough for the runner."""

    def __init__(self):
        self.applied: set[str] = set()
        self.executed: list[tuple[str, object]] = []

    @asynccontextmanager
    async def transaction(self):
        yield

    async def execute(self, query, params=None):
        self.executed.append((query, params))
        if "SELECT version FROM schema_migrations" in query:
            return FakeCursor([(version,) for version in sorted(self.applied)])
        if "INSERT INTO schema_migrations" in query:
            self.applied.add(params[0])
        return FakeCursor()


def test_discover_migrations_is_sorted(tmp_path):
    (tmp_path / "002_second.sql").write_text("SELECT 2;")
    (tmp_path / "001_first.sql").write_text("SELECT 1;")
    discovered = discover_migrations(tmp_path)
    assert [path.name for path in discovered] == ["001_first.sql", "002_second.sql"]


def test_discover_rejects_bad_names(tmp_path):
    (tmp_path / "not_numbered.sql").write_text("SELECT 1;")
    with pytest.raises(MigrationError, match="invalid migration filename"):
        discover_migrations(tmp_path)


def test_discover_rejects_duplicates(tmp_path):
    (tmp_path / "001_a.sql").write_text("SELECT 1;")
    (tmp_path / "001_b.sql").write_text("SELECT 2;")
    with pytest.raises(MigrationError, match="duplicate migration versions"):
        discover_migrations(tmp_path)


def test_render_embed_dim_and_unknown_placeholder():
    rendered = render_sql("embedding vector(${EMBED_DIM})", 1024)
    assert "vector(1024)" in rendered
    with pytest.raises(MigrationError, match="unsupported migration placeholder"):
        render_sql("SELECT ${NOPE}", 1024)


def test_repository_migrations_render_without_placeholders():
    for path in discover_migrations():
        rendered = render_sql(path.read_text(), 2048)
        assert "${" not in rendered
    rag_vec = (migrate.MIGRATIONS_DIR / "001_rag_vec.sql").read_text()
    assert "vector(${EMBED_DIM})" in rag_vec
    assert "idx_rag_vec_session" in rag_vec
    assert "idx_rag_vec_doc" in rag_vec


async def test_migrations_apply_and_are_idempotent(tmp_path):
    (tmp_path / "001_one.sql").write_text("CREATE TABLE one (id int);")
    (tmp_path / "002_two.sql").write_text("CREATE TABLE two (id int);")
    conn = FakeConnection()

    applied = await apply_migrations(conn, tmp_path, embed_dim=1024)
    assert applied == ["001_one", "002_two"]
    assert conn.applied == {"001_one", "002_two"}

    executed_sql = "\n".join(query for query, _ in conn.executed)
    assert "CREATE TABLE one" in executed_sql
    assert "CREATE TABLE two" in executed_sql
    assert "schema_migrations" in executed_sql

    applied_again = await apply_migrations(conn, tmp_path, embed_dim=1024)
    assert applied_again == []


async def test_repository_migrations_apply_in_order():
    conn = FakeConnection()
    applied = await apply_migrations(conn, embed_dim=2048)
    assert applied == ["001_rag_vec", "002_chat_history"]
    executed_sql = "\n".join(query for query, _ in conn.executed)
    assert "vector(2048)" in executed_sql
    assert "idx_rag_vec_session" in executed_sql
    assert "idx_chat_history_session_id" in executed_sql
