import { describe, expect, it, vi } from 'vitest';
import {
  CACHE_PREFIX,
  SHARE_PATH,
  cacheName,
  cachesToDelete,
  cleanup,
  createShareBox,
  isBypassed,
  onControllerChange,
  precache,
  readShare,
  respondAsset,
  respondShell,
  strategyFor,
  type CacheLike,
  type CacheStorageLike,
} from './logic';
import { SHELL_CACHE_PREFIX } from '../offline/wipe';
import { shouldRegister } from '../offline/swRegister';

const ORIGIN = 'https://rozgor.example';
const precached = new Set(['/', '/icon.svg', '/manifest.webmanifest', '/assets/index-abc.js']);
const req = (path: string, method = 'GET', mode = 'cors') => ({ url: ORIGIN + path, method, mode });

function fakeStorage(initial: Record<string, Record<string, Response>> = {}) {
  const store = new Map(Object.entries(initial).map(([k, v]) => [k, new Map(Object.entries(v))]));
  const keyOf = (r: unknown) => (typeof r === 'string' ? r : new URL((r as { url: string }).url).pathname);
  const storage: CacheStorageLike = {
    open: async (name) => {
      if (!store.has(name)) store.set(name, new Map());
      const cache = store.get(name)!;
      const api: CacheLike = {
        match: async (r) => cache.get(keyOf(r))?.clone(),
        put: async (r, res) => void cache.set(keyOf(r), res),
      };
      return api;
    },
    keys: async () => [...store.keys()],
    delete: async (name) => store.delete(name),
  };
  return { storage, store };
}

describe('which requests the service worker touches', () => {
  it('never /api/ (financial data), the webhook, health checks or itself — whatever the method', () => {
    for (const path of ['/api/v1/me', '/api/v1/households/1/transactions', '/api', '/tg/webhook', '/healthz', '/sw.js']) {
      expect(isBypassed(path), path).toBe(true);
      expect(strategyFor(req(path), ORIGIN, precached), path).toBeNull();
      expect(strategyFor(req(path, 'GET', 'navigate'), ORIGIN, precached), path).toBeNull();
    }
  });

  it('the one non-GET request handled: POST to the share target — nothing else, never /api/', () => {
    expect(strategyFor(req(SHARE_PATH, 'POST'), ORIGIN, precached)).toBe('share');
    expect(strategyFor(req(SHARE_PATH, 'GET'), ORIGIN, precached)).toBeNull();
    expect(strategyFor(req(SHARE_PATH, 'PUT'), ORIGIN, precached)).toBeNull();
    expect(strategyFor({ url: 'https://other.example' + SHARE_PATH, method: 'POST' }, ORIGIN, precached)).toBeNull();
    for (const method of ['GET', 'POST', 'PUT', 'PATCH', 'DELETE']) expect(strategyFor(req('/api/v1/households/1/transactions', method), ORIGIN, precached)).toBeNull();
  });

  it('never another non-GET request', () => {
    for (const method of ['POST', 'PATCH', 'DELETE', 'PUT', 'HEAD']) {
      expect(strategyFor(req('/assets/index-abc.js', method), ORIGIN, precached)).toBeNull();
      expect(strategyFor(req('/', method, 'navigate'), ORIGIN, precached)).toBeNull();
    }
  });

  it('never another origin', () => {
    expect(strategyFor({ url: 'https://telegram.org/js/telegram-web-app.js', method: 'GET' }, ORIGIN, precached)).toBeNull();
    expect(strategyFor({ url: 'https://ofd.soliq.uz/check', method: 'GET', mode: 'navigate' }, ORIGIN, precached)).toBeNull();
  });

  it('navigations get the shell; hashed assets and precached root files the cache', () => {
    expect(strategyFor(req('/history', 'GET', 'navigate'), ORIGIN, precached)).toBe('shell');
    expect(strategyFor(req('/assets/ChildApp-x1.js'), ORIGIN, precached)).toBe('asset');
    expect(strategyFor(req('/icon.svg'), ORIGIN, precached)).toBe('asset');
    expect(strategyFor(req('/robots.txt'), ORIGIN, precached)).toBeNull();
  });
});

