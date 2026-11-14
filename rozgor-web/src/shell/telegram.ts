import type { TelegramThemeParams, TelegramWebApp } from './telegram-types';

type TokenName =
  | 'page'
  | 'surface'
  | 'surface-muted'
  | 'ink'
  | 'ink-muted'
  | 'line'
  | 'accent'
  | 'accent-ink'
  | 'accent-soft'
  | 'link'
  | 'danger'
  | 'section-title';

/**
 * Maps Telegram theme parameters to the app's semantic tokens. Layout follows Telegram's own
 * "sections" look: the page uses secondary_bg_color, cards use section_bg_color (or bg_color).
 * Missing parameters leave the token unset so the CSS defaults apply.
 */
export function themeTokens(p: TelegramThemeParams): Partial<Record<TokenName, string>> {
  const tokens: Partial<Record<TokenName, string>> = {};
  const set = (name: TokenName, ...candidates: (string | undefined)[]) => {
    const value = candidates.find((c) => typeof c === 'string' && c.length > 0);
    if (value) tokens[name] = value;
  };
  set('page', p.secondary_bg_color, p.bg_color);
  set('surface', p.section_bg_color, p.bg_color);
  set('surface-muted', p.secondary_bg_color, p.bg_color);
  set('ink', p.text_color);
  set('ink-muted', p.subtitle_text_color, p.hint_color);
  set('line', p.section_separator_color, withAlpha(p.hint_color, 0.25));
  set('accent', p.button_color, p.accent_text_color, p.link_color);
  set('accent-ink', p.button_text_color);
  set('accent-soft', withAlpha(p.button_color ?? p.accent_text_color, 0.14));
  set('link', p.link_color, p.accent_text_color);
  set('danger', p.destructive_text_color);
  set('section-title', p.section_header_text_color, p.hint_color);
  return tokens;
}

/** `#rrggbb` + alpha → `rgba(...)`; undefined for anything else. */
export function withAlpha(hex: string | undefined, alpha: number): string | undefined {
  const m = hex ? /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(hex) : null;
  if (!m) return undefined;
  const [r, g, b] = [m[1], m[2], m[3]].map((h) => parseInt(h!, 16));
  return `rgba(${r}, ${g}, ${b}, ${alpha})`;
}

export function applyTelegramTheme(webApp: TelegramWebApp, root: HTMLElement = document.documentElement): void {
  const tokens = themeTokens(webApp.themeParams ?? {});
  for (const [name, value] of Object.entries(tokens)) {
    root.style.setProperty(`--${name}`, value);
  }
  root.style.colorScheme = webApp.colorScheme === 'dark' ? 'dark' : 'light';
  root.dataset.colorScheme = webApp.colorScheme;

  if (webApp.isVersionAtLeast('6.1')) {
    // Keep Telegram's own chrome the same colour as our page background.
    try {
      webApp.setHeaderColor?.('secondary_bg_color');
      webApp.setBackgroundColor?.('secondary_bg_color');
    } catch {
      // Older clients reject some keys; cosmetic only.
    }
  }
}

/** Boots the Telegram shell: ready(), expand(), theme, theme changes. Returns a cleanup function. */
export function initTelegramShell(webApp: TelegramWebApp): () => void {
  const root = document.documentElement;
  root.dataset.shell = 'telegram';
  applyTelegramTheme(webApp, root);
  const onTheme = () => applyTelegramTheme(webApp, root);
  webApp.onEvent('themeChanged', onTheme);
  // Safe-area CSS variables (--tg-safe-area-inset-*, --tg-content-safe-area-inset-*) are set by the
  // SDK itself (Bot API 8.0+); index.css combines them with env(safe-area-inset-*).
  webApp.ready();
  webApp.expand();
  return () => webApp.offEvent('themeChanged', onTheme);
}

export type HapticKind = 'light' | 'medium' | 'success' | 'warning' | 'error' | 'selection';

/** Small haptic helper; a no-op outside Telegram or on clients older than Bot API 6.1. */
export function createHaptics(webApp: TelegramWebApp | null): (kind: HapticKind) => void {
  if (!webApp || !webApp.isVersionAtLeast('6.1')) return () => {};
  return (kind) => {
    try {
      const h = webApp.HapticFeedback;
      if (kind === 'light' || kind === 'medium') h.impactOccurred(kind);
      else if (kind === 'selection') h.selectionChanged();
      else h.notificationOccurred(kind);
    } catch {
      // Haptics are best-effort.
    }
  };
}
