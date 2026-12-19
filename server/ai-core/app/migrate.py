"""Versioned schema migrations for AI Core.

Usage::

    python -m app.migrate            # apply pending migrations
    python -m app.migrate --check    # exit non-zero if anything is pending

Migration files live in ``server/ai-core/migrations`` and are named
``NNN_description.sql``. Applied versions are recorded in
``schema_migrations``. Each file is applied inside its own transaction.

``${EMBED_DIM}`` placeholders are substituted from ``EMBED_DIM`` before the
file is executed. Any other placeholder is rejected.
"""

from __future__ import annotations

import argparse
import asyncio
import re
import sys
from pathlib import Path

import psycopg
import structlog

from app.core.config import get_settings
from app.services.db import close_pool, get_pool

logger = structlog.get_logger()

MIGRATIONS_DIR = Path(__file__).resolve().parent.parent / "migrations"
_MIGRATION_RE = re.compile(r"^(?P<version>\d{3,})_(?P<name>.+)\.sql$")
_PLACEHOLDER_RE = re.compile(r"\$\{([A-Z0-9_]+)\}")

SCHEMA_MIGRATIONS_TABLE = "schema_migrations"


class MigrationError(RuntimeError):
    """Raised for invalid migration files or placeholders."""


def discover_migrations(directory: Path | str = MIGRATIONS_DIR) -> list[Path]:
    """Return migration files sorted by numeric version."""
    directory = Path(directory)
    if not directory.is_dir():
        raise MigrationError(f"migrations directory not found: {directory}")

    migrations: list[tuple[int, Path]] = []
    for path in directory.glob("*.sql"):
        match = _MIGRATION_RE.match(path.name)
        if not match:
            raise MigrationError(f"invalid migration filename {path.name!r}; expected NNN_name.sql")
        migrations.append((int(match.group("version")), path))

    versions = [version for version, _ in migrations]
    duplicates = {v for v in versions if versions.count(v) > 1}
    if duplicates:
        raise MigrationError(f"duplicate migration versions: {sorted(duplicates)}")

    return [path for _, path in sorted(migrations, key=lambda item: item[0])]


def migration_version(path: Path) -> str:
    return path.stem


def render_sql(sql: str, embed_dim: int) -> str:
    """Substitute supported placeholders and reject unknown ones."""

    def replace(match: re.Match[str]) -> str:
        name = match.group(1)
        if name == "EMBED_DIM":
            return str(int(embed_dim))
        raise MigrationError(f"unsupported migration placeholder: ${{{name}}}")

    rendered = _PLACEHOLDER_RE.sub(replace, sql)
    return rendered


async def ensure_schema_migrations_table(conn: psycopg.AsyncConnection) -> None:
    async with conn.transaction():
        await conn.execute(
            f"""
            CREATE TABLE IF NOT EXISTS {SCHEMA_MIGRATIONS_TABLE} (
                version TEXT PRIMARY KEY,
                applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
            )
            """
        )


async def applied_versions(conn: psycopg.AsyncConnection) -> set[str]:
    cursor = await conn.execute(f"SELECT version FROM {SCHEMA_MIGRATIONS_TABLE}")
    rows = await cursor.fetchall()
    return {row[0] for row in rows}


async def pending_migration_files(
    conn: psycopg.AsyncConnection,
    directory: Path | str = MIGRATIONS_DIR,
) -> list[Path]:
    await ensure_schema_migrations_table(conn)
    applied = await applied_versions(conn)
    return [
        path for path in discover_migrations(directory) if migration_version(path) not in applied
    ]


async def apply_migrations(
    conn: psycopg.AsyncConnection,
    directory: Path | str = MIGRATIONS_DIR,
    embed_dim: int | None = None,
) -> list[str]:
    """Apply all pending migrations. Returns the versions that were applied."""
    settings = get_settings()
    if embed_dim is None:
        embed_dim = settings.embed_dim

    pending = await pending_migration_files(conn, directory)
    applied: list[str] = []
    for path in pending:
        version = migration_version(path)
        sql = render_sql(path.read_text(encoding="utf-8"), embed_dim)
        logger.info("Applying migration", version=version)
        async with conn.transaction():
            await conn.execute(sql)
            await conn.execute(
                f"INSERT INTO {SCHEMA_MIGRATIONS_TABLE} (version) VALUES (%s)",
                (version,),
            )
        applied.append(version)
    return applied


async def pending_versions(directory: Path | str = MIGRATIONS_DIR) -> list[str]:
    """Pending versions using the shared pool (used by the startup check)."""
    pool = await get_pool()
    async with pool.connection() as conn:
        pending = await pending_migration_files(conn, directory)
    return [migration_version(path) for path in pending]


async def _run(check: bool) -> int:
    directory = MIGRATIONS_DIR
    if check:
        pending = await pending_versions(directory)
        if pending:
            logger.error("Pending migrations", versions=pending)
            return 1
        logger.info("Schema is up to date")
        return 0

    pool = await get_pool()
    async with pool.connection() as conn:
        applied = await apply_migrations(conn, directory)
    if applied:
        logger.info("Migrations applied", versions=applied)
    else:
        logger.info("No pending migrations")
    return 0


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Apply AI Core schema migrations")
    parser.add_argument(
        "--check",
        action="store_true",
        help="only check for pending migrations; exit 1 if any are pending",
    )
    parser.add_argument(
        "--database-url",
        default=None,
        help="override the database connection string",
    )
    args = parser.parse_args(argv)

    async def runner() -> int:
        try:
            if args.database_url:
                conn = await psycopg.AsyncConnection.connect(args.database_url)
                try:
                    if args.check:
                        pending = await pending_migration_files(conn)
                        if pending:
                            logger.error(
                                "Pending migrations",
                                versions=[p.stem for p in pending],
                            )
                            return 1
                        return 0
                    applied = await apply_migrations(conn)
                    logger.info(
                        "Migrations applied" if applied else "No pending migrations",
                        versions=applied,
                    )
                    return 0
                finally:
                    await conn.close()
            return await _run(args.check)
        finally:
            await close_pool()

    return asyncio.run(runner())


if __name__ == "__main__":
    sys.exit(main())
