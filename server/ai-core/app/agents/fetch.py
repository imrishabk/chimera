"""SSRF-guarded URL fetch for agents.

Mirrors the worker's URL-fetch rules: http(s) only, every resolved address
must be public, no redirects followed, bounded size and time. Model output
never chooses the scheme or bypasses these checks.
"""

from __future__ import annotations

import asyncio
import ipaddress
import re
import socket
from dataclasses import dataclass
from urllib.parse import urlsplit

import httpx

ALLOWED_SCHEMES = {"http", "https"}
URL_PATTERN = re.compile(r"https?://[^\s<>\"')\]]+")


class FetchBlockedError(Exception):
    """Raised when a URL is not allowed (scheme, host or address)."""


@dataclass
class FetchedPage:
    url: str
    content_type: str
    text: str
    truncated: bool


def extract_urls(text: str, limit: int = 3) -> list[str]:
    seen: list[str] = []
    for match in URL_PATTERN.findall(text or ""):
        url = match.rstrip(".,;:")
        if url not in seen:
            seen.append(url)
        if len(seen) >= limit:
            break
    return seen


def _is_public(address: str) -> bool:
    ip = ipaddress.ip_address(address)
    return not (
        ip.is_private
        or ip.is_loopback
        or ip.is_link_local
        or ip.is_multicast
        or ip.is_reserved
        or ip.is_unspecified
        or (ip.version == 6 and ip.ipv4_mapped is not None and not _is_public(str(ip.ipv4_mapped)))
    )


async def check_url(url: str, resolver=None) -> None:
    """Raise FetchBlockedError unless the URL resolves only to public addresses."""
    parts = urlsplit(url)
    if parts.scheme not in ALLOWED_SCHEMES:
        raise FetchBlockedError(f"scheme {parts.scheme!r} is not allowed")
    host = parts.hostname
    if not host:
        raise FetchBlockedError("URL has no host")
    if parts.username or parts.password:
        raise FetchBlockedError("credentials in URLs are not allowed")
    resolve = resolver or _resolve
    try:
        addresses = await resolve(host)
    except OSError as exc:
        raise FetchBlockedError(f"cannot resolve {host}") from exc
    if not addresses:
        raise FetchBlockedError(f"cannot resolve {host}")
    for address in addresses:
        if not _is_public(address):
            raise FetchBlockedError(f"{host} resolves to a non-public address")


async def _resolve(host: str) -> list[str]:
    loop = asyncio.get_running_loop()
    infos = await loop.getaddrinfo(host, None, type=socket.SOCK_STREAM)
    return sorted({info[4][0] for info in infos})


async def fetch_url(
    url: str,
    *,
    max_bytes: int,
    timeout_sec: float,
    resolver=None,
    transport: httpx.AsyncBaseTransport | None = None,
) -> FetchedPage:
    await check_url(url, resolver)
    async with httpx.AsyncClient(
        follow_redirects=False, timeout=timeout_sec, transport=transport
    ) as client:
        async with client.stream("GET", url, headers={"User-Agent": "chimera-agent"}) as resp:
            if resp.is_redirect:
                raise FetchBlockedError("redirects are not followed")
            resp.raise_for_status()
            content_type = resp.headers.get("content-type", "")
            if not (
                content_type.startswith("text/") or "json" in content_type or "xml" in content_type
            ):
                raise FetchBlockedError(f"unsupported content type {content_type!r}")
            chunks: list[bytes] = []
            size = 0
            truncated = False
            async for chunk in resp.aiter_bytes():
                size += len(chunk)
                if size > max_bytes:
                    chunks.append(chunk[: max(0, max_bytes - (size - len(chunk)))])
                    truncated = True
                    break
                chunks.append(chunk)
    raw = b"".join(chunks).decode("utf-8", errors="replace")
    text = re.sub(r"<(script|style)[^>]*>.*?</\1>", " ", raw, flags=re.S | re.I)
    text = re.sub(r"<[^>]+>", " ", text)
    text = re.sub(r"\s+", " ", text).strip()
    return FetchedPage(url=url, content_type=content_type, text=text, truncated=truncated)
