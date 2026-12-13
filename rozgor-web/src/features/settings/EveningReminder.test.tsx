/**
 * Settings → «Kechki eslatma» (`User.eveningReminderHour`) over the seeded mock, and the mock's
 * updateMe validation of the field (as the contract: 0–23 or null).
 */
import { describe, expect, it } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import { createMockFetch, type MockOptions } from '../../api/mock';
import { ruMore } from '../../i18n/ru.more';
import { translit } from '../../i18n/translit';
import { uz } from '../../i18n/uz';
import type { Shell } from '../../shell/ShellContext';
import type { TelegramWebApp } from '../../shell/telegram-types';
import { recordingMock, renderWithApp } from '../../test/render';

const BASE = 'http://localhost';

async function call(fetch: FetchLike, method: string, path: string, body?: unknown) {
  const res = await fetch(new Request(BASE + path, { method, headers: { 'Content-Type': 'application/json' }, body: body === undefined ? undefined : JSON.stringify(body) }));
  return { status: res.status, body: (await res.json()) as Record<string, unknown> };
}

async function openSettings(options: MockOptions = {}, before?: (fetch: FetchLike) => Promise<unknown>, shell?: Shell) {
  const mock = recordingMock(options);
  if (before) await before(mock.fetch);
  const user = userEvent.setup();
  renderWithApp(<App />, mock.fetch, shell, '/settings');
  await screen.findByRole('radiogroup', { name: uz['settings.language'] });
  /** The bodies of the updateMe requests sent from the screen. */
  const patches = () => mock.find('PATCH', /^\/api\/v1\/me$/).map((r) => r.body);
  return { user, patches };
}

const toggle = () => screen.getByRole('switch', { name: uz['settings.eveningSwitch'] });
const hourSelect = () => screen.queryByRole('combobox', { name: uz['settings.eveningHour'] });

describe('Settings: the evening reminder', () => {
  it('is off by default; turning it on sends 21:00 and offers 18:00–23:00', async () => {
    const { user, patches } = await openSettings();
    expect(toggle()).not.toBeChecked();
    expect(toggle()).toHaveAccessibleDescription(uz['settings.eveningAbout']);
    expect(screen.getByText(uz['settings.eveningHint'])).toBeInTheDocument();
    expect(hourSelect()).toBeNull();

    await user.click(toggle());
    await waitFor(() => expect(toggle()).toBeChecked());
    expect(patches()).toEqual([{ eveningReminderHour: 21 }]);
    expect(hourSelect()).toHaveValue('21');
    expect(within(hourSelect()!).getAllByRole('option').map((o) => o.textContent)).toEqual(['18:00', '19:00', '20:00', '21:00', '22:00', '23:00']);
  });

  it('changing the hour sends it; turning it off sends null', async () => {
    const { user, patches } = await openSettings();
    await user.click(toggle());
    await waitFor(() => expect(hourSelect()).not.toBeNull());
    await user.selectOptions(hourSelect()!, '23');
    await waitFor(() => expect(hourSelect()).toHaveValue('23'));
    await waitFor(() => expect(toggle()).toBeEnabled());
    await user.click(toggle());
    await waitFor(() => expect(toggle()).not.toBeChecked());
    expect(patches()).toEqual([{ eveningReminderHour: 21 }, { eveningReminderHour: 23 }, { eveningReminderHour: null }]);
    expect(hourSelect()).toBeNull();
  });

  it('an hour chosen elsewhere (the bot takes any) stays selectable, in order', async () => {
    await openSettings({}, (fetch) => call(fetch, 'PATCH', '/api/v1/me', { eveningReminderHour: 7 }));
    expect(toggle()).toBeChecked();
    expect(hourSelect()).toHaveValue('7');
    expect(within(hourSelect()!).getAllByRole('option').map((o) => o.textContent)).toEqual(['07:00', '18:00', '19:00', '20:00', '21:00', '22:00', '23:00']);
  });

  it('is not shown to someone who records in no household (a viewer only)', async () => {
    await openSettings({ role: 'viewer' });
    expect(screen.queryByRole('switch', { name: uz['settings.eveningSwitch'] })).toBeNull();
    expect(screen.queryByText(uz['settings.evening'])).toBeNull();
  });

  it('a child records into their own wallet: shown', async () => {
    const { user, patches } = await openSettings({ role: 'child' });
    await user.click(toggle());
    await waitFor(() => expect(patches()).toEqual([{ eveningReminderHour: 21 }]));
  });

  it('in the Telegram Mini App too', async () => {
    const webApp = { isVersionAtLeast: () => true, BackButton: { show() {}, hide() {}, onClick() {}, offClick() {} } } as unknown as TelegramWebApp;
    await openSettings({}, undefined, { kind: 'telegram', webApp, haptic: () => {} });
    expect(toggle()).not.toBeChecked();
  });

  it('in Russian, and in Cyrillic Uzbek as the transliterator writes it', () => {
    expect(ruMore['settings.evening']).toBe('Вечернее напоминание');
    expect(translit(uz['settings.evening'])).toBe('Кечки эслатма');
    expect(translit(uz['settings.eveningHint'])).toBe('Вақт минтақангиз бўйича. Ботда: /eslatma.');
  });
});

describe('mock updateMe: eveningReminderHour', () => {
  const user = async (fetch: FetchLike) => ((await call(fetch, 'GET', '/api/v1/me')).body.user as { eveningReminderHour: number | null; locale: string });

  it('0–23 and null are accepted; anything else changes nothing', async () => {
    const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true });
    expect((await user(fetch)).eveningReminderHour).toBeNull();
    for (const hour of [0, 23, null, 20]) {
      const r = await call(fetch, 'PATCH', '/api/v1/me', { eveningReminderHour: hour });
      expect(r.status).toBe(200);
      expect(r.body.eveningReminderHour).toBe(hour);
    }
    for (const hour of [-1, 24]) {
      const r = await call(fetch, 'PATCH', '/api/v1/me', { eveningReminderHour: hour, locale: 'ru' });
      expect(r.status).toBe(422);
      expect(r.body).toMatchObject({ error: { code: 'validation_failed', details: { fields: { eveningReminderHour: 'out_of_range' } } } });
    }
    for (const hour of ['21', 21.5, true]) {
      const r = await call(fetch, 'PATCH', '/api/v1/me', { eveningReminderHour: hour });
      expect(r.status).toBe(400);
      expect(r.body).toMatchObject({ error: { code: 'bad_request' } });
    }
    expect(await user(fetch)).toMatchObject({ eveningReminderHour: 20, locale: 'uz' });
  });
});
