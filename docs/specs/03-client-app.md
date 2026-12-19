# Spec 03 — Client Application

**Priority:** P1 (core deliverable)
**Backlog IDs:** `UI-01` … `UI-07`
**Depends on:** `01-authz-security`, `02-grounded-chat`, `07-api-contract`
**Blocks:** `04-data-lifecycle` UI actions, `10-agents-automation` UI

---

## 1. Goal

Turn the Astro starter in `client/` into the actual product: a research desk
where a person signs in, creates sessions, ingests documents, chats with those
documents (streaming, with citations), inspects ingestion jobs, and asks one-off
RAG questions.

## 2. Non-goals

- Agent/workflow builder (spec `10`).
- Admin console, billing, teams.
- SSR/SEO pages; the app is authenticated and client-rendered.
- Native mobile app.

---

## 3. Current state

`client/` is the unmodified Astro "Basics" starter:

- `client/src/pages/index.astro` renders `Welcome.astro`.
- `client/src/components/Welcome.astro` is Astro marketing boilerplate.
- `client/package.json` has only `astro`; no React, no test runner.
- No API client, auth, routing, state, or design system.

The backend already exposes everything needed except `GET /api/auth/me` and
lifecycle routes; see `07-api-contract` and `04-data-lifecycle`.

---

## 4. Stack

| Concern | Choice |
|---|---|
| Framework | Astro 7, static output |
| Interactivity | React 19 islands via `@astrojs/react` |
| Language | TypeScript strict |
| Styling | CSS custom properties + scoped/global CSS (no UI kit) |
| Markdown | `react-markdown` + `remark-gfm` + `rehype-sanitize` (no raw HTML) |
| Validation | `zod` for API payloads at the boundary |
| Unit/component | `vitest` + `@testing-library/react` + `msw` |
| E2E | `@playwright/test` |
| Lint/format | `eslint` + `prettier` (or Biome) |
| Package manager | `bun` (already used) |

Do **not** add a component library; the visual identity is bespoke (below).

---

## 5. Design direction

Subject: a **research desk for a hybrid mind** — documents on the left, reading
in the middle, evidence on the right. The design should feel like a working
archive, not a SaaS dashboard.

### 5.1 Tokens

```
--paper        #F5F2E9   /* warm paper, not cream */
--paper-2      #ECE7DA
--ink          #171614
--ink-2        #4A463D
--rule         #D6CFBF
--oxblood      #6E2B2B   /* primary action / citations */
--moss         #3F5A4A   /* success */
--signal       #B7791F   /* warning / pending */
--danger       #8C2F2F
--focus        #2F6F8F
```

Dark "night reading" variant: `--paper #14130F`, `--paper-2 #1D1B16`,
`--ink #EDE8DB`, `--rule #343026`, accents desaturated ~10%.

### 5.2 Type

- UI/display: **Bricolage Grotesque** (distinct, slightly editorial).
- Reading (answers, documents): **Source Serif 4**, 18–20px, line-height 1.65,
  max 68ch.
- IDs, scores, job metadata: **JetBrains Mono**, 12–13px.

Type scale (rem): 0.75 / 0.875 / 1 / 1.125 / 1.375 / 1.75 / 2.25 / 3.
Weights: 400 body, 500 UI, 600 display. No all-caps labels; no numbered
markers unless the content is a real sequence.

### 5.3 Layout

Three-column research desk on ≥1200px:

```
┌────────────┬──────────────────────────────┬──────────────────┐
│ sessions   │  conversation / document     │  sources         │
│ + docs     │  (max 68ch, generous leading)│  (evidence)      │
│ 260px      │  flexible                    │  320px           │
└────────────┴──────────────────────────────┴──────────────────┘
```

- Left rail: sessions, new session, document filter, upload shortcut.
- Center: messages; composer pinned to the bottom with a visible streaming
  caret.
- Right: retrieved sources for the selected answer; citation chips `[1]` in the
  text scroll/highlight the matching source.
- <1200px: right panel becomes a bottom sheet; <800px: left rail becomes a
  drawer.
- Dashboard uses a **ledger table**, not cards: hairline rules, aligned
  columns, status as a small text label with a dot.
- Corners: 2px on inputs/buttons; no pill shapes. No drop shadows except the
  mobile drawer.

### 5.4 Motion

- One orchestrated page-load reveal: rail fades/slides 8px, center content
  follows 60ms later.
- Streaming caret blink; token text appears without per-token animation.
- No hover-lift on cards; hover is a rule/underline change.
- Respect `prefers-reduced-motion`.

### 5.5 Copy

Plain, active, sentence case. Examples:
- Empty chat: "Ask about the documents in this session." CTA: "Upload documents".
- No sessions: "Start a session to keep sources and answers together."
- Ingestion empty: "Nothing ingested yet. Drop a file to begin."
- Errors state what happened and the next action: "Upload failed: file is
  larger than 25 MB. Choose a smaller file."

---

## 6. Routes

