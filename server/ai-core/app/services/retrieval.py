"""Retrieval configuration and context-shaping helpers.

Spec 02 owns the chat prompt itself; this module only provides the shared
policy: k clamp, min-score filter, dedup/cap per document, MMR opt-in and a
hard context character budget.
"""

from __future__ import annotations

import hashlib
from dataclasses import dataclass, field
from typing import Any

import structlog
from langchain_core.documents import Document

from app.core.config import get_settings

logger = structlog.get_logger()

Result = tuple[Document, float]


@dataclass
class ContextSource:
    """A retrieved chunk that made it into the final context."""

    index: int
    content: str
    score: float
    metadata: dict[str, Any] = field(default_factory=dict)
    truncated: bool = False


def clamp_k(k: int | None) -> int:
    """Clamp a requested k to [RAG_DEFAULT_K, RAG_MAX_K]."""
    settings = get_settings()
    if k is None or k <= 0:
        return settings.rag_default_k
    return min(max(1, k), max(1, settings.rag_max_k))


def _dedupe_key(document: Document) -> tuple[str, str]:
    metadata = document.metadata or {}
    doc_id = metadata.get("doc_id")
    chunk_index = metadata.get("chunk_index")
    if doc_id is not None and chunk_index is not None:
        return ("chunk", f"{doc_id}:{chunk_index}")
    digest = hashlib.sha256(document.page_content.encode("utf-8")).hexdigest()
    return ("content", digest)


def _document_key(document: Document) -> str:
    metadata = document.metadata or {}
    return str(metadata.get("doc_id") or _dedupe_key(document)[1])


def dedupe_and_cap(results: list[Result], max_chunks_per_doc: int | None = None) -> list[Result]:
    """Drop duplicate (doc_id, chunk_index) pairs and cap chunks per document."""
    settings = get_settings()
    if max_chunks_per_doc is None:
        max_chunks_per_doc = settings.rag_max_chunks_per_doc
    max_chunks_per_doc = max(1, max_chunks_per_doc)

    seen: set[tuple[str, str]] = set()
    per_doc: dict[str, int] = {}
    kept: list[Result] = []
    for document, score in results:
        key = _dedupe_key(document)
        if key in seen:
            continue
        seen.add(key)

        doc_key = _document_key(document)
        if per_doc.get(doc_key, 0) >= max_chunks_per_doc:
            continue
        per_doc[doc_key] = per_doc.get(doc_key, 0) + 1
        kept.append((document, score))
    return kept


def filter_by_min_score(results: list[Result], min_score: float | None = None) -> list[Result]:
    """Apply the score threshold only when one is configured."""
    if min_score is None:
        min_score = get_settings().rag_min_score
    if min_score <= 0:
        return list(results)
    return [(document, score) for document, score in results if score >= min_score]


def select_results(
    results: list[Result],
    *,
    min_score: float | None = None,
    max_chunks_per_doc: int | None = None,
) -> list[Result]:
    """Apply the full retrieval selection policy, preserving rank order."""
    filtered = filter_by_min_score(results, min_score)
    return dedupe_and_cap(filtered, max_chunks_per_doc)


def build_context(
    results: list[Result],
    *,
    max_context_chars: int | None = None,
    min_score: float | None = None,
    max_chunks_per_doc: int | None = None,
) -> list[ContextSource]:
    """Shape ranked results into numbered sources within the char budget."""
    settings = get_settings()
    if max_context_chars is None:
        max_context_chars = settings.rag_max_context_chars
    max_context_chars = max(0, max_context_chars)

    selected = select_results(results, min_score=min_score, max_chunks_per_doc=max_chunks_per_doc)

    sources: list[ContextSource] = []
    used = 0
    for document, score in selected:
        remaining = max_context_chars - used
        if remaining <= 0:
            break
        content = document.page_content or ""
        truncated = len(content) > remaining
        if truncated:
            content = content[:remaining]
        sources.append(
            ContextSource(
                index=len(sources) + 1,
                content=content,
                score=float(score),
                metadata=dict(document.metadata or {}),
                truncated=truncated,
            )
        )
        used += len(content)
        if truncated:
            break
    return sources


def format_context(sources: list[ContextSource]) -> str:
    """Render numbered sources for prompt injection."""
    blocks: list[str] = []
    for source in sources:
        title = source.metadata.get("page_title") or source.metadata.get("source")
        label = f"[Source {source.index}]" + (f" {title}" if title else "")
        blocks.append(f"{label}\n{source.content}")
    return "\n\n".join(blocks)


async def search_chunks(
    store,
    query: str,
    *,
    session_id: str,
    k: int | None = None,
    extra_filter: dict[str, str] | None = None,
    use_mmr: bool | None = None,
) -> list[Result]:
    """Vector search honoring the configured k clamp and optional MMR."""
    settings = get_settings()
    effective_k = clamp_k(k)
    filter_dict: dict[str, Any] = {"session_id": session_id}
    if extra_filter:
        filter_dict.update(extra_filter)

    if use_mmr is None:
        use_mmr = settings.rag_use_mmr

    if use_mmr:
        embeddings = getattr(store, "embeddings", None) or getattr(store, "embedding_service", None)
        embedding = await embeddings.aembed_query(query)  # type: ignore[union-attr]
        return await store.amax_marginal_relevance_search_with_score_by_vector(
            embedding=embedding,
            k=effective_k,
            fetch_k=max(effective_k * 4, effective_k),
            lambda_mult=settings.rag_mmr_lambda,
            filter=filter_dict,
        )

    return await store.asimilarity_search_with_score(query=query, k=effective_k, filter=filter_dict)
