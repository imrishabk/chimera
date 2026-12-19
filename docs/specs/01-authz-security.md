# Spec 01 — Authorization & Security Hardening

**Priority:** P0 (blocks safe multi-user use)
**Backlog IDs:** `SEC-01` … `SEC-05`
**Depends on:** nothing
**Blocks:** `03-client-app`, `04-data-lifecycle`

---

## 1. Goal

Make every authenticated request operate strictly on resources owned by the
authenticated user, remove spoofable identity inputs, and close the obvious
abuse paths (brute force, oversized bodies, permissive CORS, unauthenticated
gRPC).

## 2. Non-goals

- OAuth/SSO, MFA, password reset email flows (separate spec).
- Multi-tenant organizations/roles (single-user ownership only for now).
- Full mTLS rollout (shared-secret metadata is enough for v1).

---

## 3. Current state (the problem)

1. `server/worker/internal/middleware/auth.go:44` validates the token, then
   discards the returned `*model.UserSession`. It only copies the raw token into
   `X-User-Token`. No handler knows who the caller is.
2. `server/worker/internal/handler/ingest.go:90` `extractUserID` trusts the
   client-supplied `X-User-Id` header. CORS even allowlists it
   (`server/worker/internal/middleware/cors.go:103`). Any client can attribute
   jobs to another user.
3. Handlers trust path/body identifiers without ownership checks:
   - `GET /session/list/{userId}` — `session.go:54`
   - `GET /session/{sessionId}` — `session.go:72`
   - `GET /chat?session_id=` — `chat.go:47`
   - `POST /chat`, `POST /chat/stream` — `chat.go:28`, `chat.go:63`
   - `POST /ingestion/*`, `GET /ingestion/{jobId}`, `GET /ingestion/list/{sessionId}`
   - `POST /query` — `query.go:24`
   - `PUT /auth/{userId}` — `auth.go:66`
4. No rate limiting, no global body cap, no security headers.
5. `server/worker/internal/middleware/auth.go:52` logs a token prefix.
6. AI Core gRPC listens on `[::]:50051` with no application auth
   (`server/ai-core/app/grpc/server.py:336`).

**Impact:** authenticated user A can read user B's chat history, poison B's
knowledge base, query B's private documents, and read B's job metadata.

---

## 4. Design

### 4.1 Identity in context (`SEC-01`)

Add a typed context key and helpers in a small `internal/auth` package (or in
`middleware`):

```go
// server/worker/internal/auth/context.go
type ctxKey struct{}

func WithSession(ctx context.Context, s *model.UserSession) context.Context
func FromContext(ctx context.Context) (*model.UserSession, bool)
func MustUserID(ctx context.Context) (uuid.UUID, bool)
```

Middleware after successful validation:

```go
ses, err := validator.ValidateToken(r.Context(), token)
if err != nil { /* 401 */ }
ctx := auth.WithSession(r.Context(), ses)
next.ServeHTTP(w, r.WithContext(ctx))
```

Rules:
- Delete `extractUserID`'s header/context-string paths. It must read only
  `auth.FromContext`.
- Remove `X-User-Id` from `Access-Control-Allow-Headers`.
- Never accept `user_id` from a request body for ownership. For
  `POST /session`, ignore body `user_id` (or reject if it differs) and use the
  context user.

### 4.2 Ownership enforcement (`SEC-02`)

Add a single helper on the service layer, e.g.:

```go
func (s *chatService) assertSessionOwner(ctx context.Context, userID, sessionID uuid.UUID) error
```

Behavior:
- Load `sessions` row by `id`.
- If not found **or** `session.UserID != userID`, return `ErrSessionNotFound`
  (404, not 403, to avoid resource enumeration).
- Cache the result per request if needed (not required for v1).

Apply to:

| Route | Rule |
|---|---|
| `POST /session` | user = context; body `user_id` ignored |
| `GET /session/list/{userId}` | `userId` must equal context user (or add `/session/list` and deprecate path form) |
| `GET /session/{sessionId}` | owner |
| `POST /chat`, `POST /chat/stream` | session owner |
| `GET /chat?session_id=` | session owner |
| `POST /ingestion/` | session owner |
| `POST /ingestion/upload` | session owner |
| `POST /ingestion/fetch` | session owner |
| `GET /ingestion/{jobId}` | `job.UserID == context user` |
| `GET /ingestion/list/{sessionId}` | session owner |
| `POST /query` | session owner |
| `PUT /auth/{userId}` | `userId == context user` |

Preferred route cleanup:
- Add `GET /session/list` (no path param) and keep `/session/list/{userId}`
  as a 410/redirect for one release.
- Add `GET /chat?session_id=` as the canonical list form (already supported).

### 4.3 Rate limits, body caps, headers, CORS (`SEC-03`)

- **Global body cap:** wrap JSON routes with `http.MaxBytesReader`
  (1 MiB default). Multipart uploads keep their per-file caps
  (`MAX_UPLOAD_MB_PER_FILE` etc.).
