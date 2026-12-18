import { api, ApiError, isApiError, request } from './api';
import { endpoints } from './endpoints';
import { navigateTo, safeNext } from './navigation';
import { userSchema, type User } from './schemas';
import { clearToken, getToken, setToken } from './token';

const USER_CACHE_KEY = 'chimera.auth.user';

export type AuthStatus = 'loading' | 'authenticated' | 'degraded' | 'anonymous';

export interface AuthSnapshot {
  status: AuthStatus;
  user: User | null;
  token: string | null;
  /** Non-fatal reason the profile/session could not be fully resolved. */
  warning?: string;
}

type Listener = () => void;

const listeners = new Set<Listener>();

function readCachedUser(): User | null {
  if (typeof window === 'undefined') return null;
  try {
    const raw = window.sessionStorage.getItem(USER_CACHE_KEY);
    if (!raw) return null;
    const parsed = userSchema.safeParse(JSON.parse(raw) as unknown);
    return parsed.success ? parsed.data : null;
  } catch {
    return null;
  }
}

function cacheUser(user: User): void {
  if (typeof window === 'undefined') return;
  try {
    window.sessionStorage.setItem(USER_CACHE_KEY, JSON.stringify(user));
  } catch {
    // Memory state is enough.
  }
}

function clearCachedUser(): void {
  if (typeof window === 'undefined') return;
  try {
    window.sessionStorage.removeItem(USER_CACHE_KEY);
  } catch {
    // Ignore.
  }
}

const initialToken = getToken();
const SSR_SNAPSHOT: AuthSnapshot = { status: 'loading', user: null, token: null };

let snapshot: AuthSnapshot =
  typeof window === 'undefined'
    ? SSR_SNAPSHOT
    : {
        status: initialToken ? 'loading' : 'anonymous',
        user: readCachedUser(),
        token: initialToken,
      };

function update(next: AuthSnapshot): void {
  snapshot = next;
  for (const listener of listeners) listener();
}

export function getAuthSnapshot(): AuthSnapshot {
  return snapshot;
}

export function getAuthServerSnapshot(): AuthSnapshot {
  return SSR_SNAPSHOT;
}

export function subscribeAuth(listener: Listener): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

async function fetchMe(): Promise<User> {
  const raw = await api.get<unknown>(endpoints.me, { skipAuthRedirect: true });
  return userSchema.parse(raw);
}

let bootPromise: Promise<void> | null = null;

/**
 * Restore the token on boot and validate it with GET /auth/me.
 * Multiple islands call this; the promise is shared.
 */
export function ensureAuthBoot(): Promise<void> {
  if (!bootPromise) bootPromise = boot();
  return bootPromise;
}

async function boot(): Promise<void> {
  const token = getToken();
  if (!token) {
    update({ status: 'anonymous', user: null, token: null });
    return;
  }
  if (snapshot.status === 'authenticated' && snapshot.user) return;

  update({ status: 'loading', user: snapshot.user, token });

  try {
    const user = await fetchMe();
    cacheUser(user);
    update({ status: 'authenticated', user, token: getToken() });
  } catch (error) {
    if (isApiError(error) && error.status === 401) {
      clearToken();
      clearCachedUser();
      update({ status: 'anonymous', user: null, token: null });
      return;
    }

    const cached = readCachedUser();
    const warning =
      isApiError(error) && error.status === 404
        ? 'The account endpoint is not available on this server yet. Some profile details may be missing.'
        : 'Could not verify your session. Some account details may be unavailable until the connection recovers.';
    update({ status: 'degraded', user: cached, token: getToken(), warning });
  }
}

export interface LoginInput {
  username: string;
  password: string;
}

export async function login(input: LoginInput): Promise<User> {
  const payload = await api.post<{ token?: string }>(
    endpoints.login,
    { username: input.username, password: input.password },
    { auth: false, skipAuthRedirect: true },
  );

  if (!payload || typeof payload.token !== 'string' || payload.token.length === 0) {
    throw new ApiError('The server did not return a session token.', { status: 502 });
  }

  setToken(payload.token);

  let user: User;
  let warning: string | undefined;
  try {
    user = await fetchMe();
    cacheUser(user);
  } catch (error) {
    if (isApiError(error) && error.status === 401) {
      clearToken();
      throw error;
    }
    user = { id: '', username: input.username, email: '' };
    warning =
      'Signed in. The server does not expose account details yet, so some profile details are unavailable.';
    cacheUser(user);
  }

  update({
    status: user.id ? 'authenticated' : 'degraded',
    user,
    token: getToken(),
    warning,
  });
  return user;
}

export interface RegisterInput {
  username: string;
  email: string;
  password: string;
}

/** Creates the account. The caller then signs in with the same credentials. */
export async function register(input: RegisterInput): Promise<User> {
  const raw = await api.post<unknown>(endpoints.register, input, {
    auth: false,
    skipAuthRedirect: true,
  });
  return userSchema.parse(raw);
}

export async function refresh(): Promise<string> {
  const payload = await api.post<{ token?: string }>(endpoints.refresh, {}, {
    skipAuthRedirect: true,
  });
  if (!payload || typeof payload.token !== 'string' || payload.token.length === 0) {
    throw new ApiError('The server did not return a refreshed token.', { status: 502 });
  }
  setToken(payload.token);
  update({ ...snapshot, token: payload.token });
  return payload.token;
}

let signingOut = false;

/** True while a deliberate sign-out is navigating away; guards must not add `next`. */
export function isSigningOut(): boolean {
  return signingOut;
}

function clearLocalSession(): void {
  signingOut = true;
  clearToken();
  clearCachedUser();
  update({ status: 'anonymous', user: null, token: null });
}

export async function logout(): Promise<void> {
  try {
    await api.post(endpoints.logout, {}, { skipAuthRedirect: true });
  } catch {
    // Logout is idempotent from the client's perspective.
  }
  clearLocalSession();
  navigateTo('/login');
}

export async function logoutAll(): Promise<void> {
  try {
    await api.post(endpoints.logoutAll, {}, { skipAuthRedirect: true });
  } catch {
    // Still clear the local session.
  }
  clearLocalSession();
  navigateTo('/login');
}

export interface ProfileUpdate {
  username?: string;
  email?: string;
  old_password?: string;
  new_password?: string;
}

export async function updateProfile(input: ProfileUpdate): Promise<User> {
  const current = snapshot.user;
  if (!current?.id) {
    throw new ApiError(
      'Your account id is unavailable, so the profile cannot be updated. Sign in again.',
      { status: 401 },
    );
  }
  const raw = await api.put<unknown>(endpoints.updateUser(current.id), input);
  const updated = userSchema.parse(raw);
  cacheUser(updated);
  update({ status: 'authenticated', user: updated, token: getToken() });
  return updated;
}

/** Used by the guard and by public-only pages. */
export function postLoginTarget(rawNext: string | null | undefined): string {
  return safeNext(rawNext, '/chat');
}

/** Permanently delete the account and all its data. Requires the current password. */
export async function deleteAccount(password: string): Promise<void> {
  const current = snapshot.user;
  if (!current?.id) {
    throw new ApiError('Your account id is unavailable. Sign in again and retry.', { status: 401 });
  }
  await request<void>(
    endpoints.deleteUser(current.id),
    { method: 'DELETE', body: JSON.stringify({ password }) },
    { skipAuthRedirect: true },
  );
  clearLocalSession();
  navigateTo('/register');
}
