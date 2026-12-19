export function currentPath(): string {
  if (typeof window === 'undefined') return '/';
  return `${window.location.pathname}${window.location.search}`;
}

/** Only allow same-origin absolute paths as `next` targets. */
export function safeNext(raw: string | null | undefined, fallback = '/chat'): string {
  if (!raw) return fallback;
  if (!raw.startsWith('/') || raw.startsWith('//')) return fallback;
  return raw;
}

export function loginUrl(next?: string): string {
  const target = safeNext(next ?? currentPath());
  return `/login?next=${encodeURIComponent(target)}`;
}

export function navigateTo(url: string): void {
  if (typeof window !== 'undefined') window.location.assign(url);
}
