import createClient, { type Client } from 'openapi-fetch';
import type { paths } from './schema';
import type { AuthSession } from './types';
import type { ShellKind } from '../shell/detect';
import { errorFromResponse } from './errors';
import { STORAGE_KEYS, storageGet, storageRemove, storageSet } from '../lib/storage';
import { watchServer } from '../offline/server';

export type FetchLike = (request: Request) => Promise<Response>;

/** Telegram-shell session token: memory first, sessionStorage so a reload survives. */
export interface TokenStore {
  get(): string | null;
  set(token: string): void;
  clear(): void;
}

export function createTokenStore(persist = true): TokenStore {
  let token: string | null = persist ? storageGet('session', STORAGE_KEYS.telegramToken) : null;
  return {
    get: () => token,
    set: (value) => {
      token = value;
      if (persist) storageSet('session', STORAGE_KEYS.telegramToken, value);
    },
    clear: () => {
      token = null;
      if (persist) storageRemove('session', STORAGE_KEYS.telegramToken);
    },
  };
}

export interface ApiOptions {
  shell: ShellKind;
  baseUrl: string;
  fetch?: FetchLike;
  /** Telegram shell: returns the raw, unmodified initData string. */
  getInitData?: () => string | null;
  tokens?: TokenStore;
}

export interface Api {
  client: Client<paths>;
  shell: ShellKind;
  tokens: TokenStore;
  /** Telegram shell: exchanges initData for a session token (single-flight). */
  authenticateTelegram(): Promise<void>;
}

const TELEGRAM_AUTH_PATH = '/api/v1/auth/telegram';
/** Public and light: asked when it is unclear whether the server answers at all (offline/server.ts). */
const PROBE_PATH = '/api/v1/config';

function isPublicAuthRequest(request: Request): boolean {
  const path = new URL(request.url).pathname;
  return path.startsWith('/api/v1/auth/') && path !== '/api/v1/auth/logout';
}

function withBearer(request: Request, token: string | null): Request {
  const next = new Request(request);
  if (token) next.headers.set('Authorization', `Bearer ${token}`);
  return next;
}

/**
 * Creates the typed API client for one shell.
 *
 * Browser shell: plain fetch, the HttpOnly session cookie does the work.
 * Telegram shell: every request carries `Authorization: Bearer`. If there is no token yet we
 * authenticate with initData first. On a 401 we re-authenticate exactly once and retry the
 * request; a second failure is returned to the caller (the UI shows the "could not sign in" screen).
 */
export function createApi(options: ApiOptions): Api {
  const tokens = options.tokens ?? createTokenStore();
  const baseUrl = options.baseUrl.replace(/\/$/, '');
  const baseFetch = watchServer(options.fetch ?? ((request) => globalThis.fetch(request)), baseUrl + PROBE_PATH);
  let inflight: Promise<void> | null = null;

  function authenticateTelegram(): Promise<void> {
    inflight ??= (async () => {
      const initData = options.getInitData?.() ?? '';
      const res = await baseFetch(
        new Request(baseUrl + TELEGRAM_AUTH_PATH, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ initData }),
        }),
      );
      if (!res.ok) {
        tokens.clear();
        throw await errorFromResponse(res);
      }
      const session = (await res.json()) as AuthSession;
      tokens.set(session.token);
    })().finally(() => {
      inflight = null;
    });
    return inflight;
  }

  const telegramFetch: FetchLike = async (request) => {
    if (isPublicAuthRequest(request)) return baseFetch(request);
    if (!tokens.get()) await authenticateTelegram();
    const retry = request.clone();
    const first = await baseFetch(withBearer(request, tokens.get()));
    if (first.status !== 401) return first;

    tokens.clear();
    try {
      await authenticateTelegram();
    } catch {
      return first;
    }
    return baseFetch(withBearer(retry, tokens.get()));
  };

  const client = createClient<paths>({
    baseUrl,
    fetch: options.shell === 'telegram' ? telegramFetch : baseFetch,
    credentials: 'same-origin',
  });

  return { client, shell: options.shell, tokens, authenticateTelegram };
}
