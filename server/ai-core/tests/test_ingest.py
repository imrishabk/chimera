import uuid

import pytest

from app.schemas.rag import DocumentBase, DocumentChunk
from app.services.ingest import (
    IngestValidationError,
    ingest_chunks,
    validate_document,
)


class FakeVectorStore:
    def __init__(self, fail_on_batch: int | None = None):
        self.rows: dict[str, object] = {}
        self.delete_filters: list[dict] = []
        self.add_calls: list[tuple[list, list[str]]] = []
        self.fail_on_batch = fail_on_batch

    async def adelete(self, ids=None, filter=None):
        self.delete_filters.append(filter or {})
        for key, document in list(self.rows.items()):
            metadata = document.metadata
            if all(metadata.get(k) == v for k, v in (filter or {}).items()):
                del self.rows[key]
        return True

    async def aadd_documents(self, documents, ids=None):
        call_index = len(self.add_calls)
        self.add_calls.append((list(documents), list(ids or [])))
        if self.fail_on_batch is not None and call_index == self.fail_on_batch:
            raise RuntimeError("provider exploded")
        for document, chunk_id in zip(documents, ids, strict=False):
            self.rows[chunk_id] = document
        return list(ids or [])


def make_chunks(doc_id: str, count: int, prefix: str = "chunk") -> list[DocumentChunk]:
    return [
        DocumentChunk(
            content=f"{prefix} {index}",
            source="test.txt",
            source_type="text",
            doc_id=doc_id,
            chunk_index=index,
            page_title="Title",
            chapter="Chapter",
            metadata={"chunk_index": index},
        )
        for index in range(count)
    ]


async def test_ingest_uses_deterministic_ids_and_batches():
    doc_id = str(uuid.uuid4())
    store = FakeVectorStore()
    result = await ingest_chunks(store, make_chunks(doc_id, 5), "session-1", batch_size=2)

    assert result.success is True
    assert result.count == 5
    assert len(result.ids) == 5
    assert len(set(result.ids)) == 5
    assert [len(ids) for _, ids in store.add_calls] == [2, 2, 1]
    assert len(store.rows) == 5
    assert store.delete_filters == [{"session_id": "session-1", "doc_id": doc_id}]


async def test_reingest_replaces_without_duplicates():
    doc_id = str(uuid.uuid4())
    store = FakeVectorStore()
    chunks = make_chunks(doc_id, 3)

    first = await ingest_chunks(store, chunks, "session-1", batch_size=2)
    ids_after_first = set(store.rows)
    second = await ingest_chunks(store, chunks, "session-1", batch_size=2)

    assert first.success and second.success
    assert first.ids == second.ids
    assert set(store.rows) == ids_after_first
    assert len(store.rows) == 3


async def test_reingest_with_fewer_chunks_removes_stale_rows():
    doc_id = str(uuid.uuid4())
    store = FakeVectorStore()
    await ingest_chunks(store, make_chunks(doc_id, 4), "session-1", batch_size=10)
    assert len(store.rows) == 4

    await ingest_chunks(store, make_chunks(doc_id, 2), "session-1", batch_size=10)
    assert len(store.rows) == 2


async def test_partial_failure_reports_written_count():
    doc_id = str(uuid.uuid4())
    store = FakeVectorStore(fail_on_batch=1)
    result = await ingest_chunks(store, make_chunks(doc_id, 5), "session-1", batch_size=2)

    assert result.success is False
    assert result.count == 2
    assert "batch 1 failed" in result.error
    assert "provider exploded" not in result.error


async def test_metadata_is_mapped_consistently():
    doc_id = str(uuid.uuid4())
    store = FakeVectorStore()
    await ingest_chunks(store, make_chunks(doc_id, 1), "s", batch_size=1)

    document = next(iter(store.rows.values()))
    metadata = document.metadata
    assert metadata["session_id"] == "s"
    assert metadata["source_type"] == "text"
    assert metadata["doc_id"] == doc_id
    assert metadata["chunk_index"] == 0
    assert metadata["page_title"] == "Title"
    assert metadata["chapter"] == "Chapter"


def test_validate_rejects_non_uuid_doc_id():
    document = DocumentBase(
        content="hello",
        source="test.txt",
        source_type="text",
        doc_id="doc-123",
    )
    with pytest.raises(IngestValidationError, match="doc_id must be a UUID"):
        validate_document(document)


def test_validate_rejects_empty_content():
    document = DocumentBase(
        content="   ",
        source="test.txt",
        source_type="text",
        doc_id=str(uuid.uuid4()),
    )
    with pytest.raises(IngestValidationError, match="empty content"):
        validate_document(document)


def test_validate_rejects_oversized_metadata():
    document = DocumentBase(
        content="hello",
        source="test.txt",
        source_type="text",
        doc_id=str(uuid.uuid4()),
        metadata={"blob": "x" * 100},
    )
    with pytest.raises(IngestValidationError, match="metadata is too large"):
        validate_document(document, max_metadata_bytes=10)
