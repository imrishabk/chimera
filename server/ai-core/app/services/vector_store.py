import hashlib
import uuid
from functools import lru_cache

import structlog
from langchain_openai import OpenAIEmbeddings
from langchain_postgres import PGEngine, PGVectorStore

from app.core.config import get_settings
from app.services.db import fetch_one

logger = structlog.get_logger()

RAG_TABLE = "rag_vec"
RAG_METADATA_COLUMNS = [
    "session_id",
    "source",
    "source_type",
    "doc_id",
    "chunk_index",
]


class EmbeddingDimensionMismatch(RuntimeError):
    """Raised when EMBED_DIM does not match the existing vector column."""


@lru_cache
def get_embeddings() -> OpenAIEmbeddings:
    settings = get_settings()
    return OpenAIEmbeddings(
        base_url=settings.model_provider,
        model=settings.embed_model,
        api_key=settings.provider_api_key,
        check_embedding_ctx_length=False,
        model_kwargs={"encoding_format": "float"},
        timeout=settings.llm_timeout_sec,
        max_retries=settings.llm_max_retries,
        chunk_size=max(1, settings.embed_batch_size),
    )


@lru_cache
def get_engine() -> PGEngine:
    settings = get_settings()
    connection: str = f"postgresql+psycopg://{settings.db_username}:{settings.db_password}@{settings.db_hostname}:{settings.db_port}/{settings.db_database}"
    return PGEngine.from_connection_string(url=connection)


async def get_rag_store() -> PGVectorStore:
    return await PGVectorStore.create(
        engine=get_engine(),
        table_name=RAG_TABLE,
        embedding_service=get_embeddings(),
        metadata_columns=RAG_METADATA_COLUMNS,
    )


async def table_exists(table: str = RAG_TABLE) -> bool:
    row = await fetch_one("SELECT to_regclass(%s)", (f"public.{table}",))
    return bool(row and row[0])


async def get_embedding_dimension(table: str = RAG_TABLE) -> int | None:
    """Return the declared vector dimension of ``table.embedding``.

    Returns ``None`` when the table (or a row) is absent. Uses
    ``pg_attribute.atttypmod`` first; pgvector stores the declared dimension
    there, so this works even before any rows have been inserted.
    """
    if not await table_exists(table):
        return None

    try:
        row = await fetch_one(
            """
            SELECT atttypmod
            FROM pg_attribute
            WHERE attrelid = %s::regclass AND attname = 'embedding'
            """,
            (f"public.{table}",),
        )
    except Exception:  # noqa: BLE001
        row = None
    if row and row[0] is not None and int(row[0]) > 0:
        return int(row[0])

    row = await fetch_one(f"SELECT vector_dims(embedding) FROM {table} LIMIT 1")
    if row and row[0] is not None:
        return int(row[0])
    return None


async def verify_embedding_dimension(configured: int | None = None) -> int:
    """Fail fast when EMBED_DIM disagrees with the existing table.

    The table is created by migration ``001_rag_vec.sql`` using EMBED_DIM. If
    the configured value changes later, the caller must create a new table and
    re-ingest; silent truncation/padding is never acceptable.
    """
    settings = get_settings()
    if configured is None:
        configured = settings.embed_dim

    actual = await get_embedding_dimension(RAG_TABLE)
    if actual is not None and actual != configured:
        message = (
            "embedding dimension mismatch: "
            f"table={actual} configured={configured}; "
            "set EMBED_DIM or recreate the table"
        )
        logger.error(message)
        raise EmbeddingDimensionMismatch(message)

    if actual is None:
        logger.warning("rag_vec table missing; run `python -m app.migrate` before starting")
    else:
        logger.info("Embedding dimension verified", embed_dim=actual)
    return configured


def deterministic_chunk_id(doc_id: str, chunk_index: int, content: str) -> str:
    """Stable vector id for a chunk: uuid5(doc_id, "<index>:<content sha256>")."""
    namespace = uuid.UUID(str(doc_id))
    digest = hashlib.sha256(content.encode("utf-8")).hexdigest()[:16]
    return str(uuid.uuid5(namespace, f"{chunk_index}:{digest}"))
