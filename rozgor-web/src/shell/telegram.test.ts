import { describe, expect, it, vi } from 'vitest';
import { applyTelegramTheme, createHaptics, themeTokens } from './telegram';
import type { TelegramWebApp } from './telegram-types';

describe('themeTokens', () => {
  it('maps Telegram theme params to semantic tokens', () => {
    const tokens = themeTokens({
      bg_color: '#ffffff',
      secondary_bg_color: '#f0f0f0',
      section_bg_color: '#fafafa',
      text_color: '#000000',
      hint_color: '#999999',
      button_color: '#2481cc',
      button_text_color: '#ffffff',
      destructive_text_color: '#ff3b30',
    });
    expect(tokens).toMatchObject({
      page: '#f0f0f0',
      surface: '#fafafa',
      ink: '#000000',
      'ink-muted': '#999999',
      accent: '#2481cc',
      'accent-ink': '#ffffff',
      'accent-soft': 'rgba(36, 129, 204, 0.14)',
      danger: '#ff3b30',
      line: 'rgba(153, 153, 153, 0.25)',
    });
  });

  it('leaves tokens unset when Telegram does not provide them (older clients)', () => {
    expect(themeTokens({ bg_color: '#111111' })).toEqual({ page: '#111111', surface: '#111111', 'surface-muted': '#111111' });
  });
});

function fakeWebApp(overrides: Partial<TelegramWebApp> = {}): TelegramWebApp {
  return {
    initData: '',
    version: '8.0',
    platform: 'ios',
    colorScheme: 'dark',
    themeParams: { bg_color: '#17212b', text_color: '#f5f5f5' },
    isExpanded: true,
    BackButton: { isVisible: false, show: vi.fn(), hide: vi.fn(), onClick: vi.fn(), offClick: vi.fn() },
    HapticFeedback: { impactOccurred: vi.fn(), notificationOccurred: vi.fn(), selectionChanged: vi.fn() },
    ready: vi.fn(),
    expand: vi.fn(),
    close: vi.fn(),
    isVersionAtLeast: () => true,
    setHeaderColor: vi.fn(),
    setBackgroundColor: vi.fn(),
    onEvent: vi.fn(),
    offEvent: vi.fn(),
    ...overrides,
  };
}

describe('applyTelegramTheme / haptics', () => {
  it('writes CSS variables on the root element', () => {
    const root = document.createElement('div');
    applyTelegramTheme(fakeWebApp(), root);
    expect(root.style.getPropertyValue('--page')).toBe('#17212b');
    expect(root.style.getPropertyValue('--ink')).toBe('#f5f5f5');
    expect(root.dataset.colorScheme).toBe('dark');
  });

  it('haptics are a no-op without Telegram and route to HapticFeedback inside it', () => {
    expect(() => createHaptics(null)('success')).not.toThrow();
    const webApp = fakeWebApp();
    const haptic = createHaptics(webApp);
    haptic('success');
    haptic('light');
    expect(webApp.HapticFeedback.notificationOccurred).toHaveBeenCalledWith('success');
    expect(webApp.HapticFeedback.impactOccurred).toHaveBeenCalledWith('light');
  });
});
