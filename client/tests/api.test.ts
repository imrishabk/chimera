import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError, errorFromResponse } from '@/lib/api';
import { setToken } from '@/lib/token';

function respond(status: number, body: unknown) {
  return vi.fn().mockResolvedValue(
    new Response(typeof body === 'string' ? body : JSON.stringify(body), { status }),
  );
}

afterEach(() => {
  setToken(null);
});

describe('errorFromResponse', () => {
  it('uses server messages from the envelope', () => {
    const error = errorFromResponse('{"success":false,"error":["username taken"]}', 409);
    expect(error.message).toBe('username taken');
    expect(error.status).toBe(409);
    expect(error.retryable).toBe(false);
  });

  it('falls back to a status message for non-JSON bodies', () => {
    const error = errorFromResponse('<html>bad gateway</html>', 503);
    expect(error.message).toMatch(/temporarily unavailable/);
    expect(error.retryable).toBe(true);
  });
});

describe('request', () => {
  it('unwraps data and attaches the bearer token', async () => {
    setToken('tok');
    const fetchMock = respond(200, { success: true, data: { id: '1' } });
    vi.stubGlobal('fetch', fetchMock);
    await expect(api.get('/session/list')).resolves.toEqual({ id: '1' });
    const headers = fetchMock.mock.calls[0]?.[1]?.headers as Headers;
    expect(headers.get('Authorization')).toBe('Bearer tok');
  });

  it('throws ApiError for an error envelope', async () => {
    vi.stubGlobal('fetch', respond(400, { success: false, error: ['bad input'] }));
    await expect(api.post('/query', {})).rejects.toBeInstanceOf(ApiError);
  });

  it('clears the token and redirects on 401', async () => {
    setToken('stale');
    window.history.replaceState(null, '', '/chat?session=abc');
    const assign = vi.fn();
    vi.stubGlobal('location', { ...window.location, pathname: '/chat', search: '?session=abc', assign });
    vi.stubGlobal('fetch', respond(401, { success: false, error: ['invalid token'] }));
    await expect(api.get('/session/list')).rejects.toMatchObject({ status: 401 });
    expect(window.sessionStorage.getItem('chimera.auth.token')).toBeNull();
    expect(assign).toHaveBeenCalledWith('/login?next=%2Fchat%3Fsession%3Dabc');
  });

  it('reports network failures as retryable status 0', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('offline')));
    await expect(api.get('/health')).rejects.toMatchObject({ status: 0, retryable: true });
  });
});
