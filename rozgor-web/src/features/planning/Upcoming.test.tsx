import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import type { MockOptions } from '../../api/mock';
import type { UpcomingPayments } from '../../api/types';
import { uz } from '../../i18n/uz';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';
import { uzPlan } from './strings';

/**
 * «Yaqin toʻlovlar» end to end over the seeded mock (api/mockUpcoming.ts), with the clock fixed (Date
 * only) to Sunday 15 November 2026, 12:00 in Tashkent: the summary, the day sections and where each row
 * leads, the window chips, an overdue row of several dues, the roles, the empty, cut and error states,
 * Russian, and the way in from Settings.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const U = { ...uz, ...uzPlan };
type Key = keyof typeof U;
const fill = (key: Key, params: Record<string, string | number> = {}) =>
  Object.entries(params).reduce<string>((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), U[key]);
const soum = (text: string) => `${text} soʻm`;

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

async function open(route = '/upcoming', options: MockOptions = {}, wrap?: (inner: FetchLike) => FetchLike) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  renderWithApp(<App />, wrap ? wrap(mock.fetch) : mock.fetch, undefined, route);
  return { user, mock };
}

const UPCOMING = /\/upcoming$/;
const sectionTitles = () => screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent);
const sectionOf = (title: string) => screen.getByRole('heading', { level: 2, name: title }).closest('section')!;
const rowLink = (name: RegExp) => screen.getByRole('link', { name });

describe('Yaqin toʻlovlar: the seeded household', () => {
  it('30 days: the summary per currency, then overdue, today and each later day', async () => {
    const { mock } = await open();
    expect(await screen.findByRole('heading', { level: 1, name: U['up.title'] })).toBeInTheDocument();
    const summary = await screen.findByRole('region', { name: fill('up.window', { date: '14-dekabr' }) });
    expect(mock.find('GET', UPCOMING)[0]!.query.get('days')).toBe('30');
    expect(within(screen.getByRole('radiogroup', { name: U['up.range'] })).getByRole('radio', { name: U['up.range.30'] })).toBeChecked();

    // Soʻm: out, in, pocket money and the rows without an amount; then dollars (in only).
    const [uzs, usd] = within(summary).getAllByRole('listitem');
    expect(uzs).toHaveTextContent(`${U['up.out']}≈ ${soum('3 534 500')}`);
    expect(uzs).toHaveTextContent(`${U['up.in']}≈ +${soum('1 500 000')}`);
    expect(uzs).toHaveTextContent(`${U['up.transfer']}${soum('250 000')}`);
    expect(uzs).toHaveTextContent(fill('up.unknown', { count: 5 }));
    expect(usd).toHaveTextContent(`${U['up.in']}≈ +300 $`);
    expect(usd).not.toHaveTextContent(U['up.out']);

    expect(sectionTitles().slice(0, 5)).toEqual([U['up.section.overdue'], U['date.today'], '17-noyabr, seshanba', '21-noyabr, shanba', '22-noyabr, yakshanba']);
    expect(screen.getByText(U['up.note'])).toBeInTheDocument();
    expect(screen.queryByText(/roʻyxatga sigʻmadi/)).toBeNull();
  });

  it('each row says what it is and opens the screen where it is paid', async () => {
    await open();
    await screen.findByRole('region', { name: fill('up.window', { date: '14-dekabr' }) });

    const overdue = within(sectionOf(U['up.section.overdue'])).getAllByRole('link');
    expect(overdue.map((l) => l.textContent)).toEqual([
      expect.stringMatching(/^Sherzod/),
      expect.stringMatching(/^Mobil aloqa/),
      expect.stringMatching(/^Internet/),
    ]);
    expect(overdue[0]).toHaveTextContent(`${U['up.kind.debtIn']}7-noyabr · ${fill('up.daysAgo', { days: 8 })}+300 $`);
    expect(overdue[0]!.getAttribute('href')).toMatch(/^\/debts\/\d+$/);
    expect(overdue[1]).toHaveAttribute('href', '/recurring');
    expect(overdue[1]).toHaveTextContent(soum('50 000'));
    expect(overdue[2]!.getAttribute('href')).toMatch(/^\/utilities\/services\/\d+$/);
    expect(overdue[2]).toHaveTextContent(`${U['up.kind.utility']} · Uyimiz`);
    expect(overdue[2]).toHaveTextContent(U['home.upcoming.unknown']);

    const today = within(sectionOf(U['date.today'])).getAllByRole('link');
    expect(today.map((l) => l.textContent?.split(/(?=Kommunal|Qarz|Choʻntak)/)[0])).toEqual(['Sovuq suv', 'Hamkorbank', 'Sardor']);
    expect(today[1]).toHaveTextContent(`${U['up.kind.debtOut']} · Isteʼmol krediti`);
    expect(today[1]).toHaveTextContent(soum('1 450 000'));
    expect(today[2]).toHaveAttribute('href', '/pocket-money');
    expect(today[2]).toHaveTextContent(`${soum('50 000')}${U['up.internal']}`);

    const gap = rowLink(/^Opa-singillar gapi/);
    expect(gap.getAttribute('href')).toMatch(/^\/circles\/\d+\/gaps\/\d+$/);
    expect(gap).toHaveTextContent(`${U['up.kind.gapOut']} · Akamlar · ${fill('up.round', { round: 2 })}`);

    const user = userEvent.setup();
    await user.click(today[1]!);
    expect(await screen.findByRole('heading', { level: 1, name: 'Hamkorbank' })).toBeInTheDocument();
  });

  it('the window chips: 7 days asks the server again and keeps the choice in the URL', async () => {
    const { user, mock } = await open();
    await screen.findByRole('region', { name: fill('up.window', { date: '14-dekabr' }) });
    await user.click(screen.getByRole('radio', { name: U['up.range.7'] }));
    const week = await screen.findByRole('region', { name: fill('up.window', { date: '21-noyabr' }) });
    expect(mock.find('GET', UPCOMING).at(-1)!.query.get('days')).toBe('7');
    expect(within(week).getAllByRole('listitem')[0]).toHaveTextContent(`≈ ${soum('3 300 000')}`);
    expect(screen.queryByRole('heading', { level: 2, name: '22-noyabr, yakshanba' })).toBeNull();
  });

  it('?days=60 from the URL; anything else is 30', async () => {
    const { mock } = await open('/upcoming?days=60');
    await screen.findByRole('region', { name: fill('up.window', { date: '2027-yil 13-yanvar' }) });
    expect(mock.find('GET', UPCOMING)[0]!.query.get('days')).toBe('60');
    expect(screen.getByRole('radio', { name: U['up.range.60'] })).toBeChecked();
    // Our own gap round, at the end of the window: money comes in.
    expect(rowLink(/^Opa-singillar gapi.*3-navbat/)).toHaveTextContent(`${U['up.kind.gapIn']} · ${fill('up.round', { round: 3 })}+${soum('2 000 000')}`);
  });

  it('an overdue row of several dues: how many, what each comes to, and the whole', async () => {
    await open('/upcoming', { upcomingSeed: true });
    await screen.findByRole('region', { name: fill('up.window', { date: '14-dekabr' }) });
    const helper = within(sectionOf(U['up.section.overdue'])).getByRole('link', { name: /^Uy yordamchisi/ });
    expect(helper).toHaveTextContent(`${U['up.kind.recurringOut']} · ${fill('up.count', { count: 2 })}`);
    expect(helper).toHaveTextContent(`6-noyabr · ${fill('up.daysAgo', { days: 9 })}`);
    expect(helper).toHaveTextContent(`${soum('800 000')}${fill('up.each', { count: 2, amount: soum('400 000') })}`);
  });

  it.each(['viewer', 'proxy'] as const)('a %s sees everything but the gap', async (role) => {
    await open('/upcoming', { role });
    // Mobile: overdue since 12 November, and due again on 12 December.
    expect(await screen.findAllByRole('link', { name: /^Mobil aloqa/ })).toHaveLength(2);
    expect(screen.getByRole('link', { name: /^Hamkorbank/ })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: /^Opa-singillar gapi/ })).toBeNull();
  });
});

describe('Yaqin toʻlovlar: fixed answers', () => {
  const answer = (body: unknown, status = 200) => (inner: FetchLike): FetchLike => async (request) =>
    UPCOMING.test(new URL(request.url).pathname) ? jsonResponse(status, body) : inner(request);
  const base: UpcomingPayments = { today: '2026-11-15', through: '2026-12-14', days: 30, items: [], more: 0, currencies: [] };

  it('nothing due: says so for the window and points to the recurring payments', async () => {
    await open('/upcoming', {}, answer(base));
    expect(await screen.findByText(fill('up.empty', { days: 30 }))).toBeInTheDocument();
    expect(screen.getByText(U['up.emptyHint'])).toBeInTheDocument();
    expect(screen.getByRole('link', { name: U['up.emptyAction'] })).toHaveAttribute('href', '/recurring');
    expect(screen.queryByRole('region', { name: /^Bugundan/ })).toBeNull();
  });

  it('more rows than the list holds: says how many are left out', async () => {
    const one: UpcomingPayments = {
      ...base,
      items: [{ kind: 'recurring', id: 1, circleId: null, round: null, title: 'Ijara', detail: null, direction: 'out', currency: 'UZS', dueOn: '2026-11-20', overdue: false, count: 1, amountMinor: 300_000_000 }],
      more: 3,
      currencies: [{ currency: 'UZS', outMinor: 900_000_000, inMinor: 0, transferMinor: 0, unknownCount: 0 }],
    };
    await open('/upcoming', {}, answer(one));
    expect(await screen.findByText(fill('up.more', { count: 3 }))).toBeInTheDocument();
    // The totals are the server's (they count the rows left out too).
    expect(screen.getByRole('region', { name: fill('up.window', { date: '14-dekabr' }) })).toHaveTextContent(`≈ ${soum('9 000 000')}`);
  });

  it('a failed request offers to try again', async () => {
    let fail = true;
    const flaky = (inner: FetchLike): FetchLike => async (request) => {
      if (fail && UPCOMING.test(new URL(request.url).pathname)) {
        fail = false;
        return jsonResponse(500, { error: { code: 'internal', message: 'boom' } });
      }
      return inner(request);
    };
    const { user } = await open('/upcoming', {}, flaky);
    const alert = await screen.findByRole('alert');
    await user.click(within(alert).getByRole('button', { name: uz['common.retry'] }));
    expect(await screen.findByRole('region', { name: fill('up.window', { date: '14-dekabr' }) })).toBeInTheDocument();
  });
});

describe('Yaqin toʻlovlar: the way in and Russian', () => {
  it('Settings → Rejalashtirish → Yaqin toʻlovlar', async () => {
    const { user } = await open('/settings');
    await user.click(await screen.findByRole('link', { name: uz['settings.upcoming'] }));
    expect(await screen.findByRole('heading', { level: 1, name: U['up.title'] })).toBeInTheDocument();
  });

  it('in Russian: the title, the sections and the plurals', async () => {
    await open('/upcoming', { locale: 'ru', upcomingSeed: true });
    expect(await screen.findByRole('heading', { level: 1, name: 'Ближайшие платежи' })).toBeInTheDocument();
    const summary = await screen.findByRole('region', { name: 'С сегодняшнего дня по 14 декабря' });
    expect(summary).toHaveTextContent('ещё у 5 платежей сумма неизвестна');
    await waitFor(() => expect(sectionTitles().slice(0, 3)).toEqual(['Просрочено', 'Сегодня', '17 ноября, вторник']));
    expect(within(sectionOf('Просрочено')).getByRole('link', { name: /^Uy yordamchisi/ })).toHaveTextContent('Регулярный платёж · 2 срока');
  });
});
