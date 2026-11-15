/**
 * The service worker's decisions, as plain functions with their dependencies passed in, so they are
 * unit-tested here and copied verbatim into dist/sw.js by scripts/build-sw.mjs (which strips the
 * `export`s and wires the events). Keep this file self-contained: no imports, no app code.
 *
 * Rules (CLAUDE.md, "Bolalar rejimi va aqlli kiritish"):
 *   - `/api/…` (financial data), the Telegram webhook, health checks and sw.js itself: never
 *     touched, whatever the method
 *   - other origins: never touched
 *   - non-GET: never touched — with ONE exception, the share target: `POST /share-target` (the
 *     manifest's `share_target`). Its form data (a shared bank message) is kept in this worker's
 *     memory only and handed to the page once it asks; the answer is a redirect to the bank screen.
 *     The text is never cached, never put in a URL, never sent anywhere.
 *   - hashed build assets: cache first; on demand, apart from the few the shell needs offline
 *   - page navigations: network first; the cached shell on a network failure, a 5xx or a hang
 *   - a cache error never turns a good network answer into a failure, nor blocks a navigation
 *   - a new version installs from the previous cache where a file is unchanged, waits for the user,
 *     and removes the old caches when it activates
 */

export const CACHE_PREFIX = 'rozgor-shell-';
export const SHELL_URL = '/';
export const SHARE_PATH = '/share-target';
export const SHARE_REDIRECT = '/tx/bank?shared=1';
export const NAVIGATION_TIMEOUT_MS = 4000;

export type Strategy = 'shell' | 'asset' | 'share' | null;

interface RequestLike {
  method: string;
  url: string;
  mode?: string;
}

/** Paths the service worker never answers for, whatever the method. */
export function isBypassed(pathname: string): boolean {
  return pathname === '/api' || pathname.startsWith('/api/') || pathname.startsWith('/tg/') || pathname === '/healthz' || pathname === '/sw.js';
}

/** How a request is served; null — not intercepted at all (the browser goes to the network). */
export function strategyFor(request: RequestLike, origin: string, precached: ReadonlySet<string>): Strategy {
  let url: URL;
  try {
    url = new URL(request.url);
  } catch {
    return null;
  }
  if (url.origin !== origin || isBypassed(url.pathname)) return null;
  // The one non-GET request this worker handles (see the header).
  if (request.method === 'POST' && url.pathname === SHARE_PATH) return 'share';
  if (request.method !== 'GET') return null;
  if (request.mode === 'navigate') return 'shell';
  if (url.pathname.startsWith('/assets/') || precached.has(url.pathname)) return 'asset';
  return null;
}

export function cacheName(version: string): string {
  return CACHE_PREFIX + version;
}

/** Caches of earlier versions (ours only — other names are left alone). */
export function cachesToDelete(keys: readonly string[], current: string): string[] {
  return keys.filter((k) => k.startsWith(CACHE_PREFIX) && k !== current);
}

export interface CacheLike {
  match(request: unknown): Promise<Response | undefined>;
  put(request: unknown, response: Response): Promise<void>;
}
export interface CacheStorageLike {
  open(name: string): Promise<CacheLike>;
  keys(): Promise<string[]>;
  delete(name: string): Promise<boolean>;
}
export type FetchFn = (request: unknown) => Promise<Response>;

async function openSafe(storage: CacheStorageLike, name: string): Promise<CacheLike | null> {
  try {
    return await storage.open(name);
  } catch {
    return null;
  }
}

async function matchSafe(cache: CacheLike | null, request: unknown): Promise<Response | undefined> {
  if (!cache) return undefined;
  try {
    return await cache.match(request);
  } catch {
    return undefined;
  }
}

async function putSafe(cache: CacheLike | null, request: unknown, response: Response): Promise<void> {
  if (!cache) return;
  try {
    await cache.put(request, response);
  } catch {
    // Quota, a closed storage: the answer is still good.
  }
}

/** A hashed file of an earlier version still in its cache (unchanged name = unchanged content). */
async function fromOlder(storage: CacheStorageLike, current: string, url: string): Promise<Response | undefined> {
  if (!url.startsWith('/assets/')) return undefined;
  let keys: string[];
  try {
    keys = cachesToDelete(await storage.keys(), current);
  } catch {
    return undefined;
  }
  for (const key of keys) {
    const hit = await matchSafe(await openSafe(storage, key), url);
    if (hit) return hit;
  }
  return undefined;
}

/**
 * Install. `core` (the shell and the entry chunks) must all arrive, or the install fails and the
 * previous version stays; `optional` files are best effort. Unchanged hashed files are copied from
 * the previous version's cache instead of being downloaded again.
 */
