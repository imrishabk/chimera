from langchain_core.documents import Document
from langchain_core.messages import AIMessage, HumanMessage, SystemMessage

from app.grpc.server import AIServiceServicer
from app.services.grounding import Grounding, grounded_messages
from app.services.retrieval import ContextSource
from grpc_gen import ai_core_pb2


class RecordingLLM:
    def __init__(self, chunks=("Paris ", "is the capital [Source 1].")):
        self.chunks = list(chunks)
        self.prompts = []

    async def astream(self, messages):
        self.prompts.append(messages)
        for chunk in self.chunks:
            yield AIMessage(content=chunk)

    async def ainvoke(self, messages):
        self.prompts.append(messages)
        return AIMessage(content="".join(self.chunks))


class FakeStore:
    def __init__(self, results=None, error=None):
        self.results = results or []
        self.error = error
        self.calls = []

    async def asimilarity_search_with_score(self, query, k, filter):
        self.calls.append({"query": query, "k": k, "filter": filter})
        if self.error:
            raise self.error
        return self.results


class MemoryHistory:
    def __init__(self):
        self.messages = {}

    async def add(self, session_id, messages):
        self.messages.setdefault(session_id, []).extend(messages)

    async def get(self, session_id, *args, **kwargs):
        return list(self.messages.get(session_id, []))


def make_servicer(store, llm):
    history = MemoryHistory()

    async def store_factory():
        return store

    servicer = AIServiceServicer(
        llm=lambda: llm,
        vector_store=store_factory,
        add_message_func=history.add,
        get_messages_func=history.get,
    )
    return servicer, history


def request(use_rag=True, k=0):
    return ai_core_pb2.ChatRequest(
        session_id="s1",
        messages=[ai_core_pb2.Message(role="user", content="What is the capital of France?")],
        use_rag=use_rag,
        rag_k=k,
    )


async def collect(servicer, req, context):
    return [frame async for frame in servicer.ChatStream(req, context)]


async def test_stream_sends_sources_first_and_grounds_prompt(fake_context):
    store = FakeStore(
        results=[
            (
                Document(
                    page_content="Paris is the capital of France.",
                    metadata={"source": "atlas.txt", "doc_id": "d1", "chunk_index": 0},
                ),
                0.91,
            )
        ]
    )
    llm = RecordingLLM()
    servicer, history = make_servicer(store, llm)

    frames = await collect(servicer, request(k=3), fake_context)

    first = frames[0]
    assert first.done is False and first.message.content == ""
    assert [s.content for s in first.sources] == ["Paris is the capital of France."]
    assert first.sources[0].metadata["source"] == "atlas.txt"
    assert frames[-1].done is True
    assert store.calls[0]["filter"] == {"session_id": "s1"}
    assert store.calls[0]["k"] == 3

    prompt = llm.prompts[0]
    assert isinstance(prompt[0], SystemMessage)
    assert "Paris is the capital of France." in prompt[0].content
    assert "[Source 1]" in prompt[0].content
    assert isinstance(prompt[-1], HumanMessage)

    stored = history.messages["s1"]
    assert stored[-1].content == "Paris is the capital [Source 1]."
    # The grounding system prompt is never persisted into history.
    assert not any(isinstance(m, SystemMessage) for m in stored)


async def test_stream_degrades_when_retrieval_fails(fake_context):
    servicer, _ = make_servicer(FakeStore(error=RuntimeError("db down")), RecordingLLM())

    frames = await collect(servicer, request(), fake_context)

    assert list(frames[0].sources) == []
    assert "not grounded" in frames[0].warning
    assert "".join(f.message.content for f in frames).startswith("Paris")
    assert frames[-1].done is True


async def test_plain_chat_skips_retrieval(fake_context):
    store = FakeStore()
    llm = RecordingLLM()
    servicer, _ = make_servicer(store, llm)

    frames = await collect(servicer, request(use_rag=False), fake_context)

    assert store.calls == []
    assert all(len(f.sources) == 0 for f in frames)
    assert not isinstance(llm.prompts[0][0], SystemMessage)


async def test_unary_chat_returns_sources(fake_context):
    store = FakeStore(results=[(Document(page_content="ctx", metadata={"source": "a.md"}), 0.5)])
    servicer, _ = make_servicer(store, RecordingLLM(chunks=["answer"]))

    response = await servicer.Chat(request(), fake_context)

    assert response.message.content == "answer"
    assert [s.content for s in response.sources] == ["ctx"]


def test_grounded_messages_merges_system_prompts():
    history = [SystemMessage(content="Be brief."), HumanMessage(content="q")]
    sources = [ContextSource(index=1, content="evidence", score=0.9, metadata={"source": "x"})]

    messages = grounded_messages(history, Grounding(sources=sources))

    assert len([m for m in messages if isinstance(m, SystemMessage)]) == 1
    assert "Be brief." in messages[0].content
    assert "<context>" in messages[0].content
    assert messages[-1].content == "q"


def test_grounded_messages_without_sources_says_so():
    messages = grounded_messages([HumanMessage(content="q")], Grounding())
    assert "do not cover it" in messages[0].content


async def test_reply_is_persisted_before_done_frame(fake_context):
    servicer, history = make_servicer(FakeStore(), RecordingLLM(chunks=["full ", "answer"]))

    async for frame in servicer.ChatStream(request(use_rag=False), fake_context):
        if frame.done:
            # The caller may read history the moment it sees done=True.
            assert history.messages["s1"][-1].content == "full answer"
            break


async def test_partial_reply_is_persisted_on_disconnect(fake_context):
    servicer, history = make_servicer(FakeStore(), RecordingLLM(chunks=["one ", "two ", "three"]))
    servicer.settings.stream_tokens_per_chunk = 1
    stream = servicer.ChatStream(request(use_rag=False), fake_context)

    first = await stream.__anext__()
    assert first.message.content == "one "
    await stream.aclose()  # client went away mid-answer

    assert history.messages["s1"][-1].content == "one "
