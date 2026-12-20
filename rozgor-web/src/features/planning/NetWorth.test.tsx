import { afterEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import type { MockOptions } from '../../api/mock';
import type { NetWorth, NetWorthMonth, NetWorthPosition } from '../../api/types';
import { uz } from '../../i18n/uz';
import { formatMoney } from '../../lib/money';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';
import { uzPlan } from './strings';

/**
 * «Oila boyligi» end to end over the seeded mock (api/mockNetWorth.ts), with the clock fixed (Date
 * only): today's figure and its changes, the window and currency switches, a bar's month and what it is
 * made of, the empty and error states, Russian, and the row on Analytics.
 */
const DEC_20 = '2026-12-20T07:00:00Z';
const U = { ...uz, ...uzPlan };
type Key = keyof typeof U;
const fill = (key: Key, params: Record<string, string | number> = {}) =>
  Object.entries(params).reduce<string>((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), U[key]);
/** Text content reads no-break spaces as spaces (formatMoney groups digits with them). */
const plain = (s: string) => s.replace(/\u00a0/g, ' ');
const money = (minor: number | bigint, currency = 'UZS') => plain(formatMoney(minor, currency));

const at = (iso: string) => vi.useFakeTimers({ toFake: ['Date'], now: new Date(iso) });
afterEach(() => {
  vi.useRealTimers();
});

async function open(route = '/analytics/net-worth', options: MockOptions = {}, wrap?: (inner: FetchLike) => FetchLike) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  renderWithApp(<App />, wrap ? wrap(mock.fetch) : mock.fetch, undefined, route);
  return { user, mock };
}

const NET_WORTH = /\/analytics\/net-worth$/;
const lastAnswer = (mock: ReturnType<typeof recordingMock>) => mock.find('GET', NET_WORTH).at(-1)!.response as NetWorth;
const positionOf = (m: NetWorthMonth, currency: string) => m.positions.find((p) => p.currency === currency)!;
const bars = () => within(screen.getByRole('group', { name: /^Har oy oxirida/ })).getAllByRole('button');

