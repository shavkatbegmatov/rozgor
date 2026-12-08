import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, screen } from '@testing-library/react';
import { STORAGE_KEYS } from '../lib/storage';
import { THEME_PREFS, applyTheme, getThemePref, parseThemePref, readThemePref, setThemePref, startTheme, useThemePref, type ThemePref } from './theme';

/** index.html's theme-color metas, exactly as the page has them. */
const META_TAGS = readFileSync(join(process.cwd(), 'index.html'), 'utf8').match(/<meta name="theme-color"[^>]*>/g) ?? [];
const LIGHT = '#f6f3ec';
const DARK = '#151816';
const LIGHT_MEDIA = '(prefers-color-scheme: light)';
const DARK_MEDIA = '(prefers-color-scheme: dark)';

const root = document.documentElement;
/** Each theme-color meta as [media, colour]. */
const chrome = () => [...document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]')].map((m) => [m.getAttribute('media'), m.content]);
const otherTab = (key: string | null) => window.dispatchEvent(new StorageEvent('storage', { key }));
const throwing = () => {
  throw new DOMException('The operation is insecure.', 'SecurityError');
};

let stop: () => void = () => {};

beforeEach(() => {
  localStorage.clear();
  delete root.dataset.theme;
  document.head.querySelectorAll('meta[name="theme-color"]').forEach((m) => m.remove());
  document.head.insertAdjacentHTML('beforeend', META_TAGS.join(''));
});
afterEach(() => {
  stop();
  stop = () => {};
  vi.restoreAllMocks();
  setThemePref('system');
  localStorage.clear();
});

describe('the choice on this device', () => {
  it('index.html has the media-driven pair this module works with', () => {
    expect(chrome()).toEqual([
      [LIGHT_MEDIA, LIGHT],
      [DARK_MEDIA, DARK],
    ]);
  });

  it('only an explicit light or dark counts; anything else is the system’s', () => {
    expect(['light', 'dark', 'system', null, undefined, '', 'Dark', ' dark', 'auto', '"dark"', 1].map(parseThemePref)).toEqual([
      'light',
      'dark',
      ...Array<ThemePref>(9).fill('system'),
    ]);
    localStorage.setItem(STORAGE_KEYS.theme, 'dark');
    expect(readThemePref()).toBe('dark');
    localStorage.setItem(STORAGE_KEYS.theme, '{"theme":"dark"}');
    expect(readThemePref()).toBe('system');
  });

  it('is stored under its key; the system’s is no entry at all', () => {
    setThemePref('dark');
    expect(localStorage.getItem(STORAGE_KEYS.theme)).toBe('dark');
    setThemePref('light');
    expect(localStorage.getItem(STORAGE_KEYS.theme)).toBe('light');
    setThemePref('system');
    expect(localStorage.getItem(STORAGE_KEYS.theme)).toBeNull();
  });

  it('storage that throws: nothing is stored, but the choice holds on this page', () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(throwing);
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(throwing);
    expect(readThemePref()).toBe('system');
    setThemePref('dark');
    expect(getThemePref()).toBe('dark');
    expect(root).toHaveAttribute('data-theme', 'dark');
  });
});

