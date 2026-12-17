import grpc
import pytest
from fakes import AbortError

from app.grpc.server import AIServiceServicer
from app.services.lifecycle import DocumentRow
from grpc_gen import ai_core_pb2

SID = "8b0f7c2e-4a6e-4c1f-9d55-3f0f4bd0a111"


class FakeLifecycle:
    def __init__(self):
        self.calls = []

    async def delete_session_data(self, session_id):
        self.calls.append(("session", session_id))
        return 7, 3

    async def delete_documents(self, session_id, doc_ids):
        self.calls.append(("docs", session_id, doc_ids))
        return len(doc_ids) * 2

    async def list_documents(self, session_id):
        self.calls.append(("list", session_id))
        return [DocumentRow("d1", "report.pdf", "pdf", "Annual report", 12)]


def servicer(fake):
    return AIServiceServicer(llm=lambda: None, vector_store=lambda: None, lifecycle=fake)


async def test_delete_session_data_reports_counts(fake_context):
    fake = FakeLifecycle()
    response = await servicer(fake).DeleteSessionData(
        ai_core_pb2.DeleteSessionDataRequest(session_id=SID), fake_context
    )
    assert response.success
    assert (response.vectors_deleted, response.messages_deleted) == (7, 3)
    assert fake.calls == [("session", SID)]


async def test_delete_documents_skips_blank_ids(fake_context):
    fake = FakeLifecycle()
    response = await servicer(fake).DeleteDocuments(
        ai_core_pb2.DeleteDocumentsRequest(session_id=SID, doc_ids=["a", " ", "b"]),
        fake_context,
    )
    assert response.vectors_deleted == 4
    assert fake.calls == [("docs", SID, ["a", "b"])]


async def test_list_documents_maps_rows(fake_context):
    response = await servicer(FakeLifecycle()).ListDocuments(
        ai_core_pb2.ListDocumentsRequest(session_id=SID), fake_context
    )
    [doc] = response.documents
    assert (doc.doc_id, doc.source, doc.page_title, doc.chunk_count) == (
        "d1",
        "report.pdf",
        "Annual report",
        12,
    )


async def test_rejects_non_uuid_session(fake_context):
    fake = FakeLifecycle()
    with pytest.raises(AbortError):
        await servicer(fake).DeleteSessionData(
            ai_core_pb2.DeleteSessionDataRequest(session_id="not-a-uuid"), fake_context
        )
    assert fake_context.aborted[0] == grpc.StatusCode.INVALID_ARGUMENT
    assert fake.calls == []
