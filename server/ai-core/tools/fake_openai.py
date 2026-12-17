"""Deterministic OpenAI-compatible stub for local end-to-end runs and CI.

Serves ``POST /v1/embeddings`` and ``POST /v1/chat/completions`` (streaming
and unary) with no network access and no API key. Embeddings are hashed
bag-of-words vectors, so passages that share words with a question rank
highest. Chat answers quote the first sentence of ``[Source 1]`` from the
grounded prompt, which lets tests assert that retrieval reached the model.

    python tools/fake_openai.py --port 8765 --dim 64
    MODEL_PROVIDER=http://127.0.0.1:8765/v1 EMBED_DIM=64 ...
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import re
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

WORD = re.compile(r"[a-z0-9]+")


def embed(text: str, dim: int) -> list[float]:
    vector = [0.0] * dim
    for word in WORD.findall(text.lower()):
        bucket = int.from_bytes(hashlib.sha256(word.encode()).digest()[:4], "big") % dim
        vector[bucket] += 1.0
    norm = math.sqrt(sum(v * v for v in vector)) or 1.0
    return [v / norm for v in vector]


def message_text(message: dict) -> str:
    content = message.get("content") or ""
    if isinstance(content, list):
        return "".join(str(part.get("text", "")) for part in content if isinstance(part, dict))
    return str(content)


def answer_for(messages: list[dict]) -> str:
    prompt = "\n".join(message_text(m) for m in messages)
    match = re.search(r"\[Source 1\][^\n]*\n(.+?)(?=\n\[Source \d+\]|\n</context>|$)", prompt, re.S)
    if match:
        lines = [
            line.strip()
            for line in match.group(1).splitlines()
            if line.strip() and not line.lstrip().startswith("#")
        ]
        body = " ".join(lines)
        sentence = re.split(r"(?<=[.!?])\s", body, maxsplit=1)[0]
        return f"According to the documents, {sentence} [Source 1]"
    question = next((message_text(m) for m in reversed(messages) if m.get("role") == "user"), "")
    return f"The session's documents do not cover this. You asked: {question}"


class Handler(BaseHTTPRequestHandler):
    dim = 64

    def log_message(self, *_args) -> None:  # quiet
        pass

    def _json(self, status: int, payload: dict) -> None:
        body = json.dumps(payload).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self) -> None:  # noqa: N802
        self._json(200, {"object": "list", "data": [{"id": "fake", "object": "model"}]})

    def do_POST(self) -> None:  # noqa: N802
        length = int(self.headers.get("Content-Length") or 0)
        request = json.loads(self.rfile.read(length) or b"{}")
        if self.path.endswith("/embeddings"):
            inputs = request.get("input")
            inputs = [inputs] if isinstance(inputs, str) else list(inputs or [])
            self._json(
                200,
                {
                    "object": "list",
                    "model": request.get("model", "fake"),
                    "data": [
                        {"object": "embedding", "index": i, "embedding": embed(str(t), self.dim)}
                        for i, t in enumerate(inputs)
                    ],
                    "usage": {"prompt_tokens": 0, "total_tokens": 0},
                },
            )
            return
        if self.path.endswith("/chat/completions"):
            text = answer_for(request.get("messages") or [])
            created = int(time.time())
            if not request.get("stream"):
                self._json(
                    200,
                    {
                        "id": "fake-1",
                        "object": "chat.completion",
                        "created": created,
                        "model": request.get("model", "fake"),
                        "choices": [
                            {
                                "index": 0,
                                "message": {"role": "assistant", "content": text},
                                "finish_reason": "stop",
                            }
                        ],
                        "usage": {"prompt_tokens": 0, "completion_tokens": 0, "total_tokens": 0},
                    },
                )
                return
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()
            for word in re.findall(r"\S+\s*", text) + [None]:
                delta = {"content": word} if word is not None else {}
                chunk = {
                    "id": "fake-1",
                    "object": "chat.completion.chunk",
                    "created": created,
                    "model": request.get("model", "fake"),
                    "choices": [
                        {
                            "index": 0,
                            "delta": delta,
                            "finish_reason": None if word is not None else "stop",
                        }
                    ],
                }
                self.wfile.write(f"data: {json.dumps(chunk)}\n\n".encode())
                self.wfile.flush()
            self.wfile.write(b"data: [DONE]\n\n")
            return
        self._json(404, {"error": {"message": "not found"}})


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=8765)
    parser.add_argument("--dim", type=int, default=64)
    args = parser.parse_args()
    Handler.dim = args.dim
    server = ThreadingHTTPServer((args.host, args.port), Handler)
    print(f"fake OpenAI listening on http://{args.host}:{args.port}/v1 dim={args.dim}", flush=True)
    server.serve_forever()


if __name__ == "__main__":
    main()