describe('Oila boyligi: the seeded household', () => {
  it('today per currency with its change since last month-end and since the window’s first month, and ≈ soʻm', async () => {
    at(DEC_20);
    const { mock } = await open();
    expect(await screen.findByRole('heading', { level: 1, name: U['nw.title'] })).toBeInTheDocument();
    const today = await screen.findByRole('region', { name: fill('nw.today', { date: '20-dekabr' }) });
    expect(mock.find('GET', NET_WORTH)[0]!.query.get('months')).toBe('12');
    const nw = lastAnswer(mock);
    expect(nw.currencies).toEqual(['UZS', 'USD']);
    const [now, prev, first] = [nw.months.at(-1)!, nw.months.at(-2)!, nw.months[0]!];

    for (const currency of nw.currencies) expect(today).toHaveTextContent(money(positionOf(now, currency).netMinor, currency));
    // Soʻm: the change since November's end, said in words for screen readers.
    const diff = positionOf(now, 'UZS').netMinor - positionOf(prev, 'UZS').netMinor;
    const amount = money(Math.abs(diff));
    const since = fill('nw.since', { month: 'noyabr' });
    const pct = positionOf(prev, 'UZS').netMinor > 0 ? Number((BigInt(Math.abs(diff)) * 100n) / BigInt(positionOf(prev, 'UZS').netMinor)) : 0;
    const key = (diff > 0 ? 'nw.change.up' : 'nw.change.down') + (pct >= 1 ? 'PercentLabel' : 'Label');
    expect(within(today).getByText(plain(fill(key as Key, { since, amount, percent: pct })))).toHaveClass('sr-only');
    expect(today).toHaveTextContent(since);
    // Since January's end: at the start of the window the household had no dollars yet.
    expect(positionOf(first, 'USD').netMinor).toBe(0);
    expect(today).toHaveTextContent(fill('nw.since', { month: 'yanvar' }));
    // Soʻm and dollars together, at the rate of the point's day.
    expect(today).toHaveTextContent(new RegExp(`≈ .* soʻm — taxminan, Markaziy bank kursi boʻyicha \\(19-dekabr\\)`));
    expect(now.ratesDate).toBe('2026-12-19');
  });

  it('a bar per month: the current one not over yet; choosing one shows what that month-end was made of', async () => {
    at(DEC_20);
    const { user, mock } = await open();
    await screen.findByRole('heading', { name: fill('nw.chart', {}) + ' · UZS' });
    const nw = lastAnswer(mock);
    const list = bars();
    expect(list).toHaveLength(12);
    const current = list.at(-1)!;
    expect(current).toHaveAttribute('aria-pressed', 'true');
    expect(current.getAttribute('aria-label')).toBe(fill('nw.barCurrent', { month: 'Dekabr', amount: formatMoney(positionOf(nw.months.at(-1)!, 'UZS').netMinor, 'UZS') }));
    expect(screen.getByText(fill('nw.legendCurrent', { month: 'Dekabr' }))).toBeInTheDocument();
    // The chosen month (today's by default) and what it is made of, under the chart.
    expect(screen.getByRole('heading', { level: 2, name: fill('nw.today', { date: '20-dekabr' }) })).toBeInTheDocument();

    // November.
    const nov = nw.months.at(-2)!;
    const novUzs = positionOf(nov, 'UZS');
    expect(list.at(-2)!.getAttribute('aria-label')).toBe(fill('nw.bar', { label: 'Noyabr oxirida', amount: formatMoney(novUzs.netMinor, 'UZS') }));
    await user.click(list.at(-2)!);
    expect(list.at(-2)).toHaveAttribute('aria-pressed', 'true');
    expect(list.at(-1)).toHaveAttribute('aria-pressed', 'false');
    expect(await screen.findByRole('heading', { level: 2, name: 'Noyabr oxirida' })).toBeInTheDocument();
    expect(screen.getByText('30-noyabr')).toBeInTheDocument();

    const parts = (await screen.findByRole('heading', { name: `${U['nw.breakdown']} · UZS` })).closest('section')!;
    const rows = within(parts).getAllByRole('listitem');
    const byType = Object.entries(novUzs.byType).filter(([, v]) => v !== 0);
    expect(rows).toHaveLength(byType.length + 3); // types, lent, borrowed, total
    expect(rows[0]).toHaveTextContent(uz['account.type.cash']);
    expect(rows[0]).toHaveTextContent(money(novUzs.byType.cash));
    expect(rows[1]).toHaveTextContent(uz['account.type.card']);
    const lent = rows.find((r) => r.textContent?.includes(U['nw.receivable']))!;
    expect(lent).toHaveTextContent(`+${money(novUzs.receivableMinor)}`);
    const owed = rows.find((r) => r.textContent?.includes(U['nw.payable']))!;
    expect(owed).toHaveTextContent(`\u2212${money(novUzs.payableMinor)}`);
    expect(rows.at(-1)).toHaveTextContent(`${U['nw.net']}${money(novUzs.netMinor)}`);
    // Dollars too, in their own block.
    expect(screen.getByRole('heading', { name: `${U['nw.breakdown']} · USD` })).toBeInTheDocument();

    // ← → move between months and keep the focus on the chosen bar.
    list.at(-2)!.focus();
    await user.keyboard('{ArrowLeft}');
    expect(list.at(-3)).toHaveAttribute('aria-pressed', 'true');
    expect(list.at(-3)).toHaveFocus();
    expect(await screen.findByRole('heading', { level: 2, name: 'Oktabr oxirida' })).toBeInTheDocument();
    await user.keyboard('{End}');
    expect(list.at(-1)).toHaveFocus();
    expect(list.at(-1)).toHaveAttribute('aria-pressed', 'true');
  });

  it('the window: 6, 12 or 24 months; the currency switch redraws the chart', async () => {
    at(DEC_20);
    const { user, mock } = await open();
    await screen.findByRole('heading', { name: `${U['nw.chart']} · UZS` });
    await user.click(screen.getByRole('radio', { name: U['an.range.6'] }));
    await waitFor(() => expect(mock.find('GET', NET_WORTH).at(-1)!.query.get('months')).toBe('6'));
    await waitFor(() => expect(bars()).toHaveLength(6));
    await user.click(screen.getByRole('radio', { name: U['an.range.24'] }));
    await waitFor(() => expect(bars()).toHaveLength(24));
    expect(mock.find('GET', NET_WORTH).at(-1)!.query.get('months')).toBe('24');

    await user.click(within(screen.getByRole('radiogroup', { name: U['nw.currency'] })).getByRole('radio', { name: 'USD' }));
    expect(await screen.findByRole('heading', { name: `${U['nw.chart']} · USD` })).toBeInTheDocument();
    const nw = lastAnswer(mock);
    expect(bars().at(-1)!.getAttribute('aria-label')).toBe(fill('nw.barCurrent', { month: 'Dekabr', amount: formatMoney(positionOf(nw.months.at(-1)!, 'USD').netMinor, 'USD') }));
  });

  it('a child never gets here: Analytics is not theirs', async () => {
    at(DEC_20);
    const { mock } = await open('/', { role: 'child' });
    await screen.findByRole('region', { name: uz['kids.wallet'] });
    expect(mock.find('GET', NET_WORTH)).toHaveLength(0);
  });

  it('Analytics: a row under «Yil yakuni» opens it, without asking the server for it first', async () => {
    at(DEC_20);
    const { user, mock } = await open('/analytics');
    const row = await screen.findByRole('link', { name: new RegExp(U['nw.open']) });
    expect(row).toHaveAttribute('href', '/analytics/net-worth');
    expect(mock.find('GET', NET_WORTH)).toHaveLength(0);
    await user.click(row);
    expect(await screen.findByRole('heading', { level: 1, name: U['nw.title'] })).toBeInTheDocument();
  });
});

// ── Fixed answers ─────────────────────────────────────────────────────────────

