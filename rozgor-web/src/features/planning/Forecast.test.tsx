import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import type { MockOptions } from '../../api/mock';
import type { ForecastCurrency, SpendingForecast } from '../../api/types';
import { uz } from '../../i18n/uz';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';
import { uzUtil } from '../utilities/strings';
import { uzPlan } from './strings';

/**
 * «Oy oxiri prognozi» on Home and on the Budgets screen, over the seeded mock with the clock fixed at
 * 15 November 2026, 12:00 in Tashkent. The mock then forecasts UZS on the history basis: 5 469 500 soʻm
 * spent, ≈ 380 604 soʻm a day for the 15 days left (≈ 5 709 064), known payments 850 000 soʻm (the
 * mobile and kindergarten rules) with three open bills of unknown amount — ≈ 12 028 564 soʻm, past the
 * 8 752 000 soʻm overall limit by ≈ 3 276 564.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const U = { ...uz, ...uzPlan, ...uzUtil };
type Key = keyof typeof U;
const fill = (key: Key, params: Record<string, string | number> = {}) =>
  Object.entries(params).reduce<string>((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), U[key]);

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

async function open(route: string, options: MockOptions = {}, wrap?: (inner: FetchLike) => FetchLike) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  renderWithApp(<App />, wrap ? wrap(mock.fetch) : mock.fetch, undefined, route);
  return { user, mock };
}

const override =
  (method: string, pattern: RegExp, respond: (request: Request) => Response | Promise<Response>) =>
  (inner: FetchLike): FetchLike =>
  async (request) =>
    request.method === method && pattern.test(new URL(request.url).pathname) ? respond(request) : inner(request);
const both = (...wraps: ((inner: FetchLike) => FetchLike)[]) => (inner: FetchLike) => wraps.reduceRight((acc, w) => w(acc), inner);

const FORECAST = /\/budgets\/forecast$/;
const budgetsWith = (items: unknown[]) => override('GET', /\/budgets$/, () => jsonResponse(200, { month: '2026-11', items }));
const forecastWith = (over: Partial<SpendingForecast>) =>
  override('GET', FORECAST, () => jsonResponse(200, { month: '2026-11', today: '2026-11-15', daysInMonth: 30, daysLeft: 15, currencies: [], ...over }));

const currency = (over: Partial<ForecastCurrency> = {}): ForecastCurrency => ({
  currency: 'UZS',
  basis: 'history',
  historyDays: 92,
  spentMinor: 0,
  dailyPaceMinor: 0,
  paceMinor: 0,
  upcomingMinor: 0,
  upcomingCount: 0,
  unknownCount: 0,
  upcoming: [],
  oneOffMinor: 0,
  oneOffCount: 0,
  projectedMinor: 0,
  budgetMinor: null,
  ...over,
});
const overall = (over: Record<string, unknown>) => ({
  id: 900,
  categoryId: null,
  currency: 'UZS',
  amountMinor: 2_000_000_000,
  alertPercent: 80,
  archived: false,
  spentMinor: 546_950_000,
  remainingMinor: 1_453_050_000,
  percent: 27,
  safeToSpendTodayMinor: 90_815_625,
  ...over,
});

describe('Home: the forecast under the limit', () => {
  it('past the limit: by how much, in red, and the projection drawn as a pale extension of the bar', async () => {
    await open('/');
    const card = await screen.findByRole('region', { name: U['home.safe.label'] });
    await waitFor(() =>
      expect(card).toHaveTextContent(
        `${fill('home.forecast.line', { amount: '12 028 564 soʻm' })} · ${fill('home.forecast.over', { amount: '3 276 564 soʻm' })}`,
      ),
    );
    expect(within(card).getByText(fill('home.forecast.over', { amount: '3 276 564 soʻm' }))).toHaveClass('text-danger');
    const ghost = card.querySelector('[data-forecast-bar]') as HTMLElement;
    expect(ghost.dataset.forecastBar).toBe('over');
    expect(ghost.style.width).toBe('100%');
    expect(ghost.closest('[aria-hidden="true"]')).not.toBeNull();
  });

  it('within the limit: what will be left, calm; the extension stops at the projection', async () => {
    await open('/', {}, budgetsWith([overall({})]));
    const card = await screen.findByRole('region', { name: U['home.safe.label'] });
    // 20 000 000 − 12 028 563,74 = 7 971 436,26 → ≈ 7 971 436.
    await waitFor(() => expect(card).toHaveTextContent(fill('home.forecast.under', { amount: '7 971 436 soʻm' })));
    expect(within(card).queryByText(/^limitdan/)).toBeNull();
    const ghost = card.querySelector('[data-forecast-bar]') as HTMLElement;
    expect([ghost.dataset.forecastBar, ghost.style.width]).toEqual(['within', '60%']);
  });

  it('a projection that rounds to the limit says so instead of "≈ 0 soʻm"', async () => {
    await open('/', {}, budgetsWith([overall({ amountMinor: 1_202_856_400, remainingMinor: 655_906_400, percent: 45 })]));
    const card = await screen.findByRole('region', { name: U['home.safe.label'] });
    await waitFor(() => expect(card).toHaveTextContent(U['home.forecast.even']));
  });

  it('a failed forecast: the card is as before', async () => {
    let answered = 0;
    await open(
      '/',
      {},
      override('GET', FORECAST, () => {
        answered++;
        return jsonResponse(500, { error: { code: 'internal', message: 'x' } });
      }),
    );
    const card = await screen.findByRole('region', { name: U['home.safe.label'] });
    await waitFor(() => expect(answered).toBe(1));
    expect(card).toHaveTextContent(U['home.safe.today']);
    expect(card).not.toHaveTextContent(fill('home.forecast.line', { amount: '' }).trim());
    expect(card.querySelector('[data-forecast-bar]')).toBeNull();
  });

  it('a limit in another currency than the forecast`s: no line for it', async () => {
    await open('/', {}, forecastWith({ currencies: [currency({ currency: 'USD', projectedMinor: 4_500 })] }));
    const card = await screen.findByRole('region', { name: U['home.safe.label'] });
    expect(card).toHaveTextContent(U['home.safe.today']);
    expect(card).not.toHaveTextContent(fill('home.forecast.line', { amount: '' }).trim());
  });
});

describe('Home: the forecast without a limit', () => {
  it('a viewer sees where the month is heading, linking to the budgets — but no invitation to set a limit', async () => {
    await open('/', { role: 'viewer' }, budgetsWith([]));
    const card = await screen.findByRole('region', { name: U['home.forecast.label'] });
    const link = within(card).getByRole('link');
    expect(link).toHaveTextContent(fill('home.forecast.total', { amounts: '≈ 12 028 564 soʻm' }));
    expect(link).toHaveAttribute('href', '/budgets');
    expect(link).toHaveTextContent(U['home.forecast.basis']);
    expect(screen.queryByRole('link', { name: U['home.safe.setUp'] })).toBeNull();
    expect(screen.queryByRole('region', { name: U['home.safe.label'] })).toBeNull();
  });

  it('a manager gets the forecast and, in the same card, the invitation; several currencies on one line', async () => {
    await open(
      '/',
      {},
      both(budgetsWith([]), forecastWith({ currencies: [currency({ currency: 'USD', basis: 'month', projectedMinor: 4_550 }), currency({ projectedMinor: 1_202_856_374 })] })),
    );
    const card = await screen.findByRole('region', { name: U['home.forecast.label'] });
    expect(card).toHaveTextContent(fill('home.forecast.total', { amounts: '≈ 46 $ · ≈ 12 028 564 soʻm' }));
    expect(within(card).getByRole('link', { name: U['home.safe.setUp'] })).toHaveAttribute('href', '/budgets?new=overall');
  });

  it('no forecast to show: the invitation alone, as before', async () => {
    await open('/', {}, both(budgetsWith([]), forecastWith({ currencies: [] })));
    expect(await screen.findByRole('link', { name: U['home.safe.setUp'] })).toHaveAttribute('href', '/budgets?new=overall');
    expect(screen.queryByRole('region', { name: U['home.forecast.label'] })).toBeNull();
  });
});

describe('Budgets: «Oy oxiri prognozi»', () => {
  const section = async () => (await screen.findByRole('heading', { name: U['forecast.title'] })).closest('section')!;

  it('the month`s projection against the overall limit and what it is made of', async () => {
    await open('/budgets');
    const s = await section();
    expect(s).toHaveTextContent(fill('forecast.headline', { amount: '12 028 564 soʻm' }));
    expect(s).toHaveTextContent(U['forecast.headlineSub']);
    expect(within(s).getByText(fill('forecast.over', { amount: '3 276 564 soʻm' }))).toBeInTheDocument();
    expect(s).toHaveTextContent(`${U['forecast.spent']}5 469 500 soʻm`);
    expect(s).toHaveTextContent(`${fill('forecast.pace', { days: 15 })}${fill('forecast.approx', { amount: '5 709 064 soʻm' })}`);
    expect(s).toHaveTextContent(fill('forecast.daily', { amount: '380 604 soʻm' }));
    expect(s).toHaveTextContent(`${U['forecast.upcoming']}${fill('forecast.approx', { amount: '850 000 soʻm' })}`);
    expect(s).toHaveTextContent(fill('forecast.unknownNote', { count: 3 }));
    // No one-offs this month: no line for them.
    expect(s).not.toHaveTextContent(U['forecast.oneOffNote']);
    // The basis, once.
    expect(s).toHaveTextContent(U['forecast.basis.history']);
  });

  it('known payments: date, overdue marked, amount or "summa nomaʼlum", each opening where it is managed', async () => {
    await open('/budgets');
    const s = await section();
    const mobile = within(s).getByRole('link', { name: /^Mobil aloqa/ });
    expect(mobile).toHaveAttribute('href', '/recurring');
    expect(mobile).toHaveTextContent(`12-noyabr · ${U['forecast.overdue']}`);
    expect(mobile).toHaveTextContent('50 000 soʻm');
    const water = within(s).getByRole('link', { name: /^Sovuq suv/ });
    expect(water).toHaveAttribute('href', expect.stringMatching(/^\/utilities\/services\/\d+$/));
    expect(water).toHaveTextContent(`${uz['date.today']}${U['forecast.unknownAmount']}`);
    expect(water).not.toHaveTextContent(U['forecast.overdue']);
    expect(within(s).getByRole('link', { name: /^Bogʻcha/ })).toHaveTextContent('17-noyabr800 000 soʻm');
    // By date; on one day a rule before a bill.
    expect(within(s).getAllByRole('link').map((l) => l.querySelector('.truncate')!.textContent)).toEqual(['Mobil aloqa', 'Internet', 'Sovuq suv', 'Bogʻcha', 'Shirkat toʻlovi']);
  });

  it('several currencies: a card each, one-offs said apart, how many more payments, and the basis per currency', async () => {
    const upcoming = Array.from({ length: 10 }, (_, i) => ({ kind: 'recurring' as const, id: i + 1, title: `Toʻlov ${i + 1}`, dueOn: '2026-11-20', amountMinor: 100_000 }));
    await open(
      '/budgets',
      {},
      forecastWith({
        currencies: [
          currency({ currency: 'USD', basis: 'month', historyDays: 0, spentMinor: 4_500, dailyPaceMinor: 300, paceMinor: 4_500, projectedMinor: 9_000 }),
          currency({
            spentMinor: 300_000_000,
            oneOffMinor: 120_000_000,
            oneOffCount: 2,
            dailyPaceMinor: 5_000_000,
            paceMinor: 75_000_000,
            upcomingMinor: 1_000_000,
            upcomingCount: 13,
            upcoming,
            projectedMinor: 376_000_000,
            budgetMinor: 500_000_000,
          }),
        ],
      }),
    );
    const usd = (await screen.findByRole('heading', { name: fill('forecast.titleIn', { currency: 'USD' }) })).closest('section')!;
    const uzs = screen.getByRole('heading', { name: fill('forecast.titleIn', { currency: 'UZS' }) }).closest('section')!;
    expect(usd).toHaveTextContent(fill('forecast.headline', { amount: '90 $' }));
    expect(within(usd).queryByText(/Limitdan/)).toBeNull();
    expect(uzs).toHaveTextContent(fill('forecast.under', { amount: '1 240 000 soʻm' }));
    expect(uzs).toHaveTextContent(`${fill('forecast.oneOff', { count: 2 })} · ${U['forecast.oneOffNote']}1 200 000 soʻm`);
    expect(within(uzs).getAllByRole('link')).toHaveLength(10);
    expect(uzs).toHaveTextContent(fill('forecast.more', { count: 3 }));
    expect(uzs).not.toHaveTextContent(fill('forecast.unknownNote', { count: 0 }));
    // The bases differ: each named, under the last card.
    expect(usd).not.toHaveTextContent(U['forecast.basis.month']);
    expect(uzs).toHaveTextContent(fill('forecast.basis.in', { currency: 'USD', text: U['forecast.basis.month'] }));
    expect(uzs).toHaveTextContent(fill('forecast.basis.in', { currency: 'UZS', text: U['forecast.basis.history'] }));
  });

  it('the last day: no pace to add; every payment of unknown amount says so instead of "≈ 0"', async () => {
    await open(
      '/budgets',
      {},
      forecastWith({
        daysLeft: 0,
        today: '2026-11-30',
        currencies: [
          currency({
            spentMinor: 100_000,
            projectedMinor: 100_000,
            upcomingCount: 1,
            unknownCount: 1,
            upcoming: [{ kind: 'utility', id: 7, title: 'Sovuq suv', dueOn: '2026-11-15', amountMinor: null }],
          }),
        ],
      }),
    );
    const s = await section();
    expect(s).not.toHaveTextContent(fill('forecast.pace', { days: 0 }));
    expect(s).toHaveTextContent(`${U['forecast.upcoming']}${U['forecast.unknownAmount']}`);
    expect(s).toHaveTextContent(fill('forecast.unknownNote', { count: 1 }));
  });

  it('a past month has no forecast and does not ask for one', async () => {
    const { mock } = await open('/budgets?month=2026-10');
    await screen.findByRole('heading', { name: U['budget.overall'] });
    expect(screen.queryByRole('heading', { name: U['forecast.title'] })).toBeNull();
    expect(mock.find('GET', FORECAST)).toHaveLength(0);
  });

  it('a failure is one quiet line with a retry', async () => {
    let fail = true;
    const { user } = await open(
      '/budgets',
      {},
      (inner) => async (r) => (fail && FORECAST.test(new URL(r.url).pathname) ? jsonResponse(500, { error: { code: 'internal', message: 'x' } }) : inner(r)),
    );
    const s = await section();
    expect(await within(s).findByText(U['forecast.error'])).toBeInTheDocument();
    fail = false;
    await user.click(within(s).getByRole('button', { name: uz['common.retry'] }));
    expect(await screen.findByText(fill('forecast.headline', { amount: '12 028 564 soʻm' }))).toBeInTheDocument();
  });

  it('changing the overall limit refreshes the verdict; archiving it drops it', async () => {
    const { user } = await open('/budgets');
    const s = await section();
    expect(within(s).getByText(fill('forecast.over', { amount: '3 276 564 soʻm' }))).toBeInTheDocument();
    const overallSection = screen.getByRole('heading', { name: U['budget.overall'] }).closest('section')!;
    const edit = () => within(overallSection).getByRole('button', { name: fill('plan.editLabel', { name: U['budget.overall'] }) });
    await user.click(edit());
    let dialog = await screen.findByRole('dialog', { name: U['budget.editTitle'] });
    const amount = within(dialog).getByLabelText(U['budget.amount']);
    await user.clear(amount);
    await user.type(amount, '9000000');
    await user.click(within(dialog).getByRole('button', { name: uz['common.save'] }));
    // 12 028 563,74 − 9 000 000 → ≈ 3 028 564.
    expect(await within(s).findByText(fill('forecast.over', { amount: '3 028 564 soʻm' }))).toBeInTheDocument();

    await user.click(edit());
    dialog = await screen.findByRole('dialog', { name: U['budget.editTitle'] });
    await user.click(within(dialog).getByRole('button', { name: U['plan.archive'] }));
    await waitFor(() => expect(within(s).queryByText(/^Limitdan/)).toBeNull());
    expect(s).toHaveTextContent(fill('forecast.headline', { amount: '12 028 564 soʻm' }));
  });

  it('skipping a rule on its own screen takes it off the forecast (a utilities write marks the forecast stale)', async () => {
    const { user } = await open('/budgets');
    await user.click(within(await section()).getByRole('link', { name: /^Bogʻcha/ }));
    await user.click(await screen.findByRole('button', { name: fill('rec.openLabel', { title: 'Bogʻcha' }) }));
    await user.click(within(await screen.findByRole('dialog', { name: 'Bogʻcha' })).getByRole('button', { name: U['rec.skip'] }));
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: U['rec.skip'] }));
    expect(await screen.findByRole('status')).toHaveTextContent(fill('rec.doneSkipped', { title: 'Bogʻcha', date: '17-dekabr' }));
    await user.click(screen.getByRole('button', { name: uz['common.back'] }));
    // The clock stands still, so only the invalidation can make the cached forecast refetch.
    await waitFor(async () => expect(within(await section()).queryByRole('link', { name: /^Bogʻcha/ })).toBeNull());
    expect(await section()).toHaveTextContent(`${U['forecast.upcoming']}${fill('forecast.approx', { amount: '50 000 soʻm' })}`);
  });

  it('a viewer reads it too', async () => {
    await open('/budgets', { role: 'viewer' });
    expect(await section()).toHaveTextContent(fill('forecast.headline', { amount: '12 028 564 soʻm' }));
  });
});
