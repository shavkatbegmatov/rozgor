// @vitest-environment node
import { describe, expect, it, vi } from 'vitest';
import { createApi, type FetchLike, type TokenStore } from './client';
import { unwrap } from './errors';

const BASE = 'http://app.test';

function memoryTokens(initial: string | null = null): TokenStore {
  let token = initial;
  return { get: () => token, set: (t) => (token = t), clear: () => (token = null) };
}

function jsonResponse(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

const me = { user: { id: 1, firstName: 'A', lastName: null, username: null, photoUrl: null, locale: 'uz', timezone: 'Asia/Tashkent' }, households: [] };

function session(token: string) {
  return jsonResponse(200, { token, expiresAt: '2030-01-01T00:00:00Z', user: me.user });
}

/** A fake server: tokens in `valid` are accepted; /auth/telegram issues tokens from `issue`. */
function fakeServer(opts: { valid: Set<string>; issue: string[]; authStatus?: number }) {
  const calls: { path: string; auth: string | null; body: string | null }[] = [];
  const fetch: FetchLike = async (req) => {
    const path = new URL(req.url).pathname;
    const body = req.method === 'GET' ? null : await req.text();
    calls.push({ path, auth: req.headers.get('Authorization'), body });
    if (path === '/api/v1/auth/telegram') {
      if (opts.authStatus) return jsonResponse(opts.authStatus, { error: { code: 'invalid_init_data', message: 'x' } });
      const token = opts.issue.shift()!;
      return session(token);
    }
    const auth = req.headers.get('Authorization');
    const token = auth?.replace(/^Bearer /, '') ?? '';
    if (!opts.valid.has(token)) return jsonResponse(401, { error: { code: 'unauthorized', message: 'x' } });
    return jsonResponse(200, me);
  };
  return { fetch: vi.fn(fetch), calls };
}

describe('createApi (telegram shell)', () => {
  it('authenticates with raw initData, then sends Authorization: Bearer', async () => {
    const server = fakeServer({ valid: new Set(['t1']), issue: ['t1'] });
    const tokens = memoryTokens();
    const api = createApi({ shell: 'telegram', baseUrl: BASE, fetch: server.fetch, tokens, getInitData: () => 'raw&init=data' });

    const data = unwrap(await api.client.GET('/api/v1/me'));

    expect(data.user.id).toBe(1);
    expect(server.calls.map((c) => c.path)).toEqual(['/api/v1/auth/telegram', '/api/v1/me']);
    expect(JSON.parse(server.calls[0]!.body!)).toEqual({ initData: 'raw&init=data' });
    expect(server.calls[1]!.auth).toBe('Bearer t1');
    expect(tokens.get()).toBe('t1');
  });

  it('reuses a stored token without re-authenticating', async () => {
    const server = fakeServer({ valid: new Set(['stored']), issue: [] });
    const api = createApi({ shell: 'telegram', baseUrl: BASE, fetch: server.fetch, tokens: memoryTokens('stored'), getInitData: () => 'x' });
    await api.client.GET('/api/v1/me');
    expect(server.calls).toHaveLength(1);
    expect(server.calls[0]!.auth).toBe('Bearer stored');
  });

  it('on 401 re-authenticates exactly once and retries the request (body included)', async () => {
    const server = fakeServer({ valid: new Set(['fresh']), issue: ['fresh'] });
    const api = createApi({ shell: 'telegram', baseUrl: BASE, fetch: server.fetch, tokens: memoryTokens('stale'), getInitData: () => 'x' });

    const result = await api.client.PATCH('/api/v1/me', { body: { locale: 'ru' } });

    expect(result.response.status).toBe(200);
    expect(server.calls.map((c) => [c.path, c.auth])).toEqual([
      ['/api/v1/me', 'Bearer stale'],
      ['/api/v1/auth/telegram', null],
      ['/api/v1/me', 'Bearer fresh'],
    ]);
    expect(server.calls[2]!.body).toBe(JSON.stringify({ locale: 'ru' }));
  });

  it('gives up after one re-auth: a second 401 is returned, not retried again', async () => {
    // The server never accepts any token.
    const server = fakeServer({ valid: new Set(), issue: ['a', 'b', 'c'] });
    const api = createApi({ shell: 'telegram', baseUrl: BASE, fetch: server.fetch, tokens: memoryTokens('stale'), getInitData: () => 'x' });

    const result = await api.client.GET('/api/v1/me');

    expect(result.response.status).toBe(401);
    expect(server.calls.filter((c) => c.path === '/api/v1/auth/telegram')).toHaveLength(1);
    expect(server.calls).toHaveLength(3);
  });

  it('returns the original 401 when re-authentication itself is rejected', async () => {
    const server = fakeServer({ valid: new Set(), issue: [], authStatus: 401 });
    const tokens = memoryTokens('stale');
    const api = createApi({ shell: 'telegram', baseUrl: BASE, fetch: server.fetch, tokens, getInitData: () => 'bad' });

    const result = await api.client.GET('/api/v1/me');

    expect(result.response.status).toBe(401);
    expect(tokens.get()).toBeNull();
    expect(server.calls).toHaveLength(2);
  });

  it('shares one in-flight authentication between concurrent requests', async () => {
    const server = fakeServer({ valid: new Set(['t1']), issue: ['t1', 't2'] });
    const api = createApi({ shell: 'telegram', baseUrl: BASE, fetch: server.fetch, tokens: memoryTokens(), getInitData: () => 'x' });
    await Promise.all([api.client.GET('/api/v1/me'), api.client.GET('/api/v1/households')]);
    expect(server.calls.filter((c) => c.path === '/api/v1/auth/telegram')).toHaveLength(1);
  });
});

describe('createApi (browser shell)', () => {
  it('sends no Authorization header and never re-authenticates', async () => {
    const server = fakeServer({ valid: new Set(), issue: ['nope'] });
    const api = createApi({ shell: 'browser', baseUrl: BASE, fetch: server.fetch, tokens: memoryTokens() });

    const result = await api.client.GET('/api/v1/me');

    expect(result.response.status).toBe(401);
    expect(server.calls).toEqual([{ path: '/api/v1/me', auth: null, body: null }]);
  });
});
