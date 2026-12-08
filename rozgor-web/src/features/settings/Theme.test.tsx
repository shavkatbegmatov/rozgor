import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { translit } from '../../i18n/translit';
import { uz } from '../../i18n/uz';
import { ruMore } from '../../i18n/ru.more';
import { STORAGE_KEYS } from '../../lib/storage';
import type { Shell } from '../../shell/ShellContext';
import type { TelegramWebApp } from '../../shell/telegram-types';
import { setThemePref } from '../../theme/theme';
import { recordingMock, renderWithApp } from '../../test/render';

/** Settings → "Mavzu": this device's colour theme (src/theme), over the seeded mock. */
const root = document.documentElement;

async function openSettings(shell?: Shell) {
  const user = userEvent.setup();
  renderWithApp(<App />, recordingMock().fetch, shell, '/settings');
  await screen.findByRole('radiogroup', { name: uz['settings.language'] });
  return user;
}
const themeGroup = () => screen.getByRole('radiogroup', { name: uz['settings.theme'] });
const option = (key: 'settings.theme.system' | 'settings.theme.light' | 'settings.theme.dark') => within(themeGroup()).getByRole('radio', { name: uz[key] });

beforeEach(() => {
  localStorage.clear();
});
afterEach(() => {
  setThemePref('system');
  localStorage.clear();
});

describe('Settings: the theme on this device', () => {
  it('three choices, the system’s by default, and the note that it stays on this device', async () => {
    await openSettings();
    expect(within(themeGroup()).getAllByRole('radio').map((r) => r.textContent)).toEqual([
      uz['settings.theme.system'],
      uz['settings.theme.light'],
      uz['settings.theme.dark'],
    ]);
    expect(option('settings.theme.system')).toBeChecked();
    expect(screen.getByText(uz['settings.themeHint'])).toBeInTheDocument();
    expect(root).not.toHaveAttribute('data-theme');
  });

  it('a choice goes on the page and into this device’s storage; the system’s takes both off again', async () => {
    const user = await openSettings();
    await user.click(option('settings.theme.dark'));
    expect(root).toHaveAttribute('data-theme', 'dark');
    expect(localStorage.getItem(STORAGE_KEYS.theme)).toBe('dark');
    expect(option('settings.theme.dark')).toBeChecked();
    expect(option('settings.theme.system')).not.toBeChecked();

    await user.click(option('settings.theme.light'));
    expect(root).toHaveAttribute('data-theme', 'light');
    expect(localStorage.getItem(STORAGE_KEYS.theme)).toBe('light');

    await user.click(option('settings.theme.system'));
    expect(root).not.toHaveAttribute('data-theme');
    expect(localStorage.getItem(STORAGE_KEYS.theme)).toBeNull();
  });

  it('is a device preference: logout leaves it, and the login screen keeps showing it', async () => {
    const user = await openSettings();
    await user.click(option('settings.theme.dark'));
    await user.click(screen.getByRole('button', { name: uz['settings.logout'] }));
    expect(await screen.findByRole('button', { name: uz['login.start'] })).toBeInTheDocument();
    expect(localStorage.getItem(STORAGE_KEYS.theme)).toBe('dark');
    expect(root).toHaveAttribute('data-theme', 'dark');
  });

  it('is not offered in the Telegram Mini App, which follows Telegram’s theme', async () => {
    const webApp = { isVersionAtLeast: () => true, BackButton: { show() {}, hide() {}, onClick() {}, offClick() {} } } as unknown as TelegramWebApp;
    await openSettings({ kind: 'telegram', webApp, haptic: () => {} });
    expect(screen.queryByRole('radiogroup', { name: uz['settings.theme'] })).toBeNull();
    expect(screen.queryByText(uz['settings.themeHint'])).toBeNull();
  });

  it('in Russian, and in Cyrillic Uzbek as the transliterator writes it', async () => {
    expect([ruMore['settings.theme'], ruMore['settings.theme.system'], ruMore['settings.theme.light'], ruMore['settings.theme.dark']]).toEqual([
      'Тема',
      'Как в системе',
      'Светлая',
      'Тёмная',
    ]);
    const keys = ['settings.theme', 'settings.theme.system', 'settings.theme.light', 'settings.theme.dark', 'settings.themeHint'] as const;
    expect(keys.map((k) => translit(uz[k]))).toEqual(['Мавзу', 'Тизимдагидек', 'Ёруғ', 'Қоронғи', 'Танлов фақат шу қурилмада сақланади.']);
  });
});
