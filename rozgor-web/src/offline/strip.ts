/**
 * Runs first at boot (main.tsx). Shared text arrives by POST to the service worker now
 * (offline/share.ts); a `text` / `title` in the address bar can only come from an old link or a
 * hand-typed URL, and must never stay there or be read by anything.
 */
/** Query parameters that must never stay in the address bar (shared text from old links). */
const SENSITIVE = ['text', 'title'];

interface LocationLike {
  pathname: string;
  search: string;
  hash: string;
}
interface HistoryLike {
  state: unknown;
  replaceState(data: unknown, unused: string, url?: string): void;
}

/** Runs first at boot, on any route: drops `text` / `title` from the query before anything reads it. */
export function stripSensitiveQuery(location: LocationLike = window.location, history: HistoryLike = window.history): void {
  const params = new URLSearchParams(location.search);
  if (!SENSITIVE.some((k) => params.has(k))) return;
  for (const k of SENSITIVE) params.delete(k);
  const query = params.toString();
  history.replaceState(history.state, '', `${location.pathname}${query ? `?${query}` : ''}${location.hash}`);
}
