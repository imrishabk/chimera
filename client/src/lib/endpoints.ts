/**
 * Every worker endpoint the client touches lives here. Spec 07 treats
 * `/api/v1` as canonical and `/api` as a one-release alias; the base URL
 * (which includes the API prefix) is configured through PUBLIC_API_BASE_URL.
 *
 * Collection POSTs keep a trailing slash because the current chi router
 * registers `/session/`, `/chat/` and `/ingestion/`. The hardened router is
 * expected to normalise trailing slashes; either form then works.
 */
export const endpoints = {
  register: '/auth/register',
  login: '/auth/login',
  refresh: '/auth/refresh',
  logout: '/auth/logout',
  logoutAll: '/auth/logout/all',
  me: '/auth/me',
  updateUser: (userId: string) => `/auth/${encodeURIComponent(userId)}`,
  deleteUser: (userId: string) => `/auth/${encodeURIComponent(userId)}`,

  createSession: '/session/',
  listSessions: '/session/list',
  legacyListSessions: (userId: string) => `/session/list/${encodeURIComponent(userId)}`,
  session: (sessionId: string) => `/session/${encodeURIComponent(sessionId)}`,
  sessionDocuments: (sessionId: string) =>
    `/session/${encodeURIComponent(sessionId)}/documents`,

  chat: '/chat/',
  chatStream: '/chat/stream',
  chatHistory: (sessionId: string) =>
    `/chat?session_id=${encodeURIComponent(sessionId)}`,

  ingest: '/ingestion/',
  upload: '/ingestion/upload',
  fetchUrls: '/ingestion/fetch',
  job: (jobId: string) => `/ingestion/${encodeURIComponent(jobId)}`,
  jobs: (sessionId: string, limit = 20, offset = 0) =>
    `/ingestion/list/${encodeURIComponent(sessionId)}?limit=${limit}&offset=${offset}`,
  deleteJob: (jobId: string) => `/ingestion/${encodeURIComponent(jobId)}`,

  query: '/query',
  health: '/health',
  ready: '/ready',
} as const;

/** Lifecycle routes (spec 04). Older deployments answer 404; callers degrade. */
export const planned = {
  updateSession: (sessionId: string) => `/session/${encodeURIComponent(sessionId)}`,
  deleteSession: (sessionId: string) => `/session/${encodeURIComponent(sessionId)}`,
  deleteJob: (jobId: string) => `/ingestion/${encodeURIComponent(jobId)}`,
} as const;
