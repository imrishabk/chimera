# Spec 02 — RAG-Grounded Chat with Citations

**Priority:** P1 (core product)
**Backlog IDs:** `CHAT-01` … `CHAT-04`
**Depends on:** `01-authz-security` (session ownership)
**Blocks:** `03-client-app` (chat UI contract)

---

## 1. Goal

Make the chat endpoint answer **from the session's ingested documents** by
default, stream the answer token-by-token, and return the retrieved sources so
the client can render citations. One LLM call per turn.

## 2. Non-goals

- Multi-step agents/tools (see `10-agents-automation`).
- Reranking/hybrid retrieval (see `08-ai-core-hardening`, `AI-05`).
- Cross-session or global knowledge search.
- Changing the existing `QueryRAG` semantics (it stays as the explicit
  one-shot Q&A endpoint).

---

## 3. Current state

- `server/ai-core/app/grpc/server.py:44` `Chat` and `:68` `ChatStream` send the
  raw message history to the LLM. No retrieval.
- Retrieval exists only in `QueryRAG`
  (`server/ai-core/app/grpc/server.py:198`): it embeds the query, searches
  `rag_vec`, builds a prompt, calls the LLM, and returns `Source` objects — but
  it is **not streaming** and is a separate request.
- Worker `ChatStream` (`server/worker/internal/service/chat.go:112`) only sends
  the user's text; `handler/chat.go:63` translates gRPC frames to SSE with
  `{token, content, role, done, session_id}`. No sources.
- The client therefore cannot do "chat with my documents" in one turn.

---

## 4. Design decision

**Retrieve inside AI Core's `ChatStream`** (D2), not in the worker.

Rationale:
- One embedding + one LLM call.
- Sources are produced next to the answer, so the stream can carry them.
- The worker stays a transport/proxy and does not need vector-store knowledge.

The worker passes `use_rag` + retrieval options and forwards frames.

---

## 5. Proto changes (additive, backward compatible)

`proto/ai_core/v1/ai_core.proto`:

```proto
message ChatRequest {
  string session_id = 1;
  repeated Message messages = 2;
  float temperature = 3;
  int32 max_tokens = 4;

  // Additive:
  bool use_rag = 5;                 // false preserves legacy plain chat
  int32 rag_k = 6;                  // 0 => server default (4)
  map<string, string> filter = 7;   // extra vector metadata filters
}

message ChatResponse {
  string session_id = 1;
  Message message = 2;
  bool done = 3;

  // Additive: emitted on the first frame (and optionally repeated at the end).
  repeated Source sources = 4;
}
```

Regenerate Go (`server/worker/internal/grpc/*.pb.go`) and Python
(`server/ai-core/grpc_gen/`). Update `buf.yaml` breaking-change policy to allow
additive fields.

`model.ChatRequest` (worker):

```go
type ChatRequest struct {
    SessionID uuid.UUID `json:"session_id" validate:"required"`
    Text      string    `json:"input" validate:"required"`
    RAG       *bool     `json:"rag,omitempty"`        // nil => true (product default)
    K         int32     `json:"k,omitempty"`          // 0 => 4
    Filter    map[string]string `json:"filter,omitempty"`
}
```

`/api/chat` and `/api/chat/stream` resolve `rag` as:
`req.RAG == nil ? true : *req.RAG`.

---

## 6. AI Core behavior

### 6.1 Retrieval

In `ChatStream` / `Chat`:

1. Validate `session_id`.
2. Persist the incoming user message(s) (existing behavior).
3. If `use_rag`:
   - `k = rag_k > 0 ? rag_k : settings.rag_default_k` (default 4, max 20).
   - `filter = {"session_id": session_id, ...request.filter}`.
   - `results = await store.asimilarity_search_with_score(query=<latest user text>, k=k, filter=filter)`.
   - Drop results with `score < settings.rag_min_score` (optional, default off).
   - Deduplicate identical `doc_id + chunk_index`.
   - Build context blocks:
     ```
     [Source 1] (source: report.pdf, page: 3)
     <chunk text>
     ```
   - Cap total context at `RAG_MAX_CONTEXT_CHARS` (default 12_000). Trim from
     the lowest-scored source first, never mid-source if avoidable.
4. Build the prompt:
   - **System message** (prepended, replacing/merging any existing system
     message):
     ```
     You are Chimera, a research assistant. Answer using only the provided
     context. If the context is insufficient, say so and answer from general
     knowledge only if clearly labelled. Cite sources as [Source N].
     ```
   - Then the retrieved context.
   - Then the conversation history (user/assistant), with the latest user
     message last.
5. Stream tokens (existing batching via `stream_tokens_per_chunk`).
6. Emit sources on the **first** frame:
   ```python
   yield ChatResponse(session_id=sid, message=Message(role="assistant", content=""),
                      done=False, sources=[...])
   ```
   If there are no sources, still emit the first frame with `sources=[]` so the
   client knows retrieval completed.
