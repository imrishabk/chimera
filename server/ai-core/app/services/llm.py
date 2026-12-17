"""LLM construction and resilience helpers.

Provider calls are idempotent only before the first streamed token. The helpers
below retry/fallback in that window and map provider failures to the gRPC
status codes in spec 08. Prompt content and API keys are never logged.
"""

from __future__ import annotations

from collections.abc import AsyncIterator, Callable
from functools import lru_cache
from typing import Any

import structlog
from langchain_core.messages import BaseMessage, SystemMessage
from langchain_openai import ChatOpenAI

from app.core.config import get_settings
from app.core.exceptions import (
    AIServiceError,
    ExternalServiceError,
    ResourceExhaustedError,
    UnavailableError,
)

logger = structlog.get_logger()


@lru_cache
def get_llm(model: str | None = None) -> ChatOpenAI:
    settings = get_settings()
    kwargs: dict[str, Any] = {
        "base_url": settings.model_provider,
        "api_key": settings.provider_api_key,
        "model": model or settings.chat_model,
        "streaming": True,
        "timeout": settings.llm_timeout_sec,
        "max_retries": settings.llm_max_retries,
    }
    if settings.llm_max_tokens > 0:
        kwargs["max_tokens"] = settings.llm_max_tokens
    return ChatOpenAI(**kwargs)


def get_fallback_llm() -> ChatOpenAI | None:
    model = get_settings().chat_model_fallback.strip()
    if not model:
        return None
    return get_llm(model)


def provider_status_code(exc: BaseException) -> int | None:
    for attr in ("status_code", "http_status", "code"):
        value = getattr(exc, attr, None)
        if isinstance(value, int):
            return value
    response = getattr(exc, "response", None)
    status = getattr(response, "status_code", None)
    return status if isinstance(status, int) else None


def map_provider_error(exc: BaseException) -> AIServiceError:
    """Map a provider exception to a safe gRPC-facing error.

    The returned message is deliberately generic: exception text can contain
    request URLs, prompts, or key fragments.
    """
    status = provider_status_code(exc)
    name = type(exc).__name__
    logger.warning(
        "LLM provider error",
        error_type=name,
        status_code=status,
        retry_after=getattr(exc, "retry_after", None),
    )
    if status == 429 or "RateLimit" in name:
        return ResourceExhaustedError("model provider rate limit exceeded")
    if status in (401, 403) or "Authentication" in name:
        return UnavailableError("model provider authentication failed")
    if status is not None and status >= 500:
        return UnavailableError("model provider unavailable")
    if "Timeout" in name or "Connection" in name or status in (408, 504):
        return UnavailableError("model provider timed out")
    return ExternalServiceError("model provider request failed")


async def ainvoke_with_fallback(
    messages: list[BaseMessage] | str,
    *,
    primary: Callable[[], ChatOpenAI] | ChatOpenAI | None = None,
    fallback: Callable[[], ChatOpenAI | None] | ChatOpenAI | None = None,
):
    """Invoke a unary chat completion, using the fallback model once on error."""
    primary_llm = _resolve(primary) or get_llm()
    fallback_llm = _resolve(fallback) if fallback is not None else get_fallback_llm()

    try:
        return await primary_llm.ainvoke(messages)
    except Exception as exc:  # noqa: BLE001
        mapped = map_provider_error(exc)
        if fallback_llm is None:
            raise mapped from exc
        logger.warning("Primary model failed; trying fallback model")
        try:
            return await fallback_llm.ainvoke(messages)
        except Exception as fallback_exc:  # noqa: BLE001
            raise map_provider_error(fallback_exc) from fallback_exc


async def astream_with_fallback(
    messages: list[BaseMessage] | str,
    *,
    primary: Callable[[], ChatOpenAI] | ChatOpenAI | None = None,
    fallback: Callable[[], ChatOpenAI | None] | ChatOpenAI | None = None,
) -> AsyncIterator:
    """Stream tokens; switch to the fallback only before the first token."""
    primary_llm = _resolve(primary) or get_llm()
    fallback_llm = _resolve(fallback) if fallback is not None else get_fallback_llm()

    emitted = False
    try:
        async for chunk in primary_llm.astream(messages):
            emitted = True
            yield chunk
        return
    except Exception as exc:  # noqa: BLE001
        if emitted:
            mapped = map_provider_error(exc)
            if type(mapped) is ExternalServiceError:
                # A stream cut off mid-answer is transient from the caller's view.
                mapped = UnavailableError("model provider stream interrupted")
            raise mapped from exc
        if fallback_llm is None:
            raise map_provider_error(exc) from exc
        logger.warning("Primary stream failed before first token; using fallback")

    try:
        async for chunk in fallback_llm.astream(messages):
            yield chunk
    except Exception as exc:  # noqa: BLE001
        raise map_provider_error(exc) from exc


def _resolve(
    value: Callable[[], ChatOpenAI] | ChatOpenAI | None,
) -> ChatOpenAI | None:
    if value is None:
        return None
    if callable(value):
        return value()
    return value


# --- Token budget ----------------------------------------------------------


def message_text(message: BaseMessage | Any) -> str:
    content = getattr(message, "content", message)
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        parts: list[str] = []
        for block in content:
            if isinstance(block, dict):
                parts.append(str(block.get("text", "")))
            else:
                parts.append(str(getattr(block, "text", block) or ""))
        return "".join(parts)
    return str(content) if content else ""


def estimate_tokens(text: str) -> int:
    """Cheap provider-agnostic estimate (no tokenizer dependency)."""
    return max(1, (len(text) + 3) // 4)


def trim_messages_for_budget(
    messages: list[BaseMessage],
    *,
    max_messages: int,
    max_input_tokens: int,
) -> list[BaseMessage]:
    """Keep the newest turns within the message and token budgets.

    System messages are preserved where possible; the most recent message is
    never dropped.
    """
    kept = list(messages)
    if max_messages > 0:
        kept = kept[-max_messages:]

    def total() -> int:
        return sum(estimate_tokens(message_text(message)) for message in kept)

    while len(kept) > 1 and max_input_tokens > 0 and total() > max_input_tokens:
        drop_index = 0
        for index, message in enumerate(kept[:-1]):
            if not isinstance(message, SystemMessage):
                drop_index = index
                break
        kept.pop(drop_index)
    return kept


def prepare_messages(messages: list[BaseMessage]) -> list[BaseMessage]:
    """Apply the configured token budget to a prompt history."""
    settings = get_settings()
    return trim_messages_for_budget(
        messages,
        max_messages=settings.chat_history_max_messages,
        max_input_tokens=settings.chat_max_input_tokens,
    )