| Route | Purpose | Guard |
|---|---|---|
| `/` | Redirect to `/chat` or `/login` | — |
| `/login` | Sign in | public (redirect if authed) |
| `/register` | Create account | public |
| `/chat` | New/empty session picker | auth |
| `/chat?session=<id>` | Conversation | auth + owner |
| `/dashboard` | Ingestion overview for selected session | auth |
| `/query` | One-off RAG Q&A | auth |
| `/settings` | Profile, logout, logout all | auth |

Astro pages render a shell; React islands handle auth state and data. A
`<RequireAuth>` wrapper redirects to `/login?next=...` when no token.

Use the query parameter form (`/chat?session=<id>`) rather than a dynamic
`/chat/[sessionId]` route: Astro is built with `output: 'static'`, and a
dynamic route cannot be statically generated for unknown session IDs. The
query form keeps deep links working and the nginx config simple (spec 06).

---

## 7. Client architecture

```
client/src/
  lib/
    api.ts            // fetch wrapper, envelope parsing, 401 handling
    stream.ts         // SSE-over-fetch parser + AbortController
    auth.ts           // token storage, login/register/refresh/logout
    schemas.ts        // zod schemas for API payloads
    format.ts         // dates, bytes, durations
  components/
    auth/LoginForm.tsx, RegisterForm.tsx, RequireAuth.tsx
    layout/AppShell.astro, Rail.tsx, TopBar.tsx
    chat/SessionList.tsx, MessageList.tsx, Message.tsx, Composer.tsx,
         CitationChip.tsx, SourcesPanel.tsx, StreamingCaret.tsx
    ingest/UploadDropzone.tsx, UrlFetchForm.tsx, JobTable.tsx, JobStatus.tsx
    query/QueryPanel.tsx, SourceList.tsx
    ui/Button.tsx, Field.tsx, Dialog.tsx, Toast.tsx, EmptyState.tsx
  hooks/
    useSessions.ts, useChatHistory.ts, useChatStream.ts, useIngestionJobs.ts
  styles/
    tokens.css, base.css, prose.css
```

### 7.1 API client (`lib/api.ts`)

```ts
const BASE = import.meta.env.PUBLIC_API_BASE_URL ?? "http://localhost:8000/api";

type APIResponse<T> = { success: true; data: T };
type APIError = { success: false; error: string[] };

async function request<T>(path: string, init?: RequestInit): Promise<T>
```

- Attach `Authorization: Bearer <token>` when present.
- Parse the `{success,data}` / `{success,error}` envelope.
- On `401`: clear auth, redirect to `/login?next=<current>`.
- On network error: throw a typed `ApiError` with a user-safe message.
- Never log request bodies containing passwords or file content.

### 7.2 SSE over fetch (`lib/stream.ts`)

`EventSource` cannot send an `Authorization` header, so use `fetch` +
`ReadableStream`:

```ts
async function streamChat(body, handlers, signal): Promise<void>
```

- Decode UTF-8, split frames on `\n\n`, parse `event:` and `data:`.
- Dispatch: `meta` → `onMeta(sources)`, default → `onToken`, `done` →
  `onDone`, `error` → `onError`, `warning` → `onWarning`.
- Batch token state updates with `requestAnimationFrame` (or 30ms) so React
  does not re-render per character.
- `AbortController` powers the Stop button; aborting is not an error state.

### 7.3 Auth (`lib/auth.ts`)

- `login(username,password)` → `POST /auth/login` → `{token}`.
- Store token in memory + `sessionStorage` (MVP). Do not put it in a URL.
- `logout()` → `POST /auth/logout`; `logoutAll()` → `/auth/logout/all`.
- `refresh()` → `POST /auth/refresh` (old token is invalidated; replace it).
- `me()` → `GET /auth/me` (added by `07-api-contract`); cache the user.
- On boot: restore token, validate via `me()`; on failure clear.
- Security note: `sessionStorage` is XSS-readable. Ship a strict CSP and
  sanitized markdown; move to httpOnly cookies in a later BFF iteration (D1).

### 7.4 Chat stream hook

`useChatStream({ sessionId })` state:

```ts
{
  messages: Message[],       // persisted + optimistic
  streaming: boolean,
  sources: Source[],
  warning?: string,
  error?: string,
  send(text: string): void,
  stop(): void,
}
```

- `send`: append optimistic user message; POST `/chat/stream` with
  `{session_id, input, rag:true}`; on `meta` set sources; on token append to the
  in-progress assistant message; on `done` finalize; on error show a retry.
- History: `GET /chat?session_id=` on mount; normalize roles
  (`user`/`assistant`/`system`).
- Do not auto-reconnect a chat stream (it would duplicate turns).
- Regenerate is out of MVP: it needs a backend "truncate last turn" endpoint.
  Show a disabled affordance or omit it.

---

## 8. Screens

### 8.1 Auth

- Split layout: left = product statement + one line about grounded answers;
  right = form. No hero illustration.
