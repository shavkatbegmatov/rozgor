/**
 * A bank message shared to the installed app. The manifest's `share_target` POSTs it to
 * `/share-target`; the service worker (src/sw/logic.ts) keeps it in its memory only and redirects to
 * `/tx/bank?shared=1`; the bank screen then asks the worker for it, once, over a MessageChannel.
 * The text is never in a URL, in storage or in a request other than the parse call. Without a
 * worker in control there is no share target to use (the bank screen offers the paste box).
 */

export const SHARED_FLAG = 'shared';

interface WorkerLike {
  postMessage(message: unknown, transfer: Transferable[]): void;
}

/** Asks the controlling service worker for the text it was given (it forgets it on answering). */
export function takeSharedText(worker: WorkerLike | null | undefined = typeof navigator === 'undefined' ? null : navigator.serviceWorker?.controller, timeoutMs = 1500): Promise<string | null> {
  if (!worker) return Promise.resolve(null);
  return new Promise((resolve) => {
    const channel = new MessageChannel();
    const timer = setTimeout(() => {
      channel.port1.close();
      resolve(null);
    }, timeoutMs);
    channel.port1.onmessage = (event: MessageEvent<{ text?: unknown }>) => {
      clearTimeout(timer);
      channel.port1.close();
      const text = event.data?.text;
      resolve(typeof text === 'string' && text.trim() ? text.slice(0, 2000) : null);
    };
    worker.postMessage({ type: 'TAKE_SHARE' }, [channel.port2]);
  });
}
