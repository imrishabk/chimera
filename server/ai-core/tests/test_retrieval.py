from types import SimpleNamespace

from langchain_core.documents import Document

from app.services import retrieval


def stub_settings(**overrides):
    values = {
        "rag_default_k": 4,
        "rag_max_k": 20,
        "rag_min_score": 0.0,
        "rag_max_context_chars": 12000,
        "rag_use_mmr": False,
        "rag_mmr_lambda": 0.5,
        "rag_max_chunks_per_doc": 3,
    }
    values.update(overrides)
    return SimpleNamespace(**values)


def doc(doc_id: str, chunk_index: int, content: str | None = None) -> Document:
    return Document(
        page_content=content or f"content {doc_id} {chunk_index}",
        metadata={
            "doc_id": doc_id,
            "chunk_index": chunk_index,
            "page_title": f"Title {doc_id}",
            "source": f"{doc_id}.txt",
        },
    )


def test_clamp_k(monkeypatch):
    monkeypatch.setattr(retrieval, "get_settings", lambda: stub_settings())
    assert retrieval.clamp_k(None) == 4
    assert retrieval.clamp_k(0) == 4
    assert retrieval.clamp_k(2) == 2
    assert retrieval.clamp_k(1000) == 20


def test_dedupe_and_cap_per_document(monkeypatch):
    monkeypatch.setattr(retrieval, "get_settings", lambda: stub_settings())
    results = [
        (doc("a", 0), 0.1),
        (doc("a", 0), 0.1),  # duplicate
        (doc("a", 1), 0.2),
        (doc("a", 2), 0.3),
        (doc("a", 3), 0.4),
        (doc("b", 0), 0.5),
        (doc("b", 1), 0.6),
    ]
    kept = retrieval.dedupe_and_cap(results, max_chunks_per_doc=2)
    keys = [(item.metadata["doc_id"], item.metadata["chunk_index"]) for item, _ in kept]
    assert keys == [("a", 0), ("a", 1), ("b", 0), ("b", 1)]


def test_min_score_is_only_applied_when_configured(monkeypatch):
    results = [(doc("a", 0), 0.1), (doc("a", 1), 0.9)]
    monkeypatch.setattr(retrieval, "get_settings", lambda: stub_settings(rag_min_score=0.0))
    assert len(retrieval.filter_by_min_score(results)) == 2

    monkeypatch.setattr(retrieval, "get_settings", lambda: stub_settings(rag_min_score=0.5))
    assert [score for _, score in retrieval.filter_by_min_score(results)] == [0.9]


def test_build_context_respects_char_budget(monkeypatch):
    monkeypatch.setattr(
        retrieval,
        "get_settings",
        lambda: stub_settings(rag_max_context_chars=15, rag_max_chunks_per_doc=3),
    )
    results = [
        (doc("a", 0, "0123456789"), 0.1),
        (doc("b", 0, "abcdefghij"), 0.2),
    ]
    sources = retrieval.build_context(results)
    assert [source.index for source in sources] == [1, 2]
    assert sources[0].content == "0123456789"
    assert sources[0].truncated is False
    assert sources[1].content == "abcde"
    assert sources[1].truncated is True
    assert sum(len(source.content) for source in sources) == 15


def test_build_context_applies_selection(monkeypatch):
    monkeypatch.setattr(retrieval, "get_settings", lambda: stub_settings())
    results = [
        (doc("a", 0), 0.1),
        (doc("a", 0), 0.1),
        (doc("a", 1), 0.2),
        (doc("a", 2), 0.3),
        (doc("a", 3), 0.4),
    ]
    sources = retrieval.build_context(results, max_chunks_per_doc=2)
    assert len(sources) == 2
    assert [source.metadata["chunk_index"] for source in sources] == [0, 1]


def test_format_context_includes_source_numbers(monkeypatch):
    monkeypatch.setattr(retrieval, "get_settings", lambda: stub_settings())
    sources = retrieval.build_context([(doc("a", 0, "hello"), 0.1)])
    text = retrieval.format_context(sources)
    assert "[Source 1]" in text
    assert "Title a" in text
    assert "hello" in text


def test_dedupe_falls_back_to_content_hash(monkeypatch):
    monkeypatch.setattr(retrieval, "get_settings", lambda: stub_settings())
    first = Document(page_content="same", metadata={})
    second = Document(page_content="same", metadata={})
    kept = retrieval.dedupe_and_cap([(first, 0.1), (second, 0.2)])
    assert len(kept) == 1
