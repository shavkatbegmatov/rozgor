import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { isNetworkError, toApiError } from '../api/errors';
import type { FetchLike } from '../api/client';
import { errorKey } from '../lib/errorMessage';
import { connection } from './online';
import { abandonable, checkServer, isServerDown, PROBE_MS, READ_MS, RECHECK_MS, SLOW_MS, subscribeServer, watchServer } from './server';

const ORIGIN = 'http://app.test';
const PROBE = `${ORIGIN}/api/v1/config`;
const json = (status = 200) => new Response('{}', { status, headers: { 'Content-Type': 'application/json' } });
const gateway = (status = 503) => new Response('no available server\n', { status, headers: { 'Content-Type': 'text/plain' } });
/** Never answers; only the request's own signal ends it (a server that is switched off). */
const silence: FetchLike = (request) =>
  new Promise((_, reject) => request.signal.addEventListener('abort', () => reject(request.signal.reason as Error), { once: true }));

type Answer = FetchLike | (() => Response);
/** A server whose answers can be changed; the probe answers like the rest unless told otherwise. */
function server(initial: Answer) {
  const state = { answer: initial, probe: null as Answer | null, probes: 0 };
  const send = watchServer(async (request) => {
    if (request.url === PROBE) {
      state.probes++;
      return (state.probe ?? state.answer)(request);
    }
    return state.answer(request);
  }, PROBE);
  const get = () => send(new Request(`${ORIGIN}/api/v1/me`));
  return { state, send, get };
}

let online = true;
let visibility: DocumentVisibilityState = 'visible';

beforeEach(() => {
  vi.useFakeTimers();
  online = true;
  visibility = 'visible';
  vi.spyOn(navigator, 'onLine', 'get').mockImplementation(() => online);
  vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility);
});
afterEach(() => {
  vi.useRealTimers();
});
const settle = () => vi.advanceTimersByTimeAsync(0);

describe('when the server counts as down', () => {
  it('a proxy answer that the probe confirms: down; any answer of the server ends it', async () => {
    const s = server(() => gateway());
    expect((await s.get()).status).toBe(503);
    await settle();
    expect(isServerDown()).toBe(true);
    expect(connection()).toBe('server');
    s.state.answer = () => json(401);
    await s.get();
    expect(isServerDown()).toBe(false);
    expect(connection()).toBe('online');
  });

  it('one lost request is not an outage: the probe is answered', async () => {
    const s = server(() => {
      throw new TypeError('Failed to fetch');
    });
    s.state.probe = () => json();
    await expect(s.get()).rejects.toThrow(TypeError);
    await settle();
    expect(s.state.probes).toBe(1);
    expect(isServerDown()).toBe(false);
  });

  it("the server's own 5xx (the contract's JSON) is an answer; nothing is asked", async () => {
    const s = server(() => json(502));
    for (const status of [500, 502, 503, 504]) {
      s.state.answer = () => json(status);
      await s.get();
    }
    s.state.answer = () => gateway(500);
    await s.get();
    await settle();
    expect(s.state.probes).toBe(0);
    expect(isServerDown()).toBe(false);
  });

  it('no answer at all: asked after SLOW_MS, down after PROBE_MS more, and the waiting read is let go', async () => {
    const s = server(silence);
    const outcome = s.get().then(
      () => 'answered',
      (e: unknown) => e,
    );
    await vi.advanceTimersByTimeAsync(SLOW_MS - 1);
    expect(s.state.probes).toBe(0);
    await vi.advanceTimersByTimeAsync(PROBE_MS);
    expect(isServerDown()).toBe(false);
    await vi.advanceTimersByTimeAsync(1);
    expect(isServerDown()).toBe(true);
    expect(isNetworkError(await outcome)).toBe(true);
  });

  it('slow but alive: the probe is answered, the read goes on, and is given up on after READ_MS', async () => {
    const s = server(silence);
    s.state.probe = () => json();
    let outcome: unknown = 'waiting';
    s.get().catch((e: unknown) => (outcome = e));
    await vi.advanceTimersByTimeAsync(READ_MS - 1);
    expect(outcome).toBe('waiting');
    expect(isServerDown()).toBe(false);
    await vi.advanceTimersByTimeAsync(1);
    expect(isNetworkError(outcome)).toBe(true);
  });

  it('a probe that got no answer while another request did proves nothing', async () => {
    const s = server(silence);
    const checked = checkServer();
    s.state.answer = () => json();
    await s.get();
    await vi.advanceTimersByTimeAsync(PROBE_MS);
    expect(await checked).toBe(true);
    expect(isServerDown()).toBe(false);
  });

  it('a device with no connection says nothing about the server', async () => {
    const s = server(() => {
      throw new TypeError('Failed to fetch');
    });
    online = false;
    await expect(s.get()).rejects.toThrow(TypeError);
    await settle();
    expect(isServerDown()).toBe(false);
    expect(connection()).toBe('offline');
  });

  it('a request the caller gave up itself says nothing either', async () => {
    const s = server(silence);
    const controller = new AbortController();
    const outcome = s.send(new Request(`${ORIGIN}/api/v1/me`, { signal: controller.signal })).catch((e: unknown) => e);
    controller.abort();
    expect(await outcome).toMatchObject({ name: 'AbortError' });
    await settle();
    expect(s.state.probes).toBe(0);
  });
});

