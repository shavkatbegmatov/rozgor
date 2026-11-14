/**
 * In-memory fake of the API contract for `VITE_API_MOCK=1` development.
 * Imported dynamically behind a build-time constant in main.tsx, so it is absent from production
 * bundles (verified by searching dist/ for its strings after `npm run build`).
 *
 * Behaviour:
 *  - starts signed out; config has a bot and dev login enabled
 *  - login links carry a random two-digit matchCode and approve on the 3rd poll
 *    (append `?mock-login=reject` — cancelled or wrong number — or `expire` to the page URL)
 *  - Telegram auth accepts any non-empty initData
 *  - the first user has no households, so onboarding is reachable
 */
import type { components } from './schema';

type S = components['schemas'];

const now = () => new Date().toISOString();

interface MockState {
  signedIn: boolean;
  user: S['User'];
  households: S['HouseholdDetail'][];
  nextId: number;
  links: Map<string, { polls: number; expiresAt: number }>;
}

function json(status: number, body: unknown): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
  });
}

function error(status: number, code: string, message: string): Response {
  return json(status, { error: { code, message } });
}

const delay = (ms: number) => new Promise((r) => setTimeout(r, ms));

function toHousehold(detail: S['HouseholdDetail']): S['Household'] {
  const { members: _members, ...rest } = detail;
  return rest;
}

export function createMockFetch(options: { latencyMs?: number } = {}) {
  const latency = options.latencyMs ?? 250;
  const state: MockState = {
    signedIn: false,
    user: {
      id: 1,
      firstName: 'Dilnoza',
      lastName: 'Karimova',
      username: 'dilnoza',
      photoUrl: null,
      locale: 'uz',
      timezone: 'Asia/Tashkent',
    },
    households: [],
    nextId: 100,
    links: new Map(),
  };

  const loginMode = new URLSearchParams(window.location.search).get('mock-login');

  function createHousehold(body: { name?: string; displayName?: string; baseCurrency?: string; timezone?: string }) {
    const name = (body.name ?? '').trim();
    if (!name || name.length > 80) {
      return error(422, 'validation_failed', 'Maʼlumot notoʻgʻri');
    }
    if (state.households.length >= 10) return error(409, 'household_limit', 'Limit');
    const id = state.nextId++;
    const meMember: S['Member'] = {
      id: state.nextId++,
      userId: state.user.id,
      displayName: body.displayName?.trim() || state.user.firstName,
      role: 'owner',
      isVirtual: false,
      isMe: true,
      username: state.user.username,
      photoUrl: null,
      joinedAt: now(),
    };
    const members: S['Member'][] = [meMember];
    if (state.households.length === 0) {
      // Make the first household look lived-in so the member list can be exercised.
      members.push(
        { id: state.nextId++, userId: 2, displayName: 'Jasur', role: 'adult', isVirtual: false, isMe: false, username: 'jasur_k', photoUrl: null, joinedAt: now() },
        { id: state.nextId++, userId: null, displayName: 'Onam', role: 'viewer', isVirtual: true, isMe: false, username: null, photoUrl: null, joinedAt: now() },
      );
    }
    const detail: S['HouseholdDetail'] = {
      id,
      name,
      baseCurrency: body.baseCurrency ?? 'UZS',
      timezone: body.timezone ?? state.user.timezone,
      myRole: 'owner',
      myMemberId: meMember.id,
      memberCount: members.length,
      createdAt: now(),
      members,
    };
    state.households.push(detail);
    return json(201, detail);
  }

  async function handle(request: Request): Promise<Response> {
    const url = new URL(request.url);
    const path = url.pathname;
    const method = request.method.toUpperCase();
    const body = method === 'GET' || method === 'HEAD' ? {} : ((await request.json().catch(() => ({}))) as Record<string, unknown>);
    const authed = state.signedIn;

    if (method === 'GET' && path === '/healthz') return json(200, { status: 'ok', version: 'mock' });
    if (method === 'GET' && path === '/api/v1/config') {
      return json(200, { version: '0.1.0-mock', botUsername: 'rozgor_dev_bot', devLogin: true });
    }

    if (method === 'POST' && path === '/api/v1/auth/telegram') {
      if (typeof body.initData !== 'string' || !body.initData) return error(401, 'invalid_init_data', 'initData');
      state.signedIn = true;
      return json(200, { token: 'mock-token', expiresAt: new Date(Date.now() + 864e5).toISOString(), user: state.user });
    }
    if (method === 'POST' && path === '/api/v1/auth/login-links') {
      const token = `poll-${Math.random().toString(36).slice(2)}`;
      const expiresAt = Date.now() + (loginMode === 'expire' ? 8_000 : 5 * 60_000);
      state.links.set(token, { polls: 0, expiresAt });
      return json(201, {
        deepLink: `https://t.me/rozgor_dev_bot?start=login_${token.slice(5)}`,
        matchCode: String(10 + Math.floor(Math.random() * 90)),
        pollToken: token,
        expiresAt: new Date(expiresAt).toISOString(),
        pollIntervalMs: 2000,
      });
    }
    if (method === 'POST' && path === '/api/v1/auth/login-links/poll') {
      const link = state.links.get(String(body.pollToken));
      if (!link || link.expiresAt < Date.now()) return json(200, { status: 'expired' });
      link.polls += 1;
      if (link.polls < 3 || loginMode === 'expire') return json(200, { status: 'pending' });
      state.links.delete(String(body.pollToken));
      if (loginMode === 'reject') return json(200, { status: 'rejected' });
      state.signedIn = true;
      return json(200, { status: 'approved', user: state.user });
    }
    if (method === 'POST' && path === '/api/v1/auth/dev') {
      state.signedIn = true;
      if (typeof body.firstName === 'string' && body.firstName) state.user = { ...state.user, firstName: body.firstName };
      return json(200, { user: state.user });
    }
    if (method === 'POST' && path === '/api/v1/auth/logout') {
      if (!authed) return error(401, 'unauthorized', 'unauthorized');
      state.signedIn = false;
      return json(204, undefined);
    }

    if (!authed) return error(401, 'unauthorized', 'Kirish talab qilinadi');

    if (path === '/api/v1/me' && method === 'GET') {
      return json(200, { user: state.user, households: state.households.map(toHousehold) });
    }
    if (path === '/api/v1/me' && method === 'PATCH') {
      const next = { ...state.user };
      if (body.locale === 'uz' || body.locale === 'uz-Cyrl' || body.locale === 'ru') next.locale = body.locale;
      if (typeof body.timezone === 'string') next.timezone = body.timezone;
      state.user = next;
      return json(200, state.user);
    }
    if (path === '/api/v1/households' && method === 'GET') {
      return json(200, { items: state.households.map(toHousehold) });
    }
    if (path === '/api/v1/households' && method === 'POST') return createHousehold(body);
    const match = /^\/api\/v1\/households\/(\d+)$/.exec(path);
    if (match && method === 'GET') {
      const found = state.households.find((h) => h.id === Number(match[1]));
      return found ? json(200, found) : error(404, 'not_found', 'Topilmadi');
    }
    return error(404, 'not_found', `mock: ${method} ${path}`);
  }

  return async (request: Request): Promise<Response> => {
    await delay(latency);
    return handle(request);
  };
}