export async function precache(
  storage: CacheStorageLike,
  fetchFresh: (url: string) => Promise<Response>,
  name: string,
  core: readonly string[],
  optional: readonly string[] = [],
): Promise<void> {
  const cache = await storage.open(name);
  const one = async (url: string) => {
    const response = (await fromOlder(storage, name, url)) ?? (await fetchFresh(url));
    if (!response.ok) throw new Error(`precache ${url}: ${response.status}`);
    await cache.put(url, response);
  };
  await Promise.all(core.map(one));
  await Promise.allSettled(optional.map(one));
}

/**
 * Activate: keep the files of this build that were fetched on demand under an older version (they
 * are still valid — same name, same content), then drop the old caches.
 */
export async function cleanup(storage: CacheStorageLike, current: string, buildAssets: readonly string[] = []): Promise<void> {
  const cache = await openSafe(storage, current);
  if (cache) {
    for (const url of buildAssets) {
      if (await matchSafe(cache, url)) continue;
      const older = await fromOlder(storage, current, url);
      if (older) await putSafe(cache, url, older);
    }
  }
  const keys = await storage.keys();
  await Promise.all(cachesToDelete(keys, current).map((k) => storage.delete(k)));
}

function withTimeout<T>(promise: Promise<T>, ms: number): Promise<T> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('timeout')), ms);
    promise.then(
      (value) => {
        clearTimeout(timer);
        resolve(value);
      },
      (error: unknown) => {
        clearTimeout(timer);
        reject(error instanceof Error ? error : new Error(String(error)));
      },
    );
  });
}

function offlinePage(): Response {
  return new Response('<!doctype html><meta charset="utf-8"><title>Roʻzgʻor</title><p>Internet yoʻq.</p>', {
    status: 503,
    headers: { 'Content-Type': 'text/html; charset=utf-8' },
  });
}

/** A page navigation: the network first (fresh HTML), the cached shell when that fails, hangs or is a 5xx. */
export async function respondShell(
  request: RequestLike,
  storage: CacheStorageLike,
  name: string,
  fetchFn: FetchFn,
  timeoutMs = NAVIGATION_TIMEOUT_MS,
): Promise<Response> {
  const url = new URL(request.url);
  const cachedShell = async () => matchSafe(await openSafe(storage, name), SHELL_URL);
  if (url.searchParams.has('text') || url.searchParams.has('title')) {
    // Shared text from an old link: the server must never receive it (the page drops it too).
    return (await cachedShell()) ?? fetchFn(new URL(SHELL_URL, url.origin).toString());
  }
  let response: Response;
  try {
    response = await withTimeout(fetchFn(request), timeoutMs);
  } catch {
    return (await cachedShell()) ?? offlinePage();
  }
  if (response.status >= 500) return (await cachedShell()) ?? response;
  return response;
}

/** A hashed asset (or a precached root file): the cache first; a miss is fetched and kept. */
export async function respondAsset(request: RequestLike, storage: CacheStorageLike, name: string, fetchFn: FetchFn): Promise<Response> {
  const cache = await openSafe(storage, name);
  const cached = await matchSafe(cache, request);
  if (cached) return cached;
  const response = await fetchFn(request);
  if (response.ok && new URL(request.url).pathname.startsWith('/assets/')) await putSafe(cache, request, response.clone());
  return response;
}

interface FormRequestLike {
  formData(): Promise<{ get(name: string): unknown }>;
}

/** The shared text from the share target's form: `title` and `text` alike (either may be empty). */
export async function readShare(request: FormRequestLike): Promise<string | null> {
  try {
    const form = await request.formData();
    const parts = ['title', 'text']
      .map((k) => form.get(k))
      .filter((v): v is string => typeof v === 'string' && v.trim() !== '')
      .map((v) => v.trim());
    const joined = [...new Set(parts)].join('\n').slice(0, 2000);
    return joined || null;
  } catch {
    return null;
  }
}

/** One shared text at a time, kept in the worker's memory and given out once. */
export function createShareBox(now: () => number = Date.now, ttlMs = 5 * 60_000) {
  let held: { text: string; at: number } | null = null;
  return {
    put(text: string | null) {
      held = text ? { text, at: now() } : null;
    },
    take(): string | null {
      const value = held && now() - held.at <= ttlMs ? held.text : null;
      held = null;
      return value;
    },
  };
}

/**
 * What a tab does when a new worker takes control: the tab that asked for the update reloads; a
 * hidden tab reloads quietly; a visible tab shows a reload prompt (it must not go on running old
 * code against the new version's cache). The first install (no controller before) changes nothing.
 */
export function onControllerChange(state: { hadController: boolean; requestedHere: boolean; hidden: boolean }): 'reload' | 'prompt' | 'ignore' {
  if (!state.hadController) return 'ignore';
  if (state.requestedHere || state.hidden) return 'reload';
  return 'prompt';
}
