/**
 * Shell detection, run before React boots.
 *
 * Telegram passes launch parameters in the URL hash (`#tgWebAppData=...&tgWebAppVersion=...`).
 * Its SDK (telegram-web-app.js) merges them into sessionStorage under `__telegram__initParams`
 * (JSON object) so that a reload, or a router that rewrites the hash, keeps the Mini App context.
 * We check the hash first, then the query string (some clients/proxies), then that sessionStorage key.
 */
export type ShellKind = 'telegram' | 'browser';

export interface LaunchInfo {
  shell: ShellKind;
  /** Raw `initData` from the launch parameters, if found. The SDK's WebApp.initData is preferred. */
  initData: string | null;
}

export const TELEGRAM_SESSION_KEY = '__telegram__initParams';

interface LocationLike {
  hash: string;
  search: string;
}

interface SessionStorageLike {
  getItem(key: string): string | null;
}

function fromParams(raw: string): string | null {
  const value = new URLSearchParams(raw.replace(/^[#?]/, '')).get('tgWebAppData');
  return value ? value : null;
}

function fromSession(storage: SessionStorageLike | null): string | null {
  if (!storage) return null;
  try {
    const raw = storage.getItem(TELEGRAM_SESSION_KEY);
    if (!raw) return null;
    const parsed: unknown = JSON.parse(raw);
    if (parsed && typeof parsed === 'object' && 'tgWebAppData' in parsed) {
      const value = parsed.tgWebAppData;
      return typeof value === 'string' && value ? value : null;
    }
  } catch {
    // Storage blocked or malformed JSON: treat as absent.
  }
  return null;
}

export function detectLaunch(location: LocationLike, storage: SessionStorageLike | null): LaunchInfo {
  const initData = fromParams(location.hash) ?? fromParams(location.search) ?? fromSession(storage);
  return { shell: initData ? 'telegram' : 'browser', initData };
}

export function safeSessionStorage(): SessionStorageLike | null {
  try {
    return window.sessionStorage;
  } catch {
    return null;
  }
}
