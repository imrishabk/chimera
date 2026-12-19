/**
 * Auth token storage: memory first, sessionStorage second (spec D1).
 * Never put the token in a URL. sessionStorage is XSS-readable, so markdown is
 * sanitised and deployments should ship a strict CSP.
 */

const TOKEN_KEY = 'chimera.auth.token';

type Listener = () => void;

const listeners = new Set<Listener>();
let cached: string | null | undefined;

function readStorage(): string | null {
  if (typeof window === 'undefined') return null;
  try {
    return window.sessionStorage.getItem(TOKEN_KEY);
  } catch {
    return null;
  }
}

function writeStorage(token: string | null): void {
  if (typeof window === 'undefined') return;
  try {
    if (token) window.sessionStorage.setItem(TOKEN_KEY, token);
    else window.sessionStorage.removeItem(TOKEN_KEY);
  } catch {
    // Storage can be disabled (private mode, blocked cookies). Memory still works.
  }
}

function emit(): void {
  for (const listener of listeners) listener();
}

export function getToken(): string | null {
  if (cached === undefined) cached = readStorage();
  return cached;
}

export function setToken(token: string | null): void {
  const next = token && token.length > 0 ? token : null;
  cached = next;
  writeStorage(next);
  emit();
}

export function clearToken(): void {
  setToken(null);
}

export function subscribeToken(listener: Listener): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export const UNAUTHORIZED_EVENT = 'chimera:unauthorized';

/**
 * Clear the local session after a 401 and return the person to sign-in.
 * The current path becomes `next` so they land back where they were.
 */
export function notifyUnauthorized(): void {
  const hadToken = getToken() !== null;
  clearToken();
  if (typeof window === 'undefined') return;
  window.dispatchEvent(new CustomEvent(UNAUTHORIZED_EVENT));

  if (!hadToken) return;
  const path = window.location.pathname;
  if (path === '/login' || path === '/register' || path === '/') return;
  const next = `${path}${window.location.search}`;
  window.location.assign(`/login?next=${encodeURIComponent(next)}`);
}
