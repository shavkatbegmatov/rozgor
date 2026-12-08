/**
 * The colour theme of the browser / PWA shell on this device: the system's, or always light or dark.
 *
 *   - A device preference, not user data: localStorage (STORAGE_KEYS.theme), never the server. Logout
 *     leaves it, so the login screen keeps it too.
 *   - On the page it is `<html data-theme="light|dark">`; "system" leaves the attribute off and the
 *     prefers-color-scheme media query decides (index.css: the palettes; index.html: the splash).
 *     The theme-color metas follow it, for the browser's own chrome.
 *   - public/theme-boot.js sets the attribute before the first paint (the entry chunk comes too late
 *     for that); startTheme() takes over when the app boots.
 *   - The Telegram Mini App never uses it: there the theme is Telegram's (src/shell/telegram.ts), the
 *     palette rules skip `data-shell='telegram'`, and no picker is shown.
 */
import { useSyncExternalStore } from 'react';
import { STORAGE_KEYS, storageGet, storageRemove, storageSet } from '../lib/storage';
import type { ShellKind } from '../shell/detect';

export type ThemePref = 'system' | 'light' | 'dark';
export const THEME_PREFS: readonly ThemePref[] = ['system', 'light', 'dark'];

/** A stored value, read defensively: anything but an explicit light or dark is the system's. */
export function parseThemePref(raw: unknown): ThemePref {
  return raw === 'light' || raw === 'dark' ? raw : 'system';
}

export function readThemePref(): ThemePref {
  return parseThemePref(storageGet('local', STORAGE_KEYS.theme));
}

// ── On the page ─────────────────────────────────────────────────────────────

/** index.html's own colour of each theme-color meta, kept from before the first change. */
const ownColor = new WeakMap<HTMLMetaElement, string>();

const schemeOf = (meta: HTMLMetaElement) => /prefers-color-scheme:\s*(light|dark)/.exec(meta.getAttribute('media') ?? '')?.[1];

/**
 * The browser's chrome (address bar, PWA title bar) takes its colour from index.html's theme-color
 * metas, one per prefers-color-scheme. An explicit choice gives every one of them the chosen scheme's
 * colour, so whichever matches shows it; "system" gives each its own back. Only `content` changes:
 * the colours stay index.html's and the media pair is never rewritten.
 */
function applyThemeColor(pref: ThemePref, doc: Document): void {
  const metas = [...doc.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]')];
  for (const meta of metas) if (!ownColor.has(meta)) ownColor.set(meta, meta.content);
  const chosen = pref === 'system' ? undefined : metas.find((meta) => schemeOf(meta) === pref);
  for (const meta of metas) meta.content = ownColor.get(chosen ?? meta) ?? meta.content;
}

/**
 * Puts `pref` on the page: the attribute index.css reads (with it `color-scheme`), and the chrome's
 * colour. A change of theme lands with transitions off (index.css, `data-theme-switching`): buttons
 * and links animate their colours, and would otherwise trail the rest of the page by that animation.
 */
export function applyTheme(pref: ThemePref, doc: Document = document): void {
  const root = doc.documentElement;
  const attribute = pref === 'system' ? undefined : pref;
  if (root.dataset.theme !== attribute) {
    root.dataset.themeSwitching = '';
    if (attribute) root.dataset.theme = attribute;
    else delete root.dataset.theme;
    // Styles are flushed while transitions are off, so the new colours are simply there; after
    // that nothing is left to animate.
    void doc.defaultView?.getComputedStyle(root).colorScheme;
    delete root.dataset.themeSwitching;
  }
  applyThemeColor(pref, doc);
}

// ── The store ───────────────────────────────────────────────────────────────

/** The choice in memory: where storage is blocked it still holds for as long as the page is open. */
let current: ThemePref | null = null;
const listeners = new Set<() => void>();

function update(pref: ThemePref, doc: Document): void {
  current = pref;
  applyTheme(pref, doc);
  listeners.forEach((listener) => listener());
}

export function getThemePref(): ThemePref {
  return (current ??= readThemePref());
}

/** Chooses the theme on this device: stored (the system's is the absence of a choice) and applied. */
export function setThemePref(pref: ThemePref): void {
  if (pref === 'system') storageRemove('local', STORAGE_KEYS.theme);
  else storageSet('local', STORAGE_KEYS.theme, pref);
  update(pref, document);
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/** This device's choice, the same in every component that shows it (Settings, expert mode). */
export function useThemePref(): ThemePref {
  return useSyncExternalStore(subscribe, getThemePref, getThemePref);
}

/**
 * Boot (main.tsx). The browser shell: this device's choice on the page, and a choice made in another
 * open tab followed here. The Telegram Mini App follows Telegram: whatever this device stored is taken
 * off the page (theme-boot.js skips Telegram launches, this covers what it cannot see) and nothing is
 * listened to.
 */
export function startTheme(shell: ShellKind, win: Window = window): () => void {
  const doc = win.document;
  if (shell === 'telegram') {
    applyTheme('system', doc);
    return () => {};
  }
  update(readThemePref(), doc);
  const onStorage = (event: StorageEvent) => {
    // `null`: another tab cleared the whole storage, the choice with it.
    if (event.key === STORAGE_KEYS.theme || event.key === null) update(readThemePref(), doc);
  };
  win.addEventListener('storage', onStorage);
  return () => win.removeEventListener('storage', onStorage);
}
