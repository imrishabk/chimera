from types import SimpleNamespace

import pytest
from langchain_core.messages import AIMessage, HumanMessage, SystemMessage

from app.core.exceptions import ResourceExhaustedError, UnavailableError
from app.services import llm as llm_module
from app.services.llm import (
    ainvoke_with_fallback,
    astream_with_fallback,
    estimate_tokens,
    map_provider_error,
    trim_messages_for_budget,
)


class FakeRateLimitError(Exception):
    status_code = 429
    retry_after = 2


class FakeTimeoutError(TimeoutError):
    pass


class FakeLLM:
    def __init__(self, *, response=None, error=None, chunks=None, error_after_chunks=None):
        self.response = response
        self.error = error
        self.chunks = chunks or []
        self.error_after_chunks = error_after_chunks
        self.calls = 0
        self.stream_calls = 0

    async def ainvoke(self, messages):
        self.calls += 1
        if self.error:
            raise self.error
        return AIMessage(content=self.response or "ok")

    async def astream(self, messages):
        self.stream_calls += 1
        for chunk in self.chunks:
            yield AIMessage(content=chunk)
        if self.error or self.error_after_chunks:
            raise self.error or self.error_after_chunks


def test_map_provider_error_codes():
    assert isinstance(map_provider_error(FakeRateLimitError()), ResourceExhaustedError)
    assert isinstance(map_provider_error(FakeTimeoutError()), UnavailableError)
    assert map_provider_error(FakeRateLimitError()).grpc_code.name == "RESOURCE_EXHAUSTED"


async def test_ainvoke_uses_fallback_after_primary_error():
    primary = FakeLLM(error=RuntimeError("boom"))
    fallback = FakeLLM(response="fallback answer")

    response = await ainvoke_with_fallback(
        [HumanMessage(content="hi")],
        primary=lambda: primary,
        fallback=lambda: fallback,
    )

    assert response.content == "fallback answer"
    assert primary.calls == 1
    assert fallback.calls == 1


async def test_ainvoke_without_fallback_raises_mapped_error():
    primary = FakeLLM(error=FakeRateLimitError())

    with pytest.raises(ResourceExhaustedError):
        await ainvoke_with_fallback(
            [HumanMessage(content="hi")],
            primary=lambda: primary,
            fallback=lambda: None,
        )


async def test_stream_uses_fallback_only_before_first_token():
    primary = FakeLLM(chunks=[], error=RuntimeError("boom"))
    fallback = FakeLLM(chunks=["fallback"])

    chunks = [
        chunk.content
        async for chunk in astream_with_fallback(
            [HumanMessage(content="hi")],
            primary=lambda: primary,
            fallback=lambda: fallback,
        )
    ]

    assert chunks == ["fallback"]
    assert fallback.stream_calls == 1


async def test_stream_does_not_switch_after_tokens_emitted():
    primary = FakeLLM(chunks=["partial"], error_after_chunks=RuntimeError("boom"))
    fallback = FakeLLM(chunks=["fallback"])

    with pytest.raises(UnavailableError):
        async for _ in astream_with_fallback(
            [HumanMessage(content="hi")],
            primary=lambda: primary,
            fallback=lambda: fallback,
        ):
            pass

    assert fallback.stream_calls == 0


def test_trim_messages_respects_message_budget():
    messages = [HumanMessage(content="one"), HumanMessage(content="two")]
    trimmed = trim_messages_for_budget(messages, max_messages=1, max_input_tokens=1000)
    assert [message.content for message in trimmed] == ["two"]


def test_trim_messages_respects_token_budget_and_keeps_last():
    messages = [
        SystemMessage(content="system"),
        HumanMessage(content="a" * 400),
        HumanMessage(content="b" * 400),
    ]
    trimmed = trim_messages_for_budget(
        messages, max_messages=10, max_input_tokens=estimate_tokens("b" * 400) + 5
    )
    assert trimmed[-1].content == "b" * 400
    assert any(message.content == "system" for message in trimmed)


def test_get_llm_passes_resilience_settings(monkeypatch):
    captured = {}

    class FakeChatOpenAI:
        def __init__(self, **kwargs):
            captured.update(kwargs)

    monkeypatch.setattr(llm_module, "ChatOpenAI", FakeChatOpenAI)
    monkeypatch.setattr(
        llm_module,
        "get_settings",
        lambda: SimpleNamespace(
            model_provider="http://provider",
            provider_api_key="key",
            chat_model="primary",
            llm_timeout_sec=12.5,
            llm_max_retries=3,
            llm_max_tokens=256,
        ),
    )
    llm_module.get_llm.cache_clear()

    llm_module.get_llm()

    assert captured["model"] == "primary"
    assert captured["timeout"] == 12.5
    assert captured["max_retries"] == 3
    assert captured["max_tokens"] == 256
    assert captured["streaming"] is True
    llm_module.get_llm.cache_clear()
