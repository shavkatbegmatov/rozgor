import { afterEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import type { MockOptions } from '../../api/mock';
import type { YearSummary } from '../../api/types';
import { uz } from '../../i18n/uz';
import { formatDirected, formatMoney } from '../../lib/money';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';
import { uzPlan } from './strings';

/**
 * «Yil yakuni» end to end over the seeded mock (api/mockPlanning.ts `yearSummary`), with the clock
 * fixed (Date only) per test: the screen, its year switcher, Home's seasonal card and Analytics' row.
 * `yearSeed` gives the household a full previous year to compare with.
 */
const DEC_20 = '2026-12-20T07:00:00Z';
const U = { ...uz, ...uzPlan };
type Key = keyof typeof U;
const fill = (key: Key, params: Record<string, string | number> = {}) =>
  Object.entries(params).reduce<string>((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), U[key]);
/** Text content reads no-break spaces as spaces (formatMoney groups digits with them). */
const plain = (s: string) => s.replace(/\u00a0/g, ' ');

const at = (iso: string) => vi.useFakeTimers({ toFake: ['Date'], now: new Date(iso) });
afterEach(() => {
  vi.useRealTimers();
});

async function open(route: string, options: MockOptions = {}, wrap?: (inner: FetchLike) => FetchLike) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  renderWithApp(<App />, wrap ? wrap(mock.fetch) : mock.fetch, undefined, route);
  return { user, mock };
}

const sectionOf = async (heading: string) => (await screen.findByRole('heading', { name: heading })).closest('section')!;

describe('Yil yakuni: the seeded household', () => {
  it('the current year up to today: totals, the change against last year, the facts and the period', async () => {
    at(DEC_20);
    const { mock } = await open('/analytics/year', { yearSeed: true, secretSeed: true });
    expect(await screen.findByRole('heading', { level: 2, name: '2026' })).toBeInTheDocument();
    const totals = await sectionOf(`${U['year.totals']} · UZS`);
    const request = mock.find('GET', /\/analytics\/year$/)[0]!;
    expect(request.query.get('year')).toBe('2026');
    const summary = request.response as YearSummary;
    const uzs = summary.currencies.find((c) => c.currency === 'UZS')!;

    expect(totals).toHaveTextContent(plain(formatDirected(uzs.incomeMinor, 'UZS', 'in')));
    expect(totals).toHaveTextContent(plain(formatDirected(uzs.expenseMinor, 'UZS', 'out')));
    expect(totals).toHaveTextContent(`${U['year.saved']}${plain(formatMoney(uzs.savedMinor, 'UZS'))}`);
    expect(totals).toHaveTextContent(fill('year.savedShare', { percent: uzs.savedPercent! }));
    // Incomes were a tenth lower last year: the chip says by how much, in words for screen readers too.
    const grew = Number((BigInt(uzs.incomeMinor - uzs.prevIncomeMinor) * 100n) / BigInt(uzs.prevIncomeMinor));
    expect(totals).toHaveTextContent(fill('year.change.up', { percent: grew }));
    expect(totals).toHaveTextContent(fill('year.change.upLabel', { percent: grew }));

    expect(screen.getByText(`1-yanvar – 20-dekabr · ${U['year.toDate']}`)).toBeInTheDocument();
    expect(screen.getByText(U['year.ongoing'])).toBeInTheDocument();
    expect(screen.getByText(fill('year.facts', { days: summary.entryDays, count: summary.transactionCount }))).toBeInTheDocument();
    expect(screen.getByText(fill('year.compared', { year: 2025, period: '1-yanvar – 20-dekabr' }))).toBeInTheDocument();
    // Soʻm and dollars: each in its own block (soʻm, the base currency, first) and a "≈ soʻm" line.
    const headings = screen.getAllByRole('heading', { name: new RegExp(`^${U['year.totals']} · `) }).map((h) => h.textContent);
    expect(headings).toEqual([`${U['year.totals']} · UZS`, `${U['year.totals']} · USD`]);
    await waitFor(() => expect(screen.getByText(new RegExp(`^${U['year.expense']}: ≈ `))).toBeInTheDocument());
  });

  it('the largest categories never show «Sirli xarajat»; the largest expenses open their transaction', async () => {
    at(DEC_20);
    const { mock } = await open('/analytics/year', { yearSeed: true, secretSeed: true });
    const categories = await sectionOf(`${U['year.categories']} · UZS`);
    const uzs = (mock.find('GET', /\/analytics\/year$/)[0]!.response as YearSummary).currencies.find((c) => c.currency === 'UZS')!;
    const items = within(categories).getAllByRole('listitem');
    expect(items).toHaveLength(uzs.categories.length);
    expect(items[0]).toHaveTextContent('Oziq-ovqat');
    expect(items[0]).toHaveTextContent(plain(formatDirected(uzs.categories[0]!.amountMinor, 'UZS', 'out')));
    expect(items[0]).toHaveTextContent(fill('an.count', { count: uzs.categories[0]!.count }));
    expect(categories).not.toHaveTextContent(uz['secret.title']);

    const biggest = await sectionOf(`${U['year.biggest']} · UZS`);
    const links = within(biggest).getAllByRole('link');
    expect(links.map((l) => l.getAttribute('href'))).toEqual(uzs.biggest.map((x) => `/tx/${x.transactionId}`));
    expect(links[0]).toHaveTextContent('toʻyona');
    expect(links[0]).toHaveTextContent('Toʻy va marosimlar · 14-iyun');
    expect(biggest).not.toHaveTextContent(uz['secret.title']);

    const members = await sectionOf(`${U['year.members']} · UZS`);
    expect(within(members).getAllByRole('listitem')).toHaveLength(uzs.members.length);
  });
});

