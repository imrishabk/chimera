"""Ingestion helpers: validation, deterministic ids and batched writes."""

from __future__ import annotations

import json
import uuid
from dataclasses import dataclass, field

import structlog
from langchain_core.documents import Document as LCDocument

from app.core.config import get_settings
from app.schemas.rag import DocumentBase, DocumentChunk
from app.services.vector_store import deterministic_chunk_id

logger = structlog.get_logger()


class IngestValidationError(ValueError):
    """A document failed ingest validation (mapped to INVALID_ARGUMENT)."""


@dataclass
class IngestResult:
    success: bool
    count: int
    ids: list[str] = field(default_factory=list)
    error: str = ""


def validate_document(document: DocumentBase, *, max_metadata_bytes: int | None = None) -> None:
    """Reject documents that can never be ingested safely."""
    if not document.content or not document.content.strip():
        raise IngestValidationError(f"document {document.doc_id!r} has empty content")

    try:
        uuid.UUID(str(document.doc_id))
    except (ValueError, AttributeError, TypeError) as exc:
        raise IngestValidationError(f"doc_id must be a UUID, got {document.doc_id!r}") from exc

    if max_metadata_bytes is None:
        max_metadata_bytes = get_settings().ingest_max_metadata_bytes
    encoded = json.dumps(document.metadata or {}, separators=(",", ":")).encode("utf-8")
    if len(encoded) > max_metadata_bytes:
        raise IngestValidationError(
            f"document {document.doc_id!r} metadata is too large "
            f"({len(encoded)} > {max_metadata_bytes} bytes)"
        )


def build_lc_document(chunk: DocumentChunk, session_id: str) -> LCDocument:
    metadata = {
        "session_id": session_id,
        "source": chunk.source,
        "source_type": chunk.source_type,
        "doc_id": chunk.doc_id,
        "chunk_index": chunk.chunk_index,
        "page_title": chunk.page_title,
        "chapter": chunk.chapter,
        **(chunk.metadata or {}),
    }
    return LCDocument(page_content=chunk.content, metadata=metadata)


def _chunks_by_document(chunks: list[DocumentChunk]) -> dict[str, list[DocumentChunk]]:
    grouped: dict[str, list[DocumentChunk]] = {}
    for chunk in chunks:
        grouped.setdefault(chunk.doc_id, []).append(chunk)
    return grouped


async def _replace_existing(store, session_id: str, doc_id: str) -> None:
    """Delete previous rows for this document before writing.

    Combined with deterministic ids (and the store's ON CONFLICT upsert), a
    re-ingest replaces rather than duplicates vectors.
    """
    delete = getattr(store, "adelete", None)
    if not callable(delete):
        return
    await delete(filter={"session_id": session_id, "doc_id": doc_id})


async def ingest_chunks(
    store,
    chunks: list[DocumentChunk],
    session_id: str,
    *,
    batch_size: int | None = None,
) -> IngestResult:
    """Write chunks with deterministic ids in embedding-sized batches.

    Failures are reported as ``success=False`` with the number of chunks that
    were written; the caller (worker) records a partial failure. Chunk content
    and provider payloads are never included in the error string.
    """
    settings = get_settings()
    if batch_size is None:
        batch_size = max(1, settings.embed_batch_size)

    written: list[str] = []
    errors: list[str] = []

    for doc_id, doc_chunks in _chunks_by_document(chunks).items():
        try:
            await _replace_existing(store, session_id, doc_id)
        except Exception as exc:  # noqa: BLE001
            logger.warning(
                "Failed to replace existing vectors",
                doc_id=doc_id,
                session_id=session_id,
                error_type=type(exc).__name__,
            )
            errors.append(f"delete failed for doc {doc_id}: {type(exc).__name__}")
            continue

        for start in range(0, len(doc_chunks), batch_size):
            batch = doc_chunks[start : start + batch_size]
            documents = [build_lc_document(chunk, session_id) for chunk in batch]
            ids = [
                deterministic_chunk_id(chunk.doc_id, chunk.chunk_index, chunk.content)
                for chunk in batch
            ]
            try:
                stored_ids = await store.aadd_documents(documents, ids=ids)
            except Exception as exc:  # noqa: BLE001
                logger.warning(
                    "Embedding batch failed",
                    doc_id=doc_id,
                    session_id=session_id,
                    batch_index=start // batch_size,
                    error_type=type(exc).__name__,
                )
                errors.append(
                    f"batch {start // batch_size} failed for doc {doc_id}: {type(exc).__name__}"
                )
                break
            written.extend(stored_ids or ids)

    if not written and not errors:
        errors.append("no chunks were produced")

    return IngestResult(
        success=not errors,
        count=len(written),
        ids=written,
        error="; ".join(errors),
    )