describe('while it is down', () => {
  async function takeDown() {
    const s = server(() => gateway());
    await s.get();
    await settle();
    s.state.probes = 0;
    return s;
  }

  it('it is asked again, less and less often, and the first answer is announced once', async () => {
    const s = await takeDown();
    const heard: boolean[] = [];
    const off = subscribeServer(() => heard.push(isServerDown()));
    let asked = 0;
    for (const wait of [...RECHECK_MS, RECHECK_MS.at(-1)!]) {
      await vi.advanceTimersByTimeAsync(wait - 1);
      expect(s.state.probes).toBe(asked);
      await vi.advanceTimersByTimeAsync(1);
      expect(s.state.probes).toBe(++asked);
    }
    s.state.answer = () => json();
    await vi.advanceTimersByTimeAsync(RECHECK_MS.at(-1)!);
    expect(heard).toEqual([false]);
    await vi.advanceTimersByTimeAsync(300_000);
    expect(s.state.probes).toBe(asked + 1);
    off();
  });

  it('a hidden app does not ask; shown again (or reconnected), it asks at once', async () => {
    const s = await takeDown();
    visibility = 'hidden';
    await vi.advanceTimersByTimeAsync(300_000);
    expect(s.state.probes).toBe(1); // the one already scheduled
    visibility = 'visible';
    document.dispatchEvent(new Event('visibilitychange'));
    await settle();
    expect(s.state.probes).toBe(2);
    window.dispatchEvent(new Event('online'));
    await settle();
    expect(s.state.probes).toBe(3);
  });

  it('a failing request does not add probes of its own', async () => {
    const s = await takeDown();
    for (let i = 0; i < 5; i++) await s.get();
    await settle();
    expect(s.state.probes).toBe(0);
  });
});

describe('writes', () => {
  const post = (send: FetchLike, signal?: AbortSignal) => send(new Request(`${ORIGIN}/api/v1/households/1/transactions`, { method: 'POST', body: '{}', signal }));

  it('one that is safe to repeat is let go when the server is found down; any other waits as before', async () => {
    const s = server(silence);
    const safe = abandonable((signal) => post(s.send, signal)).catch((e: unknown) => e);
    let other: unknown = 'waiting';
    post(s.send).catch((e: unknown) => (other = e));
    await vi.advanceTimersByTimeAsync(SLOW_MS + PROBE_MS);
    expect(isNetworkError(await safe)).toBe(true);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(other).toBe('waiting');
  });
});

describe('the error shown', () => {
  it('a proxy answer reads as "no connection to the server"; the contract codes keep their own text', () => {
    for (const status of [502, 503, 504]) {
      const error = toApiError(status, 'no available server');
      expect(isNetworkError(error)).toBe(true);
      expect(errorKey(error)).toBe('error.network');
    }
    const ours = toApiError(502, { error: { code: 'receipt_fetch_failed', message: 'x' } });
    expect(isNetworkError(ours)).toBe(false);
    expect(isNetworkError(toApiError(500, null))).toBe(false);
  });
});