describe('Yil yakuni: the year switcher', () => {
  it('› stops at the current year; ‹ goes back to a whole year', async () => {
    at(DEC_20);
    const { user, mock } = await open('/analytics/year', { yearSeed: true });
    await screen.findByRole('heading', { name: `${U['year.totals']} · UZS` });
    expect(screen.getByRole('button', { name: U['year.next'] })).toBeDisabled();
    await user.click(screen.getByRole('button', { name: U['year.prev'] }));
    expect(await screen.findByRole('heading', { level: 2, name: '2025' })).toBeInTheDocument();
    expect(screen.getByText('1-yanvar – 31-dekabr')).toBeInTheDocument();
    expect(screen.queryByText(U['year.ongoing'])).toBeNull();
    expect(screen.getByRole('button', { name: U['year.next'] })).toBeEnabled();
    await waitFor(() => expect(mock.find('GET', /\/analytics\/year$/).map((r) => r.query.get('year'))).toEqual(['2026', '2025']));
    // 2025 spent more than it earned in the seed: said in words, in the warning tone.
    const totals = await sectionOf(U['year.totals']);
    await waitFor(() => expect(totals).toHaveTextContent(U['year.result']));
    const uzs = (mock.find('GET', /\/analytics\/year$/)[1]!.response as YearSummary).currencies[0]!;
    expect(within(totals).getByText(plain(fill('year.overspent', { amount: formatMoney(-uzs.savedMinor, 'UZS') })))).toHaveClass('text-warning');
    // Nothing recorded a year earlier: no change claimed, one line says why.
    expect(within(totals).queryByText(U['year.change.none'])).toBeNull();
    expect(screen.getByText(fill('year.notComparedWhole', { year: 2024 }))).toBeInTheDocument();
  });

  it('2000 is the first year: ‹ is disabled, and an empty year says so with the switcher still there', async () => {
    at(DEC_20);
    await open('/analytics/year?year=2000');
    expect(await screen.findByText(U['year.empty'])).toBeInTheDocument();
    expect(screen.getByRole('heading', { level: 2, name: '2000' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: U['year.prev'] })).toBeDisabled();
    expect(screen.getByRole('button', { name: U['year.next'] })).toBeEnabled();
    expect(screen.queryByRole('heading', { name: U['year.totals'] })).toBeNull();
  });

  it.each(['?year=2031', '?year=1999', '?year=abc', ''])('%s opens the current year', async (query) => {
    at(DEC_20);
    const { mock } = await open(`/analytics/year${query}`);
    expect(await screen.findByRole('heading', { level: 2, name: '2026' })).toBeInTheDocument();
    await waitFor(() => expect(mock.find('GET', /\/analytics\/year$/).map((r) => r.query.get('year'))).toEqual(['2026']));
  });
});

