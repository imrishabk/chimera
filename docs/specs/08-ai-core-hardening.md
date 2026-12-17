# Spec 08 — AI Core Hardening

**Priority:** P3
**Backlog IDs:** `AI-01` … `AI-08`
**Depends on:** `05-observability-ops`, `06-ci-docker`
**Blocks:** reliable production use, `10-agents-automation`

---

## 1. Goal

Make AI Core safe to run against real embedding models and real traffic:
configurable vector dimensions verified at boot, versioned schema, gRPC
interceptors (auth/logging/limits/health), resilient LLM calls, deterministic
ingestion, and correct error propagation.

## 2. Non-goals

- Replacing LangChain or pgvector.
- Multi-provider routing/failover beyond one fallback model.
- Fine-tuning or self-hosted inference.

---

## 3. Current state (issues)

1. **Hardcoded vector size**: `VECTOR_SIZE = 2048`
   (`server/ai-core/app/services/vector_store.py:9`) while `EMBED_MODEL` is
   configurable. A model with a different dimension makes every insert fail at
   runtime.
2. **No schema migrations**: tables are auto-created at startup
   (`app/main.py:21`, `ensure_docs_table`, `ensure_chat_history_table`). Schema
   drift is invisible and unversioned.
3. **No indexes** on `rag_vec` metadata columns; the library creates none.
   Session-filtered searches sequential-scan. pgvector HNSW/IVFFlat indexes cap
   `vector` at 2,000 dimensions, so a 2048-dim column cannot use the default
   index type.
4. **LLM has no timeout/retries**: `get_llm()`
   (`app/services/llm.py:9`) sets only `streaming=True`. A hung provider stalls
   a stream indefinitely.
5. **Error handling masks failures**: `handle_grpc_errors`
   (`app/core/exceptions.py:31`) returns an empty response for unary errors
   instead of failing the RPC. The worker can mark an ingest `completed` with
   `count=0` even though AI Core errored.
6. **No gRPC limits/interceptors**: default 4 MiB max message; a 50-doc batch
   of 60k-char documents can approach that. No health service, reflection, auth,
   request IDs, or logging interceptor.
7. **Chat history uses a single global async connection**
   (`app/services/chat_history.py:15`), which is fragile under concurrency and
   never reconnects.
8. **Ingest is not idempotent at the vector level**: `aadd_documents` generates
   random IDs, so the same content ingested twice (different job/checksum path)
   duplicates rows.
9. **FastAPI/uvicorn/python-multipart are dependencies but no HTTP app exists**
   (`pyproject.toml`). Dead weight and a misleading README claim.
10. `Health` reaches into `engine._pool` (private API)
    (`app/grpc/server.py:265`).

---

## 4. Embedding dimensions (`AI-01`)

Config:

```
EMBED_DIM=2048
EMBED_MODEL=...
```

Startup sequence (`app/main.py`):

1. Read `EMBED_DIM`.
2. If `rag_vec` exists, read its actual dimension:
   ```sql
   SELECT atttypmod FROM pg_attribute
   WHERE attrelid = 'rag_vec'::regclass AND attname = 'embedding';
   ```
   or `SELECT vector_dims(embedding) FROM rag_vec LIMIT 1`.
3. If mismatch:
   - Fail fast with a clear error:
     `embedding dimension mismatch: table=2048 configured=1024; set EMBED_DIM or recreate the table`.
   - Do **not** silently truncate/pad.
4. On first boot, create the table with `EMBED_DIM`.

Index strategy (document the trade-off):

| Option | When | Notes |
|---|---|---|
| No vector index | v1, small data | Correct, simple; sequential scan |
| `vector(<=2000)` + HNSW | model dims ≤ 2000 | `USING hnsw (embedding vector_cosine_ops)` |
| `halfvec(2048)` + HNSW | dims 2001–4000 | pgvector ≥ 0.7; requires a `halfvec` column (custom table, not the library default) |
| Reduce model dims | provider supports `dimensions` | e.g. 1536/1024; best if supported |

At minimum add:
```sql
CREATE INDEX IF NOT EXISTS idx_rag_vec_session ON rag_vec (session_id);
CREATE INDEX IF NOT EXISTS idx_rag_vec_doc ON rag_vec (session_id, doc_id);
```