describe('versions and caches', () => {
  it('old versions are removed on activate; other names are left alone', async () => {
    const current = cacheName('v2');
    expect(cachesToDelete([cacheName('v1'), current, 'other-cache'], current)).toEqual([cacheName('v1')]);
    const { storage, store } = fakeStorage({ [cacheName('v1')]: {}, [current]: {}, 'other-cache': {} });
    await cleanup(storage, current);
    expect([...store.keys()]).toEqual([current, 'other-cache']);
  });

  it('the page wipes the same caches on logout (one prefix)', () => {
    expect(SHELL_CACHE_PREFIX).toBe(CACHE_PREFIX);
  });

  it('install precaches every file, or fails as a whole', async () => {
    const { storage, store } = fakeStorage();
    await precache(storage, async (url) => new Response(url), cacheName('v1'), ['/', '/assets/a.js']);
    expect([...store.get(cacheName('v1'))!.keys()]).toEqual(['/', '/assets/a.js']);
    await expect(precache(storage, async () => new Response('', { status: 404 }), cacheName('v2'), ['/'])).rejects.toThrow();
  });
});

describe('responses', () => {
  const name = cacheName('v1');

  it('shell: network first, the cached shell when offline', async () => {
    const { storage } = fakeStorage({ [name]: { '/': new Response('cached shell') } });
    const online = await respondShell(req('/history', 'GET', 'navigate'), storage, name, async () => new Response('fresh'));
    expect(await online.text()).toBe('fresh');
    const offline = await respondShell(req('/history', 'GET', 'navigate'), storage, name, () => Promise.reject(new TypeError('offline')));
    expect(await offline.text()).toBe('cached shell');
  });

  it('shell: a hanging network falls back to the cache', async () => {
    const { storage } = fakeStorage({ [name]: { '/': new Response('cached shell') } });
    const res = await respondShell(req('/', 'GET', 'navigate'), storage, name, () => new Promise(() => {}), 20);
    expect(await res.text()).toBe('cached shell');
  });

  it('shell: nothing cached and no network → a small offline page, not an error', async () => {
    const { storage } = fakeStorage();
    const res = await respondShell(req('/', 'GET', 'navigate'), storage, name, () => Promise.reject(new TypeError('offline')));
    expect(res.status).toBe(503);
  });

  it('a shared bank message (?text=) is never sent to the network', async () => {
    const fetchFn = vi.fn(async (_r: unknown) => new Response('shell from network'));
    const { storage } = fakeStorage({ [name]: { '/': new Response('cached shell') } });
    const res = await respondShell(req('/tx/bank?text=HUMO%20Balans%203%20455%20000', 'GET', 'navigate'), storage, name, fetchFn);
    expect(await res.text()).toBe('cached shell');
    expect(fetchFn).not.toHaveBeenCalled();
    // Nothing cached yet: the bare shell is fetched, without the text.
    const empty = fakeStorage();
    await respondShell(req('/tx/bank?text=secret', 'GET', 'navigate'), empty.storage, name, fetchFn);
    expect(fetchFn).toHaveBeenCalledWith(`${ORIGIN}/`);
  });

  it('assets: cache first; a miss under /assets/ is fetched and kept', async () => {
    const { storage, store } = fakeStorage({ [name]: { '/assets/a.js': new Response('cached a') } });
    const fetchFn = vi.fn(async () => new Response('network'));
    expect(await (await respondAsset(req('/assets/a.js'), storage, name, fetchFn)).text()).toBe('cached a');
    expect(fetchFn).not.toHaveBeenCalled();
    expect(await (await respondAsset(req('/assets/b.js'), storage, name, fetchFn)).text()).toBe('network');
    expect(store.get(name)!.has('/assets/b.js')).toBe(true);
  });
});

