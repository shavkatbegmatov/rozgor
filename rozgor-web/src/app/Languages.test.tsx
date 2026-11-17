import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, screen, within } from '@testing-library/react';
import type { Locale } from '../api/types';
import { App } from './App';
import { createMockFetch } from '../api/mock';
import { saveSnapshot } from '../offline/snapshot';
import { recordingMock, renderWithApp } from '../test/render';

/**
 * The app in each language over the seeded mock, the clock fixed to Sunday 15 November 2026, 12:00
 * in Tashkent. uz-Cyrl is generated from uz at load, ru comes from its lazy pack; the user's language
 * is what the server says (users.locale).
 */
const NOW = new Date('2026-11-15T07:00:00Z');

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

const expected: Record<Locale, { balance: string; month: string; nav: string[]; som: string; days: string[] }> = {
  uz: {
    balance: 'Umumiy balans',
    month: 'Noyabr oyi',
    nav: ['Bosh sahifa', 'Tarix'],
    som: 'soʻm',
    days: ['Bugun', 'Kecha', '13-noyabr, juma', '9-noyabr, dushanba'],
  },
  'uz-Cyrl': {
    balance: 'Умумий баланс',
    month: 'Ноябрь ойи',
    nav: ['Бош саҳифа', 'Тарих'],
    som: 'сўм',
    days: ['Бугун', 'Кеча', '13-ноябрь, жума', '9-ноябрь, душанба'],
  },
  ru: {
    balance: 'Общий баланс',
    month: 'Ноябрь',
    nav: ['Главная', 'История'],
    som: 'сум',
    days: ['Сегодня', 'Вчера', '13 ноября, пятница', '9 ноября, понедельник'],
  },
};

describe('signed out', () => {
  afterEach(() => {
    localStorage.clear();
  });
  // The login screen's main button, in the language it renders in.
  const login = (name: string) => {
    renderWithApp(<App />, createMockFetch({ latencyMs: 0 }));
    return screen.findByRole('button', { name });
  };

  it('a device nobody signed in on: Uzbek, or Russian for a Russian device', async () => {
    expect(await login('Telegram orqali kirish')).toBeInTheDocument();
    cleanup();
    vi.spyOn(navigator, 'language', 'get').mockReturnValue('ru-RU');
    expect(await login('Войти через Telegram')).toBeInTheDocument();
  });

  it('the last signed-in user’s language wins over the device’s', async () => {
    vi.spyOn(navigator, 'language', 'get').mockReturnValue('ru-RU');
    saveSnapshot({
      v: 1, userId: 1, firstName: 'D', locale: 'uz-Cyrl', householdId: 7, householdName: 'Uy', role: 'owner', memberId: 3,
      baseCurrency: 'UZS', timezone: 'Asia/Tashkent', accounts: [], categories: [],
    });
    expect(await login('Телеграм орқали кириш')).toBeInTheDocument();
  });
});

describe.each(Object.entries(expected) as [Locale, (typeof expected)[Locale]][])('the app in %s', (locale, want) => {
  it('home: labels, the month and amounts', async () => {
    renderWithApp(<App />, recordingMock({ locale }).fetch);
    const balance = await screen.findByRole('region', { name: want.balance });
    // "1 250 000 soʻm" (the matcher sees the no-break spaces as spaces): the soʻm's name in the language.
    expect((await within(balance).findAllByText(new RegExp(`\\d ${want.som}$`, 'u'))).length).toBeGreaterThan(0);
    expect(screen.getByText(want.month)).toBeInTheDocument();
    const nav = screen.getByRole('navigation');
    for (const label of want.nav) expect(within(nav).getByRole('link', { name: label })).toBeInTheDocument();
    expect(document.documentElement.lang).toBe(locale);
  });

  it('history: day headings with month and weekday names', async () => {
    renderWithApp(<App />, recordingMock({ locale }).fetch, undefined, '/history');
    for (const day of want.days) expect(await screen.findByRole('heading', { name: day })).toBeInTheDocument();
  });
});
