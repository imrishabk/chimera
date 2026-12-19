/**
 * The selected session lives in the URL (`?session=<id>`) so deep links and
 * refreshes work on a static build. The last choice is remembered per browser
 * so moving between Chat, Ingestion and Query keeps the same session.
 */

const LAST_SESSION_KEY = 'chimera.lastSession';

export function readSessionParam(): string | undefined {
  if (typeof window === 'undefined') return undefined;
  const value = new URLSearchParams(window.location.search).get('session');
  return value && value.trim() ? value.trim() : undefined;
}

export function writeSessionParam(sessionId: string | undefined): void {
  if (typeof window === 'undefined') return;
  const url = new URL(window.location.href);
  if (sessionId) url.searchParams.set('session', sessionId);
  else url.searchParams.delete('session');
  window.history.replaceState(window.history.state, '', `${url.pathname}${url.search}${url.hash}`);
  rememberSession(sessionId);
}

export function rememberSession(sessionId: string | undefined): void {
  if (typeof window === 'undefined') return;
  try {
    if (sessionId) window.localStorage.setItem(LAST_SESSION_KEY, sessionId);
    else window.localStorage.removeItem(LAST_SESSION_KEY);
  } catch {
    // Storage may be blocked; the URL still carries the session.
  }
}

export function lastSession(): string | undefined {
  if (typeof window === 'undefined') return undefined;
  try {
    return window.localStorage.getItem(LAST_SESSION_KEY) ?? undefined;
  } catch {
    return undefined;
  }
}

/** Pick the session to show: URL first, then the remembered one if it still exists. */
export function initialSession(available: { id: string }[]): string | undefined {
  const fromUrl = readSessionParam();
  if (fromUrl) return fromUrl;
  const remembered = lastSession();
  if (remembered && available.some((session) => session.id === remembered)) return remembered;
  return available[0]?.id;
}

export function withSession(path: string, sessionId: string | undefined): string {
  return sessionId ? `${path}?session=${encodeURIComponent(sessionId)}` : path;
}