---

## 5. Versioned schema (`AI-02`)

- Add `server/ai-core/migrations/` with numbered SQL files and a
  `schema_migrations(version TEXT PRIMARY KEY, applied_at TIMESTAMPTZ)` table.
- A small runner (`python -m app.migrate`) applies pending files in a
  transaction; run it as a compose job before AI Core starts (like the worker's
  `migrate` service).
- Move `ensure_docs_table` / `ensure_chat_history_table` content into
  migrations:
  - `001_rag_vec.sql` — table + indexes (uses `EMBED_DIM` via a templated
    `vector(${EMBED_DIM})`; the runner substitutes).
  - `002_chat_history.sql` — table + `session_id` index.
- Keep a startup check that fails if migrations are pending.
- Document how to recreate the vector table when changing embedding models
  (new table + re-ingest; no in-place dimension change).

---

## 6. gRPC hardening (`AI-03`, `AI-07`)

Server (`serve_grpc`):

```python
server = aio.server(
    interceptors=[AuthInterceptor(), LoggingInterceptor(), RequestIDInterceptor()],
    options=[
        ("grpc.max_receive_message_length", 16 * 1024 * 1024),
        ("grpc.max_send_message_length", 16 * 1024 * 1024),
        ("grpc.keepalive_time_ms", 30_000),
        ("grpc.keepalive_timeout_ms", 10_000),
    ],
)
```

- Register `grpc_health_v1` with `SERVING`/`NOT_SERVING` from a DB check.
- Enable reflection only when `APP_ENV != production`.
- Auth: shared-secret metadata (`AI_CORE_SHARED_SECRET`, spec 01); reject with
  `UNAUTHENTICATED`.
- Logging: method, duration, status code, `request_id`, `session_id` (not
  content).
- Request ID: read `x-request-id` metadata or generate; bind to structlog.
- Timeouts: per-RPC deadlines from the worker; enforce a server-side max
  (e.g. 120s for ingest, 300s for chat streams).
- Worker client: same max message sizes + interceptors (`grpc/client/client.go`).

Error mapping:

| Condition | Code |
|---|---|
| missing/empty `session_id`, `documents`, `query` | `INVALID_ARGUMENT` |
| unknown session/doc | `NOT_FOUND` |
| provider/DB/vector unavailable | `UNAVAILABLE` |
| rate limit/quota | `RESOURCE_EXHAUSTED` |
| unexpected | `INTERNAL` |

Fix `handle_grpc_errors`:
- Unary: set code/details and **raise** (or `context.abort`) instead of
  returning an empty message. The worker must see an error.
- Streaming: set the code and stop; do not yield a fake terminal success.
- Never return `success=True` with `count=0` on failure.

---

## 7. LLM resilience (`AI-04`)

`get_llm()`:

```python
ChatOpenAI(
    base_url=..., api_key=..., model=...,
    streaming=True,
    timeout=settings.llm_timeout_sec,       # 60
    max_retries=settings.llm_max_retries,   # 2
    max_tokens=settings.llm_max_tokens,     # optional cap
)
```

- Retry only idempotent calls (chat/embeddings); never retry after tokens have
  been streamed to the client.
- On `429`, respect `Retry-After`; surface `RESOURCE_EXHAUSTED` after retries.
- Optional fallback model: `CHAT_MODEL_FALLBACK`; switch only before the first
  token.
- Token budget:
  - Count history + context; trim oldest history to
    `CHAT_HISTORY_MAX_MESSAGES` and `CHAT_MAX_INPUT_TOKENS`.
  - Summarize dropped turns only if needed (v2).
- Log provider errors with status/code, never the API key or full prompt.

---

## 8. Retrieval quality (`AI-05`)

- Config: `RAG_DEFAULT_K=4`, `RAG_MAX_K=20`, `RAG_MIN_SCORE=0`,
  `RAG_MAX_CONTEXT_CHARS=12000`.
- Optional MMR (`RAG_USE_MMR=false`) for diversity.
- Optional hybrid search: add a `tsvector` column + GIN index, combine BM25-ish
  rank with vector score. Out of v1; document.
