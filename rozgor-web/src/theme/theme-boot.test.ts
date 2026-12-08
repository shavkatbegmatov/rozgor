import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { STORAGE_KEYS } from '../lib/storage';
import { TELEGRAM_SESSION_KEY } from '../shell/detect';
import { parseThemePref } from './theme';

/**
 * public/theme-boot.js: the theme on <html> before the first paint. It cannot import anything (a
 * classic script, no build step), so what it shares with the app is checked here: the storage key,
 * the values it accepts, the Telegram session key; and how index.html loads it.
 */
const SOURCE = readFileSync(join(process.cwd(), 'public', 'theme-boot.js'), 'utf8');
const HTML = readFileSync(join(process.cwd(), 'index.html'), 'utf8');
const root = document.documentElement;

/** Runs `source` as a classic script of the page (jsdom executes it in the page's own window). */
function inPage(source: string): void {
  const script = document.createElement('script');
  script.textContent = source;
  document.head.append(script);
  script.remove();
}

/** Runs the file the way the page does. Returns what it threw (an uncaught error of the page). */
function boot(source = SOURCE): unknown[] {
  const errors: unknown[] = [];
  const onError = (event: ErrorEvent) => {
    event.preventDefault(); // reported here, not on the console
    errors.push(event.error ?? event.message);
  };
  window.addEventListener('error', onError);
  inPage(source);
  window.removeEventListener('error', onError);
  return errors;
}

beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  delete root.dataset.theme;
});
afterEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  delete root.dataset.theme;
  window.location.hash = '';
});

describe('theme-boot.js shares the app’s contract', () => {
  it('reads the same storage key as src/theme, and Telegram’s session key as src/shell/detect', () => {
    const literals = [...SOURCE.matchAll(/'([^']*)'/g)].map((m) => m[1]);
    expect(literals).toContain(STORAGE_KEYS.theme);
    expect(literals).toContain(TELEGRAM_SESSION_KEY);
    expect(SOURCE).toMatch(/\bgetItem\('rozgor\.theme'\)/);
  });

  it('is loaded by index.html in <head>, synchronously, before the critical style and the app', () => {
    const head = HTML.slice(0, HTML.indexOf('</head>'));
    const tag = /<script\b[^>]*\bsrc="\/theme-boot\.js"[^>]*><\/script>/.exec(head);
    expect(tag).not.toBeNull();
    expect(tag![0]).not.toMatch(/\b(async|defer|type)\b/);
    expect(tag!.index).toBeLessThan(head.indexOf('<style>'));
    expect(tag!.index).toBeLessThan(HTML.indexOf('type="module"'));
  });

  it('the runner reports what a script throws (so "no errors" below means something)', () => {
    expect(boot('throw new Error("boom")')).toHaveLength(1);
  });
});

describe('theme-boot.js on the page', () => {
  it.each(['light', 'dark'] as const)('a stored %s goes on <html>', (theme) => {
    localStorage.setItem(STORAGE_KEYS.theme, theme);
    expect(boot()).toEqual([]);
    expect(root).toHaveAttribute('data-theme', theme);
  });

  it.each([null, '', 'system', 'Dark', 'auto', '<img src=x onerror=alert(1)>'])('stored %j: no attribute, as the app reads it', (stored) => {
    if (stored !== null) localStorage.setItem(STORAGE_KEYS.theme, stored);
    expect(boot()).toEqual([]);
    expect(root).not.toHaveAttribute('data-theme');
    expect(parseThemePref(stored)).toBe('system');
  });

  it('storage that throws: no attribute and no error', () => {
    localStorage.setItem(STORAGE_KEYS.theme, 'dark');
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new DOMException('The operation is insecure.', 'SecurityError');
    });
    expect(boot()).toEqual([]);
    expect(root).not.toHaveAttribute('data-theme');
  });

  it('storage that cannot even be reached (the window.localStorage getter throws): no attribute and no error', () => {
    localStorage.setItem(STORAGE_KEYS.theme, 'dark');
    // Blocked site data: the getter itself throws. Swapped in the page's own window, where the script runs.
    inPage(`window.__ownStorage = Object.getOwnPropertyDescriptor(window, 'localStorage');
      Object.defineProperty(window, 'localStorage', { configurable: true, get: function () { throw new DOMException('The operation is insecure.', 'SecurityError'); } });`);
    try {
      expect(boot('localStorage.getItem("x")')).toHaveLength(1); // the swap is in place
      expect(boot()).toEqual([]);
      expect(root).not.toHaveAttribute('data-theme');
    } finally {
      inPage(`Object.defineProperty(window, 'localStorage', window.__ownStorage); delete window.__ownStorage;`);
    }
    expect(localStorage.getItem(STORAGE_KEYS.theme)).toBe('dark'); // and restored
  });

  it('a Telegram launch (launch parameters in the URL) is left to Telegram’s theme', () => {
    localStorage.setItem(STORAGE_KEYS.theme, 'dark');
    window.location.hash = '#tgWebAppData=query_id%3DAAH&tgWebAppVersion=8.0&tgWebAppPlatform=ios';
    expect(boot()).toEqual([]);
    expect(root).not.toHaveAttribute('data-theme');
  });

  it('a reloaded Telegram launch (parameters kept by the SDK in sessionStorage) too', () => {
    localStorage.setItem(STORAGE_KEYS.theme, 'dark');
    sessionStorage.setItem(TELEGRAM_SESSION_KEY, JSON.stringify({ tgWebAppData: 'query_id=AAH', tgWebAppVersion: '8.0' }));
    expect(boot()).toEqual([]);
    expect(root).not.toHaveAttribute('data-theme');
  });

  it('a hash that only mentions Telegram is not a launch', () => {
    localStorage.setItem(STORAGE_KEYS.theme, 'dark');
    window.location.hash = '#tgWebAppData=';
    expect(boot()).toEqual([]);
    expect(root).toHaveAttribute('data-theme', 'dark');
  });
});