describe('applyTheme', () => {
  it.each([
    ['system', null, [LIGHT, DARK]],
    ['light', 'light', [LIGHT, LIGHT]],
    ['dark', 'dark', [DARK, DARK]],
  ] as const)('%s: data-theme %s, the browser chrome %j', (pref, attribute, colours) => {
    applyTheme(pref);
    expect(root.getAttribute('data-theme')).toBe(attribute);
    // Only the colours change: the media pair stays, so "system" is media-driven again.
    expect(chrome()).toEqual([
      [LIGHT_MEDIA, colours[0]],
      [DARK_MEDIA, colours[1]],
    ]);
  });

  it('a change lands with transitions off: the switching mark is on while styles are flushed, and gone after', () => {
    const during: Array<[string | null, boolean]> = [];
    const flush = vi.spyOn(window, 'getComputedStyle').mockImplementation(() => {
      during.push([root.getAttribute('data-theme'), root.hasAttribute('data-theme-switching')]);
      return { colorScheme: 'dark' } as CSSStyleDeclaration;
    });
    applyTheme('dark');
    expect(during).toEqual([['dark', true]]);
    expect(root.hasAttribute('data-theme-switching')).toBe(false);

    // The same theme again changes nothing on the page: no mark, no flush.
    applyTheme('dark');
    expect(flush).toHaveBeenCalledTimes(1);

    applyTheme('system');
    expect(during[1]).toEqual([null, true]);
    expect(root.hasAttribute('data-theme-switching')).toBe(false);
  });

  it('from one explicit theme to the other and back to the system: each meta gets its own colour again', () => {
    applyTheme('dark');
    applyTheme('light');
    expect(chrome().map(([, c]) => c)).toEqual([LIGHT, LIGHT]);
    applyTheme('dark');
    applyTheme('system');
    expect(chrome()).toEqual([
      [LIGHT_MEDIA, LIGHT],
      [DARK_MEDIA, DARK],
    ]);
    expect(root).not.toHaveAttribute('data-theme');
  });
});

describe('startTheme', () => {
  it('browser shell: the stored choice goes on the page', () => {
    localStorage.setItem(STORAGE_KEYS.theme, 'dark');
    stop = startTheme('browser');
    expect(root).toHaveAttribute('data-theme', 'dark');
    expect(chrome().map(([, c]) => c)).toEqual([DARK, DARK]);
    expect(getThemePref()).toBe('dark');
  });

  it('Telegram shell: a stored choice never reaches the page, and other tabs are not followed', () => {
    localStorage.setItem(STORAGE_KEYS.theme, 'dark');
    root.dataset.theme = 'dark'; // as if theme-boot.js had not recognised the launch
    stop = startTheme('telegram');
    expect(root).not.toHaveAttribute('data-theme');
    expect(chrome()).toEqual([
      [LIGHT_MEDIA, LIGHT],
      [DARK_MEDIA, DARK],
    ]);
    localStorage.setItem(STORAGE_KEYS.theme, 'light');
    otherTab(STORAGE_KEYS.theme);
    expect(root).not.toHaveAttribute('data-theme');
  });

  it('a choice made in another tab is followed here, a cleared storage too; other keys are not', () => {
    stop = startTheme('browser');
    localStorage.setItem(STORAGE_KEYS.theme, 'light');
    otherTab(STORAGE_KEYS.theme);
    expect(root).toHaveAttribute('data-theme', 'light');
    expect(getThemePref()).toBe('light');

    localStorage.setItem(STORAGE_KEYS.theme, 'dark'); // no event for it yet
    otherTab(STORAGE_KEYS.householdId);
    expect(root).toHaveAttribute('data-theme', 'light');

    localStorage.clear();
    otherTab(null);
    expect(root).not.toHaveAttribute('data-theme');
    expect(getThemePref()).toBe('system');
  });

  it('its cleanup stops following other tabs', () => {
    stop = startTheme('browser');
    stop();
    localStorage.setItem(STORAGE_KEYS.theme, 'dark');
    otherTab(STORAGE_KEYS.theme);
    expect(root).not.toHaveAttribute('data-theme');
  });
});

describe('useThemePref', () => {
  function Probe({ name }: { name: string }) {
    return <output aria-label={name}>{useThemePref()}</output>;
  }

  it('every component shows the same choice and follows a change, made here or in another tab', () => {
    stop = startTheme('browser');
    render(
      <>
        <Probe name="settings" />
        <Probe name="expert" />
      </>,
    );
    const shown = () => ['settings', 'expert'].map((name) => screen.getByRole('status', { name }).textContent);
    expect(shown()).toEqual(['system', 'system']);
    act(() => setThemePref('dark'));
    expect(shown()).toEqual(['dark', 'dark']);
    act(() => {
      localStorage.setItem(STORAGE_KEYS.theme, 'light');
      otherTab(STORAGE_KEYS.theme);
    });
    expect(shown()).toEqual(['light', 'light']);
  });

  it('offers the three choices, the system’s first', () => {
    expect(THEME_PREFS).toEqual(['system', 'light', 'dark']);
  });
});
