"""Regression test for IngestDocuments metadata mapping.

Covers the swapped-fields bug where `source_type` received `doc_id` and
`page_title` received `chapter`. Uses a mocked vector store + chunker so it
runs without DB, embeddings, or LLM.
"""

import uuid

from app.grpc.server import AIServiceServicer
from app.schemas.rag import DocumentChunk
from grpc_gen import ai_core_pb2


class FakeStore:
    def __init__(self):
        self.docs = []

    async def adelete(self, ids=None, filter=None):
        return True

    async def aadd_documents(self, documents, ids=None):
        self.docs.extend(documents)
        return list(ids or [])


def fake_chunker(documents):
    return [
        DocumentChunk(
            content=d.content,
            source=d.source,
            source_type=d.source_type,
            doc_id=d.doc_id,
            page_title=d.page_title,
            chapter=d.chapter,
            chunk_index=0,
            metadata=dict(d.metadata),
        )
        for d in documents
    ]


async def test_ingest_metadata_mapping():
    store = FakeStore()

    async def fake_vector_store():
        return store

    svc = AIServiceServicer(vector_store=fake_vector_store, chunker_func=fake_chunker)
    first_doc_id = str(uuid.uuid4())
    second_doc_id = str(uuid.uuid4())
    req = ai_core_pb2.IngestRequest(
        session_id="00000000-0000-0000-0000-000000000001",
        documents=[
            ai_core_pb2.Document(
                content="hello markdown",
                source="report.pdf",
                source_type="pdf",
                doc_id=first_doc_id,
                page_title="Intro",
                chapter="Ch1",
                metadata={"original_filename": "report.pdf"},
            ),
            ai_core_pb2.Document(
                content="second doc body",
                source="notes.md",
                source_type="markdown",
                doc_id=second_doc_id,
                metadata={},
            ),
        ],
    )
    resp = await svc.IngestDocuments(req, None)
    assert resp.success is True, resp
    assert resp.count == 2, resp

    first, second = store.docs
    md = first.metadata
    assert md["source"] == "report.pdf", md
    assert md["source_type"] == "pdf", md
    assert md["doc_id"] == first_doc_id, md
    assert md["page_title"] == "Intro", md
    assert md["chapter"] == "Ch1", md
    assert md["session_id"] == "00000000-0000-0000-0000-000000000001", md
    assert md["original_filename"] == "report.pdf", md

    md2 = second.metadata
    assert md2["source_type"] == "markdown", md2
    assert md2["doc_id"] == second_doc_id, md2