- **Rate limits** (`golang.org/x/time/rate`, in-memory per instance):
  - `POST /auth/login`, `/auth/register`, `/auth/refresh`: 5/min per IP +
    10/min per username, burst 5.
  - `POST /chat`, `/chat/stream`: 30/min per user.
  - `POST /ingestion/upload`, `/ingestion/fetch`: 10/min per user.
  - Return `429` with `Retry-After`.
  - Document that multi-instance needs Redis later.
- **Security headers** on all responses:
  `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`,
  `Referrer-Policy: no-referrer`, `Permissions-Policy` minimal.
- **CORS:** production must set `CORS_ALLOWED_ORIGINS`; the private-LAN
  convenience in `originAllowed` should be gated behind `APP_ENV != production`.
  Never allow `*` together with credentials.
- **Request size/timeouts:** server `ReadHeaderTimeout`, `ReadTimeout`,
  `WriteTimeout` (streaming needs care — use `http.ResponseController` or a
  long write timeout for `/chat/stream`).

### 4.4 Token lifecycle (`SEC-04`)

- Stop logging token prefixes (`auth.go:52`); log `user_id` + `request_id`.
- Add `DELETE`-style logout already exists; keep idempotent.
- Refresh currently invalidates the old token and issues a new one
  (`service/auth.go:99`). Document that clients must replace the token.
- Add a periodic cleanup of expired `user_sessions` rows (SQL `DELETE WHERE
  expires_at < now() - interval '7 days'`), run at startup + every hour.
- Consider hashing tokens at rest. If done: store `sha256(token)` and look up by
  hash; migration required. (Recommended, but can be a follow-up.)
- Login errors must be identical for unknown user vs wrong password (already
  `"invalid Username or Password"`).

### 4.5 Worker → AI Core auth (`SEC-05`)

- Add a shared secret `AI_CORE_SHARED_SECRET`.
- Go gRPC client attaches `authorization: Bearer <secret>` metadata on every
  call (`server/worker/internal/grpc/client/client.go`).
- Python async interceptor rejects missing/invalid metadata with
  `UNAUTHENTICATED` (`server/ai-core/app/grpc/server.py`, `serve_grpc`).
- Bind AI Core to a private interface/network in compose; do not publish
  `50051` publicly.
- Health checks may be exempt or use the same secret.

---

## 5. API changes

| Change | Detail |
|---|---|
| `GET /session/list` | New canonical form; returns context user's sessions |
| `GET /session/list/{userId}` | Deprecated; 403/410 unless `userId == context user` |
| `POST /session` | Body `user_id` no longer required/trusted |
| `PUT /auth/{userId}` | 403 unless `userId == context user` |
| All protected routes | 401 on missing/invalid token; 404 on non-owned resource |
| `429` | New error for rate limits, includes `Retry-After` |

Error envelope stays `{"success":false,"error":["..."]}`.

---

## 6. Data / migrations

- No schema change required for ownership (sessions already have `user_id`,
  ingest jobs already have `user_id`).
- Optional: add `user_sessions.last_used_at` for audit.
- Optional (token hashing): `ALTER TABLE user_sessions ADD COLUMN token_hash TEXT`.
  If adopted, backfill and drop `token`.

---

## 7. Tests (must add)

- `middleware`: valid token puts session in context; invalid/expired → 401;
  token prefix is not logged.
- `handler`: spoofed `X-User-Id` is ignored; body `user_id` is ignored.
- Ownership matrix (table-driven): for each route, user A vs resource owned by
  B → 404; owner → 200/202.
- Rate limiter: N+1 request → 429 with `Retry-After`.
- CORS: disallowed origin gets no ACAO header; preflight allowed origin → 204.
- gRPC: missing shared secret → `UNAUTHENTICATED`; valid → OK.

## 8. Acceptance criteria

1. Two users cannot read each other's sessions, chat history, jobs, or query
   each other's vectors — proven by tests.
2. `X-User-Id` has no effect anywhere.
3. Login/register/refresh are rate-limited; large JSON bodies are rejected 413.
4. Production CORS only allows configured origins.
5. Logs never contain tokens or file contents.
6. AI Core rejects unauthenticated gRPC calls.
7. `go vet ./...` and `go test -race ./...` pass.

## 9. Checklist

- [ ] `internal/auth` context helpers + middleware wiring
- [ ] Remove `X-User-Id` trust and CORS header
- [ ] Service-level `assertSessionOwner` + all route call sites
- [ ] Canonical `/session/list`; deprecate path form
- [ ] Rate limiter middleware + per-route config
- [ ] Global JSON body cap + server timeouts
- [ ] Security headers + production CORS gate
- [ ] Token log removal + expired-session cleanup
- [ ] Optional token hashing migration
- [ ] gRPC shared-secret interceptor (Go + Python)
- [ ] Ownership/spoofing/rate-limit/CORS/gRPC tests
- [ ] README security section + `.env.example` additions