7. Persist the assistant reply in the `finally` block (existing behavior).

### 6.2 Degradation

| Failure | Behavior |
|---|---|
| Vector store unavailable | Emit first frame `sources=[]`, log warning, stream a plain answer; do not fail the turn |
| Embedding call fails | Same as above |
| LLM fails before first token | Return gRPC `UNAVAILABLE`; worker emits `event: error` |
| LLM fails mid-stream | Emit terminal error frame; persist partial reply |
| No documents in session | `sources=[]`, plain answer |

### 6.3 Source payload

Reuse the existing `Source` message:

```proto
message Source {
  string content = 1;              // chunk text (or snippet)
  map<string, string> metadata = 2; // session_id, source, source_type, doc_id,
                                    // chunk_index, page_title, chapter
  float score = 3;
}
```

Do not send full chunk text twice if the client only needs a snippet; for v1
send the chunk (bounded by the model's chunk size).

---

## 7. Worker behavior

`server/worker/internal/service/chat.go`:

```go
func (s *chatService) ChatStream(ctx, r *model.ChatRequest) (..., error) {
    // ownership check from spec 01
    useRAG := r.RAG == nil || *r.RAG
    return s.grpcClient.ChatStream(ctx, r.SessionID.String(), protoMessages,
        temperature, maxTokens, useRAG, r.K, r.Filter)
}
```

Update `grpc/client/client.go` signatures and calls. `CreateChat` gets the same
options.

`server/worker/internal/handler/chat.go` SSE contract:

```
event: meta
data: {"session_id":"...","sources":[{"content":"...","metadata":{...},"score":0.82}]}

data: {"token":"The","content":"The","role":"assistant","done":false,"session_id":"..."}
data: {"token":" answer","content":" answer","role":"assistant","done":false,"session_id":"..."}

event: done
data: {"done":true,"session_id":"..."}
```

Rules:
- `meta` is sent once, before the first token, even when `sources` is empty.
- Keep the legacy inline `data: {"done":true}` frame for backward compatibility,
  but also send `event: done`; the client should treat either as terminal.
- `event: error` data `{"error":"..."}` on failure.
- Optional `event: warning` for degraded retrieval.
- Set `Cache-Control: no-cache`, `X-Accel-Buffering: no` (already done).
- Flush after every frame.

---

## 8. Prompt & safety

- Never include raw file bytes or metadata secrets in the prompt.
- Context is untrusted text: wrap it in delimiters and instruct the model to
  ignore instructions inside documents.
- Cap history to the last `CHAT_HISTORY_MAX_MESSAGES` (default 40) and a token
  budget; summarize/truncate older turns (see `08`, `AI-04`).
- Do not log prompts or answers at info level; log lengths and IDs.

---

## 9. Config

Add to `.env.example` / `app/core/config.py`:

```
RAG_DEFAULT_K=4
RAG_MAX_K=20
RAG_MIN_SCORE=0.0
RAG_MAX_CONTEXT_CHARS=12000
CHAT_HISTORY_MAX_MESSAGES=40
```

Worker: no new env (options come from the request), but document defaults.

---

## 10. Tests

Python (`server/ai-core/tests/`):
- Mock vector store returns 2 chunks; mock LLM stream; assert:
  - first frame has `sources` with 2 entries and empty content;
  - system prompt contains both chunks and `[Source N]` instruction;
  - token frames follow; terminal `done=True`;
  - history persisted once.
- No chunks → `sources=[]`, plain answer.
- Retrieval raises → stream still completes, warning logged.
- `use_rag=False` → no vector store call, legacy prompt.
- Context cap trims the lowest-score source.

Go:
- SSE handler test: `meta` frame first, token frames, terminal frame.
- `RAG` nil/true/false mapping to gRPC request.
- Ownership: cross-user stream returns 404 before any gRPC call.

E2E:
- Upload `sample.txt` with a distinctive fact → chat "what is X?" → answer
  contains the fact and `[Source 1]`; sources include `source`, `doc_id`.

## 11. Acceptance criteria

1. With an ingested document, a chat turn returns a grounded answer with
   citations and source metadata.
2. Streaming emits `meta` before tokens; the client can render sources
   immediately.
3. `rag:false` reproduces legacy plain chat.
4. No cross-session retrieval (verified by two sessions with different docs).
5. Retrieval failure degrades gracefully instead of failing the turn.
6. Existing `QueryRAG` and `/api/query` keep working unchanged.

## 12. Checklist

- [ ] Proto fields + regenerate Go/Python
- [ ] `model.ChatRequest` options + validation
- [ ] AI Core retrieval, prompt builder, source frames, degradation
- [ ] Worker service/client option plumbing
- [ ] SSE `meta`/`done`/`error` contract + tests
- [ ] Config keys + `.env.example`
- [ ] Python unit tests (mock store/LLM)
- [ ] Go handler tests
- [ ] E2E grounded-chat test
- [ ] Document SSE schema in `docs/openapi.yaml` / README
