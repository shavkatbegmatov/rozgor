/**
 * Whether the server answers. `navigator.onLine` only knows about the device: with the server down,
 * being deployed (the proxy answers 503) or cut off from the network, the browser still says "online".
 *
 * Every API request goes through `watchServer`. One that fails on the way (no connection, a gateway
 * answer) or gets no answer for SLOW_MS makes us ask the server one plain question (`probe`); only when
 * that fails too is the server "down" — one lost request never is. From then on:
 *   - the app behaves as it does without a connection (online.ts): the short form, the outbox;
 *   - requests still waiting that are safe to repeat are given up on, so no screen hangs on them;
 *   - the server is asked again every few seconds while the app is visible, and at once when it is shown
 *     or the device reconnects. Any answer from it ends the state.
 */
import type { FetchLike } from '../api/client';

export const SLOW_MS = 3_000;
export const PROBE_MS = 5_000;
/** A read that has no answer for this long is given up on even if the server answers others. */
export const READ_MS = 20_000;
export const RECHECK_MS = [5_000, 10_000, 20_000, 30_000] as const;

let probe: ((signal: AbortSignal) => Promise<Response>) | null = null;
let down = false;
/** Answers seen so far: a probe that failed while another request was answered proves nothing. */
let answers = 0;
let attempt = 0;
let timer: ReturnType<typeof setTimeout> | undefined;
let checking: Promise<boolean> | null = null;
const listeners = new Set<() => void>();
const waiting = new Set<(reason: Error) => void>();

export function deviceOnline(): boolean {
  return typeof navigator === 'undefined' || navigator.onLine !== false;
}

export function isServerDown(): boolean {
  return down;
}

export function subscribeServer(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/**
 * An answer from the proxy in front of the server, not from the server itself: its own errors always
 * carry the contract's JSON body (a failed receipt fetch is a 502 of ours, and the server is fine).
 */
export function isGatewayAnswer(response: Response): boolean {
  return response.status >= 502 && response.status <= 504 && !response.headers.get('Content-Type')?.includes('json');
}

function setDown(next: boolean): void {
  if (!next) {
    attempt = 0;
    clearTimeout(timer);
  }
  if (down === next) return;
  down = next;
  if (down) for (const stop of [...waiting]) stop(new TypeError('server unreachable'));
  listeners.forEach((l) => l());
}

function recheckLater(): void {
  clearTimeout(timer);
  // A hidden app does not poll: it asks when it is shown again.
  if (document.visibilityState === 'hidden') return;
  timer = setTimeout(() => void checkServer(), RECHECK_MS[Math.min(attempt++, RECHECK_MS.length - 1)]);
}

/** Asks the server once (one question at a time) and settles the state by the answer. */
export function checkServer(): Promise<boolean> {
  checking ??= (async () => {
    const before = answers;
    const controller = new AbortController();
    const limit = setTimeout(() => controller.abort(), PROBE_MS);
    let ok = false;
    try {
      ok = !!probe && !isGatewayAnswer(await probe(controller.signal));
    } catch {
      // No answer.
    } finally {
      clearTimeout(limit);
      checking = null;
    }
    ok ||= answers !== before;
    // Without a connection on the device nothing is known about the server.
    if (ok || deviceOnline()) setDown(!ok);
    if (down) recheckLater();
    return ok;
  })();
  return checking;
}

/**
 * Runs a request that is safe to repeat (a read; a write with a `clientId`) so that it does not outlive
 * the server: found down, the request is aborted and fails as a network error (TypeError).
 */
export async function abandonable<T>(run: (signal: AbortSignal) => Promise<T>, limitMs?: number): Promise<T> {
  const controller = new AbortController();
  let gaveUp: Error | null = null;
  const stop = (reason: Error) => {
    gaveUp ??= reason;
    controller.abort(reason);
  };
  const limit = limitMs === undefined ? undefined : setTimeout(() => stop(new TypeError('no answer in time')), limitMs);
  waiting.add(stop);
  try {
    return await run(controller.signal);
  } catch (error) {
    throw gaveUp ?? error;
  } finally {
    clearTimeout(limit);
    waiting.delete(stop);
  }
}

/** Safe to send twice whatever happened to the first one. */
function repeatable(request: Request): boolean {
  return request.method === 'GET' || new URL(request.url).pathname === '/api/v1/auth/telegram';
}

function sendAbandonable(fetch: FetchLike, request: Request): Promise<Response> {
  return abandonable(
    (signal) => {
      const controller = new AbortController();
      for (const source of [signal, request.signal]) {
        if (source.aborted) controller.abort(source.reason);
        else source.addEventListener('abort', () => controller.abort(source.reason), { once: true });
      }
      return fetch(new Request(request, { signal: controller.signal }));
    },
    down ? PROBE_MS : READ_MS,
  );
}

let listening = false;
function listenOnce(): void {
  if (listening || typeof window === 'undefined') return;
  listening = true;
  const ask = () => {
    if (!down) return;
    attempt = 0;
    void checkServer();
  };
  window.addEventListener('online', ask);
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible') ask();
  });
}

/** Wraps the API's fetch: every outcome tells something about the server. */
export function watchServer(fetch: FetchLike, probeUrl: string): FetchLike {
  probe = (signal) => fetch(new Request(probeUrl, { signal }));
  listenOnce();
  const failed = () => {
    if (!down) void checkServer();
  };
  return async (request) => {
    const slow = setTimeout(failed, SLOW_MS);
    try {
      const response = await (repeatable(request) ? sendAbandonable(fetch, request) : fetch(request));
      if (isGatewayAnswer(response)) failed();
      else {
        answers++;
        setDown(false);
      }
      return response;
    } catch (error) {
      // The caller gave the request up itself: that says nothing about the server.
      if (!request.signal.aborted) failed();
      throw error;
    } finally {
      clearTimeout(slow);
    }
  };
}

/** Tests only: each one starts with a server nothing is known about. */
export function resetServerState(): void {
  clearTimeout(timer);
  down = false;
  attempt = 0;
  checking = null;
  waiting.clear();
}
