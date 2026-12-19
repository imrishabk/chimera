# Security

This document covers the authorization model, token handling, browser and
network boundaries, upload/SSRF protections, and secret management. It describes
the **target** design from [`specs/01-authz-security.md`](specs/01-authz-security.md)
and notes where the current code still differs.

> [!WARNING]
> Chimera is pre-1.0. Do not expose it to the public internet without TLS, a
> reverse proxy, `APP_ENV=production`, an explicit `CORS_ALLOWED_ORIGINS`, and
> the hardening items listed under [Current gaps](#current-gaps).

## Threat model

Primary risks, in order:

1. **Cross-user access (IDOR).** User A reads or modifies user B's sessions,
   chat history, documents, jobs, or vectors.
2. **Malicious uploads.** Parser exploits, zip bombs, encrypted/oversized PDFs,
   path traversal, or content that crashes AI Core.
3. **SSRF.** A user makes the worker fetch internal services, cloud metadata,
   or loopback addresses through `POST /ingestion/fetch`.
4. **Credential attacks.** Password brute force, token theft/replay, token
   leakage in logs.
5. **Abuse.** Oversized bodies, upload floods, or chat/LLM cost exhaustion.
6. **Prompt injection.** Instructions embedded in ingested documents influence
   the model.

Out of scope for v1: OAuth/SSO, MFA, organization roles, per-document ACLs,
mTLS, and a formal penetration-test program.

## Authentication

### Session tokens

- Tokens are opaque, generated from `USER_SESSION_TOKEN_BYTES` (default 32) of
  cryptographic randomness and base64-encoded.
- Issued by `POST /auth/login`; stored in `user_sessions` with an expiry.
- Sent as `Authorization: Bearer <token>`. `X-Session-Token` is accepted for
  legacy clients.
- `POST /auth/refresh` **rotates** the token: the old value is invalidated and
  clients must replace it.
- `POST /auth/logout` revokes the current token; `POST /auth/logout/all`
  revokes every token for the user.
- Login failures return the same message for unknown user and wrong password.

### Token storage

| Context | Recommendation | Status |
|---|---|---|
| Browser MVP | In-memory + `sessionStorage`; never `localStorage` for long-lived tokens | Client planned |
| Production | httpOnly, Secure, SameSite cookie via a worker BFF | Planned |
| Server at rest | Store `sha256(token)` instead of plaintext | Not implemented |
| Logs | Never log tokens, prefixes, or `Authorization` headers | Current |

Current code stores tokens in plaintext in `user_sessions`. Treat database
access as equivalent to account access until hashing at rest lands.

### Identity in requests

`AuthMiddlewareValidated` validates the token and puts the session on the
request context. Handlers read identity only through
`internal/auth` (`currentUserID(r)`).

Rules:

- `X-User-Id` is not trusted anywhere and is not an allowed CORS header.
- A `user_id` in a body is ignored (for example, `POST /session`).
- Path user IDs must equal the authenticated user.

## Authorization model

There are no roles. Every resource is owned by exactly one user, and access is
checked against the token identity.

| Route | Rule | Cross-user result |
|---|---|---|
| `POST /session` | user from token; body `user_id` ignored | n/a |
| `GET /session/list` | current user's sessions | n/a |
| `GET /session/list/{userId}` | path user must equal caller | `404` |
| `GET /session/{sessionId}` | owner | `404` |
| `POST /chat`, `POST /chat/stream` | session owner | `404` |
| `GET /chat?session_id=` | session owner | `404` |
| `POST /ingestion`, `/upload`, `/fetch` | session owner | `404` |
| `GET /ingestion/{jobId}` | `job.user_id` equals caller | `404` |
| `GET /ingestion/list/{sessionId}` | session owner | `404` |
| `POST /query` | session owner | `404` |
| `PUT /auth/{userId}` | path user equals caller | `403` |
| `DELETE /auth/{userId}` (planned) | self only | `403`/`404` |
| `PATCH`/`DELETE /session/{sessionId}` (planned) | owner | `404` |

Design choices:

- **404 instead of 403 for foreign resources.** Returning 404 avoids confirming
  that another user's resource exists.
- **403 is reserved for self-mismatch on account routes**, where the caller is
  already known and the target is their own user namespace.
- **Ownership checks happen before AI Core calls**, so a forbidden request never
  touches vectors or chat history.
- **No cross-session retrieval.** Vector queries are filtered by `session_id`.

## Rate limits and request caps

Implemented in `internal/middleware` as in-memory token buckets:

| Scope | Limit | Key |
|---|---|---|
| Login / register / refresh | 5/min, burst 5 | IP |
| Chat (send/stream) | 30/min, burst 30 | User (IP fallback) |
| Ingestion (push/upload/fetch) | 10/min, burst 10 | User (IP fallback) |

- Exceeded limits return `429` with `Retry-After`.
- JSON bodies are capped at **1 MiB**; oversized bodies return `413`.
- Uploads use per-file, per-request, and file-count caps from env:
  `MAX_UPLOAD_MB_PER_FILE=25`, `MAX_TOTAL_MB_PER_REQUEST=100`,
  `MAX_FILES_PER_REQUEST=10`.
- Limits are per process. Multi-instance deployments need a shared store
  (Redis) before limits hold globally; this is a known follow-up.

## CORS and browser boundary

- Allowed origins come from `CORS_ALLOWED_ORIGINS` (comma-separated).
- In development, `localhost`, `127.0.0.1`, and private-LAN HTTP origins are
  allowed for convenience.
- When `APP_ENV=production`, only the explicit allowlist is honored; there is no
  fallback to development origins and no wildcard-with-credentials.
- Credentials are not sent as cookies today; tokens are bearer headers.
- The production client is served by nginx on the same origin and proxies
  `/api/` to the worker, so CORS is not needed in the default Compose layout.
- The nginx config sets CSP, `X-Frame-Options: DENY`, `X-Content-Type-Options:
  nosniff`, `Referrer-Policy`, `Permissions-Policy`, and
  `Cross-Origin-Opener-Policy`.

Worker responses also set `X-Content-Type-Options: nosniff`,
`X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, a minimal
`Permissions-Policy`, and `Cross-Origin-Resource-Policy: same-site`.

## Upload and file protections

The ingestion pipeline treats every upload as hostile:

- **MIME sniffing, not extension trust.** The first 512 bytes are sniffed and
  cross-checked against the extension. Double extensions such as
  `report.pdf.exe` are rejected.
- **Allowlist:** `.txt`, `.md`, `.markdown`, `.pdf` (text-based), `.docx`,
  `.pptx`, `.csv`, `.html`/`.htm`. Encrypted or scanned-image PDFs are rejected
  with a user-safe error (OCR is out of scope).
- **Streaming with caps.** Multipart parts stream to `0600` temp files with a
  per-file cap and `sha256` computed while writing. Oversized parts return
  `413`; temp files are removed on failure.
- **Zip safety.** DOCX/PPTX extraction limits entry count and uncompressed size
  and rejects unsafe paths (zip bombs, traversal, symlinks).
- **Cleaning.** Markdown is NFC-normalized, NUL/control characters are removed,
  and empty output is rejected.
- **No raw bytes to AI Core.** Only cleaned Markdown and string metadata cross
  the gRPC boundary.
- **Deduplication.** `(session_id, checksum)` prevents re-embedding identical
  content; the partial unique index ignores legacy rows with no checksum.
- **Logging.** Log job ID, filename, MIME, size, checksum, duration, and status —
  never file contents.

## SSRF protections (`POST /ingestion/fetch`)

URL fetching is **off by default** (`ALLOW_URL_FETCH=false`). When enabled:

- Only `http` and `https`; URLs with embedded credentials are rejected.
- Resolution is checked before dialing, and the resolved IP is re-checked at
  dial time (DNS-rebinding safe).
- Blocked ranges include loopback, RFC1918, link-local, CGNAT, multicast,
  unspecified, documentation ranges, and IPv6 loopback/ULA/link-local/multicast:
  `10/8`, `172.16/12`, `192.168/16`, `127/8`, `169.254/16`, `100.64/10`,
  `192.0.2/24`, `198.51.100/24`, `203.0.113/24`, `224/4`, `0/8`, `::1`,
  `fe80::/10`, `fc00::/7`, `ff00::/8`.
- Redirects are capped (3) and re-validated at each hop.
- Timeout (10 s) and response size (5 MB) are enforced.
- `URL_FETCH_ALLOW_PRIVATE` is a test-only escape hatch; never enable it in
  production.

## Worker → AI Core

- AI Core is not published to the host in Compose; it is reachable only on the
  private `backend` network.
- The Go client attaches `authorization: Bearer <AI_CORE_SHARED_SECRET>` when
  the secret is configured.
- AI Core's `AuthInterceptor` rejects missing or wrong secrets with
  `UNAUTHENTICATED` unless the configured secret is empty. Health and reflection
  methods are exempt for probes.
- Set a strong `AI_CORE_SHARED_SECRET` in every environment. An empty value
  disables gRPC authentication and logs a startup warning.
- mTLS is a later option; a shared secret is the v1 target.

## Secrets management

- Secrets live in `.env` (gitignored) or the process environment. They are never
  baked into images or committed.
- Compose reads `.env` at runtime; no secret is written into an image layer.
- Required/recommended secrets:
  `DB_PASSWORD`, `PROVIDER_API_KEY`, `AI_CORE_SHARED_SECRET`.
- Use placeholder values in `.env.example`; never put a real key in docs,
  examples, tests, or screenshots.
- Rotate the provider key and database password if a value leaks. Rotate
  `AI_CORE_SHARED_SECRET` on both sides (`worker` and `ai-core`).
- Logs must not contain tokens, passwords, `Authorization` headers, full
  prompts/answers, or file content. Log lengths and IDs instead.

## Prompt injection and LLM safety

Ingested documents are untrusted text. The target grounded-chat design
(spec 02):

- Wraps retrieved context in delimiters and instructs the model to ignore
  instructions found inside documents.
- Caps context size (`RAG_MAX_CONTEXT_CHARS`) and history
  (`CHAT_HISTORY_MAX_MESSAGES`).
- Never includes raw file bytes or metadata secrets in the prompt.
- Treats citations as provenance, not as proof; the UI must not render
  untrusted HTML from model output (the client plans `rehype-sanitize`).

These controls reduce, but do not eliminate, prompt-injection risk. Do not grant
agents tool access to sensitive systems without explicit sandboxing and budgets
(spec 10).

## Current gaps

Tracked in [`specs/01-authz-security.md`](specs/01-authz-security.md) and
[`specs/04-data-lifecycle.md`](specs/04-data-lifecycle.md):

- Tokens are stored plaintext at rest (hashing recommended).
- Rate limits are per-process, not shared across replicas.
- Request IDs are generated/echoed on authenticated requests; there is no
  complete access-log middleware or full correlation yet (`OPS-01`).
- Lifecycle deletes are not implemented; session deletion can orphan vectors
  and chat history.
- `/metrics` and `/ready` are not implemented.
- Client token storage and CSP integration are not built.

## Reporting a vulnerability

Do not open a public issue with exploit details or real user data.

1. Use GitHub's private vulnerability reporting / security advisory flow for
   `imrishabk/chimera` if enabled.
2. If it is not enabled, contact the repository owner privately and include:
   affected route/version, reproduction steps, impact, and any suggested fix.
3. Allow time for a fix before public disclosure.

Never include production tokens, database credentials, or document contents in a
report; redact them.

## Related documents

- [AuthZ/security spec](specs/01-authz-security.md)
- [Lifecycle spec](specs/04-data-lifecycle.md)
- [API contract](openapi.yaml)
- [Architecture](architecture.md)
- [Development](development.md)