- Fields with inline validation matching server rules (username 3–20,
  password ≥8 with upper/lower/digit/symbol).
- Show server error messages verbatim; no "oops".

### 8.2 Chat

- Session rail: list (title or `Session <short-id>`), new session, search,
  selected state as an oxblood left rule.
- Message list: user messages in UI sans; assistant answers in Source Serif;
  code blocks scroll horizontally; tables from GFM.
- Citation chips: superscript `[1]` buttons; clicking opens the source panel
  and highlights the chunk.
- Sources panel: source name, page/chapter, score as a mono number, snippet;
  "Open source" is a future link (no file viewer yet).
- Composer: auto-growing textarea, Send (oxblood), Stop while streaming,
  Enter sends / Shift+Enter newline, disabled with a reason when offline.
- Streaming: caret at the end; `aria-live="polite"` on the message container
  (throttled announcements, not every token).
- Empty state: upload CTA + suggested questions derived from document titles
  (client-side template, not LLM).

### 8.3 Ingestion dashboard

- Session selector at the top; all queries scoped to it.
- Dropzone: drag/drop + file picker, multiple files, accepted types shown,
  per-file size check against 25 MB, total against 100 MB, max 10 files.
  Use `XMLHttpRequest` for upload progress (fetch has no upload progress).
- URL fetch: one URL per line, optional page title; surface
  `url fetch disabled` clearly.
- Job ledger columns: status, source, files, docs, started, duration, error.
- Polling: `GET /ingestion/list/{sessionId}?limit=20` every 2s while any job is
  `pending`/`processing`; back off to 10s after 30s; stop when idle; pause when
  the tab is hidden (`document.visibilityState`).
- Job detail drawer: `GET /ingestion/{jobId}` with error text and metadata.
- Dedup: if the API returns an existing job, show "Already ingested" instead of
  a second progress row.
- Status labels: Pending (signal dot), Processing (animated rule), Completed
  (moss dot), Failed (danger dot + error).

### 8.4 Query

- One question, `k` selector (1–20, default 4), answer in Source Serif, sources
  below.
- Clearly label it as a one-off question; link "Continue in chat" that creates
  a session and prefills the question.

### 8.5 Settings

- Profile: username, email, change password (old + new).
- Sessions: logout, logout all devices.
- Show account ID in mono for support.

---

## 9. Environment

`client/.env.example`:

```
PUBLIC_API_BASE_URL=http://localhost:8000/api
```

`astro.config.mjs`: add `@astrojs/react`, keep static output, set
`vite.server.proxy` for `/api` in dev if desired.

---

## 10. Accessibility & quality floor

- Keyboard: all controls reachable; visible `--focus` ring; dialogs trap focus
  and restore it; Escape closes.
- Contrast ≥ 4.5:1 for text; status is never color-only (dot + label).
- `aria-live` for streaming and job status changes; `aria-busy` while loading.
- Responsive at 360/768/1024/1440; no horizontal scroll except code/tables.
- Reduced motion respected.
- Sanitize markdown; never render raw HTML from model output.
- Strict CSP in deployment (`default-src 'self'`; connect-src API origin).

---

## 11. Tests

- **Unit:** envelope/error parsing, 401 redirect, SSE frame parser (split
  across chunks, CRLF, unknown events), token batching, citation mapping.
- **Component (MSW):** login validation, chat send/stream/stop, job polling
  transitions, empty states, error copy.
- **E2E (Playwright, compose stack):** register → login → create session →
  upload `sample.txt` → wait for Completed → ask a question → answer contains
  the fact and `[Source 1]` → open source panel → logout.
- **Visual smoke:** screenshots at 3 widths in CI (optional).

## 12. Acceptance criteria

1. A new user can register, log in, and reach an empty chat.
2. They can create a session, upload a document, watch the job reach
   `completed`, and ask a question that streams a grounded answer with
   citations.
3. Stopping a stream leaves the partial answer visible and the UI usable.
4. Ingestion failures show the server's message and a next action.
5. Refreshing the page restores the session and history (token in
   `sessionStorage`).
6. Works at 360px and 1440px; keyboard-only chat and upload work.
7. `bun run build`, unit tests, and E2E pass in CI.
8. No raw model HTML is rendered; no token appears in logs or URLs.

## 13. Checklist

- [ ] Add React/TS/test deps + Astro config
- [ ] Design tokens, base/prose CSS, fonts, light/dark
- [ ] App shell, rail, responsive drawers, focus management
- [ ] API client + zod schemas + error normalization
- [ ] Auth store, guard, login/register/settings
- [ ] SSE parser + `useChatStream`
- [ ] Chat screen (sessions, history, stream, citations, stop)
- [ ] Ingestion dashboard (upload progress, URL fetch, polling ledger)
- [ ] Query screen
- [ ] Empty/loading/error states + copy
- [ ] Unit + component tests
- [ ] Playwright E2E against compose
- [ ] `client/.env.example`, README quickstart, CSP notes
