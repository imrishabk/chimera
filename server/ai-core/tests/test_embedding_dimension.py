import uuid

import pytest

from app.services import vector_store
from app.services.vector_store import (
    EmbeddingDimensionMismatch,
    deterministic_chunk_id,
    verify_embedding_dimension,
)


async def test_dimension_mismatch_fails_fast(monkeypatch):
    async def fake_dimension(table):
        return 1024

    monkeypatch.setattr(vector_store, "get_embedding_dimension", fake_dimension)
    with pytest.raises(
        EmbeddingDimensionMismatch,
        match=r"table=1024 configured=2048; set EMBED_DIM or recreate the table",
    ):
        await verify_embedding_dimension(2048)


async def test_dimension_match_passes(monkeypatch):
    async def fake_dimension(table):
        return 2048

    monkeypatch.setattr(vector_store, "get_embedding_dimension", fake_dimension)
    assert await verify_embedding_dimension(2048) == 2048


async def test_missing_table_is_not_a_mismatch(monkeypatch):
    async def fake_dimension(table):
        return None

    monkeypatch.setattr(vector_store, "get_embedding_dimension", fake_dimension)
    assert await verify_embedding_dimension(2048) == 2048


def test_deterministic_chunk_id_is_stable():
    doc_id = str(uuid.uuid4())
    first = deterministic_chunk_id(doc_id, 0, "hello world")
    second = deterministic_chunk_id(doc_id, 0, "hello world")
    assert first == second
    assert str(uuid.UUID(first)) == first


def test_deterministic_chunk_id_changes_with_content_or_index():
    doc_id = str(uuid.uuid4())
    base = deterministic_chunk_id(doc_id, 0, "hello world")
    assert base != deterministic_chunk_id(doc_id, 1, "hello world")
    assert base != deterministic_chunk_id(doc_id, 0, "hello there")


def test_deterministic_chunk_id_namespace_is_document():
    doc_a = str(uuid.uuid4())
    doc_b = str(uuid.uuid4())
    assert deterministic_chunk_id(doc_a, 0, "x") != deterministic_chunk_id(doc_b, 0, "x")