describe('robustness', () => {
  const name = cacheName('v1');
  const broken: CacheStorageLike = {
    open: () => Promise.reject(new Error('storage closed')),
    keys: () => Promise.reject(new Error('storage closed')),
    delete: () => Promise.reject(new Error('storage closed')),
  };

  it('a 5xx navigation falls back to the cached shell; without one the 5xx is passed on', async () => {
    const { storage } = fakeStorage({ [name]: { '/': new Response('cached shell') } });
    const res = await respondShell(req('/', 'GET', 'navigate'), storage, name, async () => new Response('down', { status: 502 }));
    expect(await res.text()).toBe('cached shell');
    const none = await respondShell(req('/', 'GET', 'navigate'), fakeStorage().storage, name, async () => new Response('down', { status: 503 }));
    expect(none.status).toBe(503);
  });

  it('a cache error never blocks a navigation or spoils a good network answer', async () => {
    const shell = await respondShell(req('/', 'GET', 'navigate'), broken, name, async () => new Response('fresh'));
    expect(await shell.text()).toBe('fresh');
    const offline = await respondShell(req('/', 'GET', 'navigate'), broken, name, () => Promise.reject(new TypeError('offline')));
    expect(offline.status).toBe(503);
    const asset = await respondAsset(req('/assets/a.js'), broken, name, async () => new Response('network a'));
    expect(await asset.text()).toBe('network a');
    const failingPut: CacheStorageLike = {
      ...fakeStorage().storage,
      open: async () => ({ match: async () => undefined, put: () => Promise.reject(new Error('quota')) }),
    };
    expect(await (await respondAsset(req('/assets/b.js'), failingPut, name, async () => new Response('network b'))).text()).toBe('network b');
  });

  it('install: optional files are best effort; unchanged hashed files come from the previous cache', async () => {
    const { storage, store } = fakeStorage({ [cacheName('v0')]: { '/assets/same.js': new Response('old same') } });
    const fetchFresh = vi.fn(async (url: string) => (url === '/assets/gone.js' ? new Response('', { status: 404 }) : new Response(`fresh ${url}`)));
    await precache(storage, fetchFresh, name, ['/', '/assets/same.js'], ['/assets/gone.js', '/icon.svg']);
    expect(fetchFresh.mock.calls.map(([u]) => u).sort()).toEqual(['/', '/assets/gone.js', '/icon.svg']);
    const cache = store.get(name)!;
    expect(await cache.get('/assets/same.js')!.text()).toBe('old same');
    expect(cache.has('/icon.svg')).toBe(true);
    expect(cache.has('/assets/gone.js')).toBe(false);
  });

  it('activate: on-demand files still in this build are carried over before the old cache goes', async () => {
    const { storage, store } = fakeStorage({ [cacheName('v0')]: { '/assets/lazy.js': new Response('lazy'), '/assets/old.js': new Response('old') }, [name]: {} });
    await cleanup(storage, name, ['/assets/lazy.js', '/assets/new.js']);
    expect([...store.keys()]).toEqual([name]);
    expect([...store.get(name)!.keys()]).toEqual(['/assets/lazy.js']);
  });
});

describe('the share target', () => {
  const form = (entries: Record<string, string>) => ({ formData: async () => ({ get: (k: string) => entries[k] ?? null }) });

  it('text, title, or both (joined once) — kept in memory and given out once', async () => {
    expect(await readShare(form({ text: 'HUMO Tolov' }))).toBe('HUMO Tolov');
    expect(await readShare(form({ title: 'HUMO Tolov' }))).toBe('HUMO Tolov');
    expect(await readShare(form({ title: 'HUMO', text: 'Tolov: 1 UZS' }))).toBe('HUMO\nTolov: 1 UZS');
    expect(await readShare(form({ title: 'same', text: 'same' }))).toBe('same');
    expect(await readShare(form({}))).toBeNull();
    expect(await readShare({ formData: () => Promise.reject(new Error('not a form')) })).toBeNull();
    let now = 0;
    const box = createShareBox(() => now, 1000);
    box.put('x');
    expect(box.take()).toBe('x');
    expect(box.take()).toBeNull();
    box.put('stale');
    now = 5000;
    expect(box.take()).toBeNull();
  });
});

describe('a new version and the open tabs', () => {
  it('first install: nothing; the tab that asked or a hidden tab: reload; any other visible tab: a reload prompt', () => {
    expect(onControllerChange({ hadController: false, requestedHere: false, hidden: false })).toBe('ignore');
    expect(onControllerChange({ hadController: true, requestedHere: true, hidden: false })).toBe('reload');
    expect(onControllerChange({ hadController: true, requestedHere: false, hidden: true })).toBe('reload');
    expect(onControllerChange({ hadController: true, requestedHere: false, hidden: false })).toBe('prompt');
  });
});

describe('registration', () => {
  it('only in production builds, never in development, tests or with the mock API', () => {
    const nav = { serviceWorker: {} } as unknown as Navigator;
    expect(shouldRegister({ PROD: true, MODE: 'production' }, nav)).toBe(true);
    expect(shouldRegister({ PROD: false, MODE: 'development' }, nav)).toBe(false);
    expect(shouldRegister({ PROD: true, MODE: 'test' }, nav)).toBe(false);
    expect(shouldRegister({ PROD: true, MODE: 'production', VITE_API_MOCK: '1' }, nav)).toBe(false);
    expect(shouldRegister({ PROD: true, MODE: 'production' }, {} as Navigator)).toBe(false);
    expect(shouldRegister(import.meta.env as never, navigator)).toBe(false);
  });
});
