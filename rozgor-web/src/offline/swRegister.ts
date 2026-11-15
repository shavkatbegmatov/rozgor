import { onControllerChange } from '../sw/logic';
import { setUpdateState } from './swState';

/**
 * Registers the hand-written service worker (dist/sw.js, built by scripts/build-sw.mjs) in
 * production builds only — never in development, in tests or with the mock API. A new version is
 * never forced on the user: it waits until they tap "Yangilash" (applyUpdate). Once a new worker
 * takes control, EVERY tab reacts (onControllerChange): the tab that asked and hidden tabs reload,
 * a visible tab is asked to reload — no tab keeps running old code against the new cache.
 */
let waiting: ServiceWorker | null = null;
let reloadNeeded = false;
let requestedHere = false;
let reloading = false;
const notify = () => setUpdateState(reloadNeeded ? 'reload' : waiting ? 'waiting' : 'none', applyUpdate);

export function shouldRegister(env: { PROD: boolean; MODE: string; VITE_API_MOCK?: string }, nav: Navigator | undefined): boolean {
  return env.PROD && env.MODE !== 'test' && env.VITE_API_MOCK !== '1' && !!nav && 'serviceWorker' in nav;
}

function reloadOnce() {
  if (reloading) return;
  reloading = true;
  window.location.reload();
}

export function registerServiceWorker(): void {
  const env = import.meta.env as { PROD: boolean; MODE: string; VITE_API_MOCK?: string };
  if (!shouldRegister(env, typeof navigator === 'undefined' ? undefined : navigator)) return;
  const container = navigator.serviceWorker;
  const hadController = !!container.controller;
  container.addEventListener('controllerchange', () => {
    const action = onControllerChange({ hadController, requestedHere, hidden: document.visibilityState === 'hidden' });
    if (action === 'reload') reloadOnce();
    else if (action === 'prompt') {
      reloadNeeded = true;
      waiting = null;
      notify();
    }
  });
  document.addEventListener('visibilitychange', () => {
    if (reloadNeeded && document.visibilityState === 'hidden') reloadOnce();
  });
  const go = () => {
    container
      .register('/sw.js', { scope: '/' })
      .then((registration) => {
        const track = (worker: ServiceWorker | null) => {
          if (!worker) return;
          if (worker.state === 'installed' && container.controller) {
            waiting = worker;
            notify();
          }
          worker.addEventListener('statechange', () => {
            if (worker.state === 'installed' && container.controller) {
              waiting = worker;
              notify();
            }
          });
        };
        track(registration.waiting);
        registration.addEventListener('updatefound', () => track(registration.installing));
        document.addEventListener('visibilitychange', () => {
          if (document.visibilityState === 'visible') void registration.update().catch(() => undefined);
        });
      })
      .catch(() => undefined);
  };
  if (document.readyState === 'complete') go();
  else window.addEventListener('load', go, { once: true });
}

/** "Yangilash": the waiting worker takes over, and this tab reloads once it controls the page. */
export function applyUpdate(): void {
  if (reloadNeeded) return reloadOnce();
  const worker = waiting;
  if (!worker) return;
  requestedHere = true;
  worker.postMessage({ type: 'SKIP_WAITING' });
}
