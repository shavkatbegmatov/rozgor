import { describe, expect, it } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createMockFetch } from '../api/mock';
import { uz } from '../i18n/uz';
import { ruMore } from '../i18n/ru.more';
import { jsonResponse, renderWithApp } from '../test/render';
import { App } from './App';

// Smoke test of every screen against the in-memory mock (the same one `VITE_API_MOCK=1` uses).
describe('App against the mock API', () => {
  it('dev login → onboarding → home → household detail → settings', async () => {
    const user = userEvent.setup();
    renderWithApp(<App />, createMockFetch({ latencyMs: 0 }));

    // Signed out: login screen with the bot flow and the dev form.
    expect(await screen.findByRole('button', { name: uz['login.start'] })).toBeInTheDocument();
    const devForm = screen.getByRole('form', { name: uz['dev.title'] });
    await user.click(within(devForm).getByRole('button', { name: uz['dev.submit'] }));

    // No households yet → onboarding.
    const nameInput = await screen.findByLabelText(uz['household.form.name']);
    await user.type(nameInput, 'Karimovlar');
    await user.click(screen.getByRole('button', { name: uz['household.form.submit'] }));

    // Home: household name as the title, balance of the new household's cash account, tab bar.
    expect(await screen.findByRole('heading', { name: 'Karimovlar' })).toBeInTheDocument();
    expect(await screen.findByText(uz['home.balance'], { selector: 'p' })).toBeInTheDocument();
    const nav = screen.getByRole('navigation', { name: uz['nav.label'] });
    expect(within(nav).getByRole('link', { name: uz['nav.add'] })).toBeInTheDocument();

    // Settings → household detail with the member list and the "siz" badge.
    await user.click(within(nav).getByRole('link', { name: uz['nav.settings'] }));
    await user.click(await screen.findByRole('link', { name: /Karimovlar/ }));
    expect(await screen.findByText(uz['household.me'])).toBeInTheDocument();
    expect(screen.getByRole('button', { name: uz['member.addVirtual'] })).toBeInTheDocument();

    // Back to settings → change language: saved through the API, the Russian pack loads and the
    // screen is redrawn in Russian (the language names stay in their own language).
    await user.click(screen.getByRole('button', { name: uz['common.back'] }));
    expect(await screen.findByText('Versiya 0.1.0-mock')).toBeInTheDocument();
    await user.click(await screen.findByRole('radio', { name: 'Русский' }));
    expect(await screen.findByRole('radio', { name: 'Русский', checked: true })).toBeInTheDocument();
    expect(await screen.findByText('Версия 0.1.0-mock')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: ruMore['settings.title'] })).toBeInTheDocument();
    expect(screen.getByRole('radio', { name: 'Oʻzbekcha' })).toBeInTheDocument();

    // Logout returns to login (signed out: the device's language, Uzbek here).
    await user.click(screen.getByRole('button', { name: ruMore['settings.logout'] }));
    expect(await screen.findByRole('button', { name: uz['login.start'] })).toBeInTheDocument();
  });

  it('bot login shows the match code before the Telegram button; rejected → retry gets a new code', async () => {
    const user = userEvent.setup();
    const codes = ['47', '83'];
    let links = 0;
    const fetch = async (req: Request) => {
      const path = new URL(req.url).pathname;
      if (path === '/api/v1/config') return jsonResponse(200, { version: '0.1.0', botUsername: 'rozgor_bot', devLogin: false });
      if (path === '/api/v1/auth/login-links') {
        const matchCode = codes[links++]!;
        return jsonResponse(201, {
          deepLink: `https://t.me/rozgor_bot?start=login_${matchCode}`,
          matchCode,
          pollToken: `p${matchCode}`,
          expiresAt: new Date(Date.now() + 300_000).toISOString(),
          pollIntervalMs: 500,
        });
      }
      if (path === '/api/v1/auth/login-links/poll') return jsonResponse(200, { status: 'rejected' });
      return jsonResponse(401, { error: { code: 'unauthorized', message: 'x' } });
    };
    renderWithApp(<App />, fetch);

    await user.click(await screen.findByRole('button', { name: uz['login.start'] }));
    const code = await screen.findByText('47');
    expect(code).toHaveTextContent(`${uz['login.matchCodeLabel']} 47`); // screen-reader label + digits
    const button = screen.getByRole('link', { name: uz['login.openTelegram'] });
    const hint = screen.getByText(uz['login.matchHint']);
    expect(code.compareDocumentPosition(button) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(hint.compareDocumentPosition(button) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    expect(await screen.findByText(uz['login.rejected'], undefined, { timeout: 3000 })).toBeInTheDocument();
    expect(screen.getByText(uz['login.rejectedHint'])).toBeInTheDocument();
    expect(screen.queryByText('47')).not.toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: uz['login.again'] }));
    expect(await screen.findByText('83')).toBeInTheDocument();
  });

  it('explains that the bot is not configured when there is no bot and no dev login', async () => {
    const fetch = async (req: Request) =>
      new URL(req.url).pathname === '/api/v1/config'
        ? jsonResponse(200, { version: '0.1.0', botUsername: null, devLogin: false })
        : jsonResponse(401, { error: { code: 'unauthorized', message: 'x' } });
    renderWithApp(<App />, fetch);
    expect(await screen.findByText(uz['login.botMissingBody'])).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: uz['login.start'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('form', { name: uz['dev.title'] })).not.toBeInTheDocument();
  });

  it('Telegram shell: a rejected initData shows the "could not sign in" screen, not Login', async () => {
    const fetch = async () => jsonResponse(401, { error: { code: 'invalid_init_data', message: 'x' } });
    renderWithApp(<App />, fetch, { kind: 'telegram', webApp: null, haptic: () => {} });
    expect(await screen.findByText(uz['auth.failedTitle'])).toBeInTheDocument();
    expect(screen.queryByText(uz['login.title'])).not.toBeInTheDocument();
  });
});
