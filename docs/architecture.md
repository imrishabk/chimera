# Architecture

Chimera is a three-process system around one Postgres database:

- **Client** — Astro app (currently a starter; UI planned in
  [`specs/03-client-app.md`](specs/03-client-app.md)).
- **Worker** — Go HTTP API, auth, sessions, ingest jobs, file extraction, URL
  fetching, and the public contract.
- **AI Core** — Python gRPC service for chunking, embeddings, vector search,
  chat, and history.
- **PostgreSQL + pgvector** — durable state for both services.

The browser never talks to AI Core. The worker is the only public entry point
and the only process that enforces user ownership.

```mermaid
flowchart TB
  subgraph Edge
    Browser[Browser]
    Client[Astro client :4321<br/>planned UI]
  end

  subgraph Backend["Private network"]
    Worker[Go worker :8000]
    AI[AI Core :50051]
    DB[(Postgres 17 + pgvector)]
  end

  Provider[OpenAI-compatible provider]

  Browser -->|HTTP /api| Worker
  Browser -->|HTTP| Client
  Client -->|nginx /api proxy| Worker
  Worker -->|pgx / SQL| DB
  Worker -->|gRPC + shared secret| AI
  AI -->|SQLAlchemy / psycopg| DB
  AI -->|HTTPS| Provider
```

## Components

| Component | Language | Owns | Does not own |
|---|---|---|---|
| `server/worker` | Go 1.26 | Users, sessions, tokens, ingest jobs, upload staging, URL fetch, extractors, HTTP validation, rate limits, CORS | Chunking, embeddings, vector search, chat history |
| `server/ai-core` | Python 3.11 | `rag_vec`, `chat_history`, chunking, embeddings, retrieval, LLM calls, conversation memory | User accounts, sessions, job records, HTTP auth |
| Postgres | SQL | All durable state | Business logic |
| `client` | Astro/TS | Rendering, token storage, SSE consumption | Authorization decisions |
| Provider | external | Chat completions and embeddings | Any Chimera state |

### Worker internals

```
cmd/worker            HTTP server, config, graceful shutdown
internal/routes       chi route table and prefixes
internal/middleware   auth, CORS, security headers, body caps, rate limits
internal/auth         typed request identity helpers
internal/handler      HTTP handlers and response envelopes
internal/service      auth, sessions, chat proxy, ingest jobs, RAG proxy
internal/repo         pgx repositories (users, sessions, jobs, tokens)
internal/ingest       extractors, cleaning, SSRF-safe URL fetch, pipeline
migrations            goose SQL migrations
```

### AI Core internals

```
app/main.py           startup validation, gRPC server, shutdown
app/migrate.py        versioned SQL migration runner (${EMBED_DIM})
app/grpc              AIService, health service, auth/request-id interceptors
app/services          chunker, vector_store, retrieval, llm, chat_history, db
app/schemas           document validation
app/core              settings, logging, error mapping
migrations            rag_vec + chat_history SQL
```

## Data ownership

| Data | Owner | Table / location | Key | Deletion |
|---|---|---|---|---|
| Users | Worker | `users` | `id` | Cascades to `sessions`, `ingest_jobs`, `user_sessions` |
| Session tokens | Worker | `user_sessions` | `id` | Logout; periodic expiry cleanup |
| Sessions | Worker | `sessions` | `id`, `user_id` | FK from jobs; cascade is planned for AI Core data |
| Ingest jobs | Worker | `ingest_jobs` | `id`, `session_id`, `user_id` | Cascades on session delete; per-job delete planned |
| Upload temp files | Worker | `$TMPDIR/chimera-upload-*` | path | Removed after the job; startup/retention cleanup planned |
| Vectors | AI Core | `rag_vec` | `langchain_id`, `session_id` (VARCHAR), `doc_id` | No FK; explicit delete RPC planned |
| Chat messages | AI Core | `chat_history` | `id`, `session_id` (UUID) | No FK; explicit delete RPC planned |

> [!WARNING]
> `rag_vec` and `chat_history` have **no foreign key** to `sessions`. Until the
> lifecycle work in [`specs/04-data-lifecycle.md`](specs/04-data-lifecycle.md)
> lands, deleting a session row orphans vectors and messages. The target design
> deletes AI Core data first, then the worker row, and returns `503` if AI Core
> is unavailable so the operation can be retried.

## Request flows

### Authentication

1. `POST /auth/register` validates username/email/password and stores a bcrypt
   hash.
2. `POST /auth/login` verifies the password and issues an opaque token
   (`USER_SESSION_TOKEN_BYTES` of entropy, base64-encoded) stored in
   `user_sessions`.
3. Protected routes pass through `AuthMiddlewareValidated`, which validates the
   token, loads the session row, and puts `*model.UserSession` in the request
   context.
4. Handlers call `currentUserID(r)` (worker) and never read `X-User-Id` or body
   `user_id`.
5. `POST /auth/refresh` rotates the token; the old value stops working.

The worker sends `authorization: Bearer <AI_CORE_SHARED_SECRET>` on worker → AI
Core calls. AI Core's `AuthInterceptor` rejects calls with a missing or wrong
secret when one is configured; an empty secret disables auth for development.
Health and reflection methods are exempt so probes work.

### Chat (target, spec 02)