- Reranking: optional provider-based reranker behind a flag.
- Deduplicate by `(doc_id, chunk_index)`; cap chunks per document (e.g. 3) to
  avoid one document monopolizing context.
- Include `page_title`/`chapter` in source metadata (already in JSON).
- Add a `min_score` filter only when configured; otherwise keep all top-k.

---

## 9. Ingest correctness (`AI-06`)

- **Deterministic IDs**: compute `id = uuid5(namespace=doc_id, name=f"{chunk_index}:{sha256(content)[:16]}")`
  and pass `ids=[...]` to `aadd_documents`.
- **Upsert semantics**: delete existing rows for the `doc_id` before inserting
  the new chunks (same transaction), or implement `ON CONFLICT (langchain_id)
  DO UPDATE`. This makes re-ingest replace, not duplicate.
- **Batch embeddings**: chunk the batch to `EMBED_BATCH_SIZE` (e.g. 64) to
  avoid provider limits; retry per batch.
- **Partial failure**: if some batches fail, return `success=false` with
  `count=<written>` and a clear error; the worker records a partial failure.
- **Validation**: reject empty content, non-UUID `doc_id`, and oversized
  metadata; enforce `source_type` regex (already).
- **Transaction**: vector writes for one document should be atomic where
  possible; avoid half-ingested docs.

---

## 10. Chat history (`AI-07`)

- Replace the single global `AsyncConnection` with a small async pool
  (`psycopg_pool.AsyncConnectionPool`) or the `PGEngine` pool; reconnect on
  failure.
- Add pagination to `GetChatHistory`:
  ```proto
  message ChatHistoryRequest { string session_id = 1; int32 limit = 2; int32 offset = 3; }
  ```
  Return newest-last or newest-first consistently; document it.
- Add `DeleteSessionData` (spec 04) which clears history.
- Cap message size; truncate very long messages for storage? Store full, but
  trim for the prompt.
- Ensure `role` mapping is consistent (`user`/`assistant`/`system`).

---

## 11. Dependencies & REST (`AI-08`)

- The browser talks to the worker; AI Core is gRPC-only.
- Remove `fastapi`, `uvicorn`, `python-multipart` from `pyproject.toml` unless
  a REST gateway is deliberately added (then add `/health` and `/metrics` only).
- Keep `grpcio-tools` in dev dependencies; generated code is committed.
- Pin versions; add `uv lock --check` to CI.

---

## 12. Tests

- Dimension mismatch fails startup with a clear message.
- Migration runner applies `001`/`002` on an empty DB and is idempotent.
- gRPC: missing auth → `UNAUTHENTICATED`; oversized message → `RESOURCE_EXHAUSTED`;
  health service returns `SERVING`.
- Unary ingest failure returns a gRPC error (not an empty success).
- LLM timeout/retry: mock provider; assert retries and final `UNAVAILABLE`.
- Deterministic IDs + re-ingest produces the same row count (no duplicates).
- Retrieval dedup/cap/min-score behavior.
- Chat history pagination and concurrent access.

## 13. Acceptance criteria

1. Changing `EMBED_MODEL`/`EMBED_DIM` either works or fails fast with an
   actionable message; no silent dimension mismatch.
2. Schema is versioned and applied by a migration job.
3. A provider hang times out; a transient error retries; the client sees a
   proper gRPC code.
4. Ingesting the same document twice does not duplicate vectors.
5. gRPC enforces auth, message limits, and exposes health.
6. No dead FastAPI dependency (or a real REST surface).
7. Python tests cover the above and run in CI.

## 14. Checklist

- [ ] `EMBED_DIM` config + startup verification
- [ ] Index strategy + `session_id`/`doc_id` indexes
- [ ] Versioned migrations + runner + compose job
- [ ] gRPC interceptors (auth/logging/request ID) + message limits
- [ ] `grpc_health_v1` + optional reflection
- [ ] Fix unary/stream error propagation
- [ ] LLM timeout/retries/fallback/token budget
- [ ] Retrieval config (k, score, context cap, MMR flag)
- [ ] Deterministic vector IDs + upsert + batch embeddings
- [ ] Chat history pool + pagination
- [ ] Remove unused deps (or add REST deliberately)
- [ ] Tests + CI gates