describe('Yil yakuni: changes and the months (a fixed answer)', () => {
  const OCT_15 = '2026-10-15T07:00:00Z';
  const summary: YearSummary = {
    year: 2026,
    throughDate: '2026-10-15',
    complete: false,
    prevThroughDate: '2025-10-15',
    prevRecorded: true,
    days: 288,
    entryDays: 120,
    transactionCount: 480,
    currencies: [
      {
        currency: 'UZS',
        expenseMinor: 1_200_000_000,
        incomeMinor: 1_000_000_000,
        savedMinor: -200_000_000,
        savedPercent: -20,
        prevExpenseMinor: 1_000_000_000,
        prevIncomeMinor: 0,
        months: Array.from({ length: 12 }, (_, i) => ({
          month: `2026-${String(i + 1).padStart(2, '0')}`,
          expenseMinor: i >= 10 ? 0 : i === 2 ? 300_000_000 : 100_000_000,
          incomeMinor: i >= 10 ? 0 : 100_000_000,
        })),
        categories: [],
        biggest: [],
        members: [],
      },
    ],
  };
  const answer = (body: YearSummary) => (inner: FetchLike): FetchLike => async (request) =>
    /\/analytics\/year$/.test(new URL(request.url).pathname) ? jsonResponse(200, body) : inner(request);
  const fixed = answer(summary);

  it('expense up warns, nothing last year is said in words, an overspent year names the gap', async () => {
    at(OCT_15);
    await open('/analytics/year', {}, fixed);
    const totals = await sectionOf(U['year.totals']);
    const up = within(totals).getByText(fill('year.change.upLabel', { percent: 20 })).parentElement!;
    expect(up).toHaveTextContent(fill('year.change.up', { percent: 20 }));
    expect(up).toHaveClass('text-warning');
    expect(within(totals).getByText(U['year.change.none'])).toBeInTheDocument();
    expect(totals).toHaveTextContent(fill('year.overspent', { amount: '2 000 000 soʻm' }));
    expect(totals).not.toHaveTextContent(U['year.saved']);
    expect(screen.getByText(`1-yanvar – 15-oktabr · ${U['year.toDate']}`)).toBeInTheDocument();
  });

  it('last year recorded only in part: no change anywhere, one line says why', async () => {
    at(OCT_15);
    const category = { categoryId: 1, amountMinor: 1_200_000_000, percent: 100, prevAmountMinor: 1_000_000_000, count: 3 };
    await open('/analytics/year', {}, answer({ ...summary, prevRecorded: false, currencies: [{ ...summary.currencies[0]!, categories: [category] }] }));
    const totals = await sectionOf(U['year.totals']);
    expect(totals).toHaveTextContent('12 000 000 soʻm');
    expect(screen.getByText('2025-yilning shu davri toʻliq yozilmagan, shuning uchun solishtirilmadi.')).toBeInTheDocument();
    await sectionOf(U['year.categories']);
    expect(document.body).not.toHaveTextContent('20%');
    expect(screen.queryByText(U['year.change.none'])).toBeNull();
  });

  it('twelve bars: the busiest month named, the months ahead dimmed, the rest open in Analytics', async () => {
    at(OCT_15);
    await open('/analytics/year', {}, fixed);
    const chart = await sectionOf(U['an.byMonth']);
    // Mid-sentence, so the month is in lower case (as Uzbek and Russian write it).
    expect(chart).toHaveTextContent(fill('year.busiest', { month: 'mart', amount: '3 000 000 soʻm' }));
    const bars = within(chart).getByRole('list', { name: U['an.byMonth'] });
    expect(within(bars).getAllByRole('listitem')).toHaveLength(12);
    const march = within(bars).getByRole('link', {
      name: fill('an.monthBar', { month: 'Mart', expense: formatMoney(300_000_000, 'UZS'), income: formatMoney(100_000_000, 'UZS') }),
    });
    expect(march).toHaveAttribute('href', '/analytics?month=2026-03');
    expect(within(bars).getAllByRole('link')).toHaveLength(10);
    expect(within(bars).getByRole('img', { name: fill('year.monthFuture', { month: 'Noyabr' }) })).toHaveClass('opacity-40');
    expect(chart).toHaveTextContent(U['year.monthHint']);
  });
});

describe('Yil yakuni: where it opens from', () => {
  const card = () => screen.queryByRole('link', { name: /yil yakuni/ });

  it.each([
    ['2026-12-20T07:00:00Z', 'home.year.ongoing'],
    ['2027-01-10T07:00:00Z', 'home.year.done'],
  ] as const)('Home on %s offers 2026', async (iso, hint) => {
    at(iso);
    await open('/');
    const link = await screen.findByRole('link', { name: new RegExp(fill('home.year.title', { year: 2026 })) });
    expect(link).toHaveAttribute('href', '/analytics/year?year=2026');
    expect(link).toHaveTextContent(U[hint]);
  });

  it.each(['2026-12-01T07:00:00Z', '2027-02-05T07:00:00Z'])('Home on %s: out of season, no card', async (iso) => {
    at(iso);
    await open('/');
    await screen.findByRole('region', { name: uz['home.balance'] });
    expect(card()).toBeNull();
  });

  it('a child never sees it', async () => {
    at(DEC_20);
    await open('/', { role: 'child' });
    await screen.findByRole('region', { name: uz['kids.wallet'] });
    expect(card()).toBeNull();
  });

  it('Analytics: a row at the top opens the year (in January, the one just finished)', async () => {
    at(DEC_20);
    const { user } = await open('/analytics');
    const row = await screen.findByRole('link', { name: new RegExp(fill('year.open', { year: 2026 })) });
    expect(row).toHaveAttribute('href', '/analytics/year?year=2026');
    expect(row.compareDocumentPosition(screen.getByRole('radiogroup', { name: U['an.range'] })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    await user.click(row);
    expect(await screen.findByRole('heading', { level: 1, name: U['year.title'] })).toBeInTheDocument();
    expect(screen.getByRole('heading', { level: 2, name: '2026' })).toBeInTheDocument();
  });

  it('Analytics in January offers last year', async () => {
    at('2027-01-10T07:00:00Z');
    await open('/analytics');
    expect(await screen.findByRole('link', { name: new RegExp(fill('year.open', { year: 2026 })) })).toHaveAttribute('href', '/analytics/year?year=2026');
  });
});