```mermaid
sequenceDiagram
  autonumber
  participant C as Client
  participant W as Worker
  participant D as Postgres
  participant A as AI Core
  participant V as pgvector
  participant L as LLM

  C->>W: POST /api/chat/stream {session_id, input, rag?}
  W->>W: validate token + body
  W->>D: SELECT session WHERE id=? AND user_id=?
  alt not owned
    W-->>C: 404 session not found
  else owned
    W->>A: ChatStream(session_id, messages, use_rag)
    A->>A: persist user message
    opt use_rag
      A->>V: similarity search (session filter, k)
      V-->>A: chunks + scores
      A->>A: build system prompt with [Source N]
    end
    A->>L: stream completion
    A-->>W: first frame (sources, empty text)
    W-->>C: event: meta {sources}
    loop tokens
      L-->>A: token
      A-->>W: ChatResponse chunk
      W-->>C: data {token, content, done:false}
    end
    A->>A: persist assistant reply
    A-->>W: final frame
    W-->>C: event: done
  end
```

**Current:** the worker forwards history and tokens, but AI Core `Chat`/
`ChatStream` do not retrieve and the proto has no `use_rag`/`sources` fields.
Only `POST /query` performs retrieval. There is no `meta` event yet.

### Ingestion (current)

```mermaid
sequenceDiagram
  autonumber
  participant C as Client
  participant W as Worker
  participant T as Temp disk
  participant G as ingest pipeline
  participant A as AI Core
  participant V as pgvector

  C->>W: POST /api/ingestion/upload (multipart)
  W->>W: auth + session ownership
  W->>T: stream parts (size-capped, SHA-256)
  W->>W: sniff MIME, dedup by (session_id, checksum)
  W->>W: insert ingest_jobs row (pending)
  W-->>C: 202 {job_id, status: pending}

  par background job
    W->>G: extract -> Markdown -> clean -> split
    G-->>W: []Document
    W->>A: IngestDocuments (batches of 50)
    A->>A: chunk (CHUNK_SIZE/OVERLAP)
    A->>V: embed + upsert
    V-->>A: ids
    A-->>W: count
    W->>W: job completed (doc_count) or failed (error)
  end

  loop polling
    C->>W: GET /api/ingestion/{jobId}
    W-->>C: {status, doc_count, error}
  end
```

Notes:

- Uploads, URLs, and JSON push all converge on the same RAG RPC.
- The pipeline normalizes everything to Markdown and only sends proto-enum
  `source_type` values (`url|pdf|text|markdown|api`).
- `POST /ingestion/fetch` is disabled unless `ALLOW_URL_FETCH=true`; the fetch
  client blocks private/loopback/link-local/multicast targets at resolve and
  dial time, caps redirects at 3, and enforces timeout/size limits.
- Identical content for the same session returns the existing completed job
  instead of re-embedding.

### Deletion (planned, spec 04)

```mermaid
sequenceDiagram
  autonumber
  participant C as Client
  participant W as Worker
  participant D as Postgres
  participant A as AI Core

  C->>W: DELETE /api/session/{sessionId}
  W->>D: assert session owner
  alt not owned
    W-->>C: 404
  else owned
    W->>A: DeleteSessionData(session_id)
    alt AI Core unavailable
      A-->>W: error
      W-->>C: 503 (session kept; retry is safe)
    else success
      A-->>W: {vectors_deleted, messages_deleted}
      W->>D: DELETE sessions WHERE id=? (cascades ingest_jobs)
      W-->>C: 204
    end
  end
```

The same pattern applies to:

- `DELETE /ingestion/{jobId}` — delete vectors for the job's `doc_ids`, then the
  job row.
- `DELETE /auth/{userId}` — delete data for every owned session, then the user
  row (cascades sessions, jobs, tokens).

All delete RPCs are idempotent: deleting missing data succeeds with zero
counts.

## Failure modes

| Failure | Current behavior | Target behavior |
|---|---|---|
| AI Core down | Worker starts but chat/ingest/query fail; ingestion may return 503 | `/ready` reports not ready; deletes keep data and return 503 |
| Provider/LLM error | gRPC error surfaces to the client | Retry/fallback with a terminal SSE `error`; partial replies persisted |
| Vector store error during chat | Chat does not retrieve, so unaffected | Degrade to plain answer with `warning`, not a failed turn |
| Embedding dimension mismatch | Ingest fails at insert time | Startup/config validation and clearer error (`EMBED_DIM`) |
| Ingest worker crash | Job can remain `processing` | Startup marks stale jobs failed; graceful drain |
| Duplicate upload | `(session_id, checksum)` dedup returns the existing job | Same, plus optional `Idempotency-Key` replay |
| Session deleted before vectors | Orphaned vectors/messages (no FK) | Cascade via AI Core delete RPC before row deletion |

## Design boundaries

- **No browser → AI Core traffic.** AI Core stays on the private network.
- **No vector-store knowledge in the worker.** The worker proxies retrieval
  requests; AI Core owns embeddings and search.
- **No user identity in request bodies or custom headers.** The token is the
  only identity source.
- **No cross-session retrieval.** Every vector query is filtered by
  `session_id`, and ownership is checked before the call.
- **Generated protobuf is committed.** `proto/ai_core/v1/ai_core.proto` is the
  contract; AI Core's Docker build regenerates Python stubs from it.

## Related documents

- [API contract](openapi.yaml)
- [Roadmap](roadmap.md)
- [Development](development.md)
- [Security](security.md)
- [Ingestion pipeline](ingestion-pipeline-spec.md)