const pos = (currency: string, cash: number, over: Partial<NetWorthPosition> = {}): NetWorthPosition => {
  const receivableMinor = over.receivableMinor ?? 0;
  const payableMinor = over.payableMinor ?? 0;
  return {
    currency,
    netMinor: cash + receivableMinor - payableMinor,
    accountsMinor: cash,
    receivableMinor,
    payableMinor,
    byType: { cash, card: 0, deposit: 0, ewallet: 0, other: 0 },
  };
};
const month = (m: string, date: string, positions: NetWorthPosition[], complete = true): NetWorthMonth => ({ month: m, date, complete, ratesDate: null, rates: {}, positions });

const answer = (body: unknown, status = 200) => (inner: FetchLike): FetchLike => async (request) =>
  NET_WORTH.test(new URL(request.url).pathname) ? jsonResponse(status, body) : inner(request);

describe('Oila boyligi: fixed answers', () => {
  it('soʻm alone, in debt in October: a bar below zero, no currency switch and no ≈ soʻm', async () => {
    at(DEC_20);
    const nw: NetWorth = {
      asOf: '2026-12-20',
      currencies: ['UZS'],
      months: [
        month('2026-10', '2026-10-31', [pos('UZS', 100_000_00, { payableMinor: 400_000_00 })]),
        month('2026-11', '2026-11-30', [pos('UZS', 0)]),
        month('2026-12', '2026-12-20', [pos('UZS', 250_000_00)], false),
      ],
    };
    await open('/analytics/net-worth?months=6', {}, answer(nw));
    await screen.findByRole('heading', { name: U['nw.chart'] });
    expect(screen.queryByRole('radiogroup', { name: U['nw.currency'] })).toBeNull();
    expect(screen.queryByText(/— taxminan, Markaziy bank/)).toBeNull();
    const [oct, nov] = bars();
    expect(oct!.getAttribute('aria-label')).toBe(fill('nw.bar', { label: 'Oktabr oxirida', amount: formatMoney(-300_000_00, 'UZS') }));
    expect(nov!.getAttribute('aria-label')).toBe(fill('nw.bar', { label: 'Noyabr oxirida', amount: formatMoney(0, 'UZS') }));
    // Up from a debt: an amount, no percent.
    const today = screen.getByRole('region', { name: fill('nw.today', { date: '20-dekabr' }) });
    expect(within(today).getByText(fill('nw.change.upLabel', { since: fill('nw.since', { month: 'oktabr' }), amount: money(550_000_00) }))).toBeInTheDocument();
    expect(within(today).getByText(fill('nw.change.upLabel', { since: fill('nw.since', { month: 'noyabr' }), amount: money(250_000_00) }))).toBeInTheDocument();
  });

  it('nothing at all yet: says so and points to the accounts', async () => {
    at(DEC_20);
    const empty: NetWorth = {
      asOf: '2026-12-20',
      currencies: [],
      months: [month('2026-11', '2026-11-30', []), month('2026-12', '2026-12-20', [], false)],
    };
    await open('/analytics/net-worth', {}, answer(empty));
    expect(await screen.findByText(U['nw.empty'])).toBeInTheDocument();
    expect(screen.getByText(U['nw.emptyHint'])).toBeInTheDocument();
    expect(screen.getByRole('link', { name: U['nw.emptyAction'] })).toHaveAttribute('href', '/accounts');
    expect(screen.queryByRole('group', { name: /^Har oy oxirida/ })).toBeNull();
  });

  it('a failed request offers to try again', async () => {
    at(DEC_20);
    let fail = true;
    const flaky = (inner: FetchLike): FetchLike => async (request) => {
      if (fail && NET_WORTH.test(new URL(request.url).pathname)) {
        fail = false;
        return jsonResponse(500, { error: { code: 'internal', message: 'boom' } });
      }
      return inner(request);
    };
    const { user } = await open('/analytics/net-worth', {}, flaky);
    const alert = await screen.findByRole('alert');
    await user.click(within(alert).getByRole('button', { name: uz['common.retry'] }));
    expect(await screen.findByRole('region', { name: fill('nw.today', { date: '20-dekabr' }) })).toBeInTheDocument();
  });
});

describe('Oila boyligi in Russian', () => {
  it('the title, the change since the end of November and the breakdown', async () => {
    at(DEC_20);
    await open('/analytics/net-worth', { locale: 'ru' });
    expect(await screen.findByRole('heading', { level: 1, name: 'Капитал семьи' })).toBeInTheDocument();
    expect(await screen.findByRole('region', { name: 'Сегодня, 20 декабря' })).toBeInTheDocument();
    expect(screen.getAllByText('с конца ноября').length).toBeGreaterThan(0);
    const parts = screen.getByRole('heading', { name: 'Из чего складывается · UZS' }).closest('section')!;
    expect(within(parts).getByText('Нам должны')).toBeInTheDocument();
    expect(within(parts).getByText('Наши долги')).toBeInTheDocument();
    expect(within(parts).getByText('Наличные')).toBeInTheDocument();
  });
});
