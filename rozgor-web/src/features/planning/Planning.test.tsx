import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import { ApiError } from '../../api/errors';
import type { MockOptions } from '../../api/mock';
import { uz } from '../../i18n/uz';
import { formatMoney } from '../../lib/money';
import type { Shell } from '../../shell/ShellContext';
import type { TelegramWebApp } from '../../shell/telegram-types';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';
import { planErrorKey } from './errors';
import { uzPlan } from './strings';

/**
 * The planning area end to end over the seeded mock. The clock is fixed (Date only) to 15 November
 * 2026, 12:00 in Tashkent. The seed (api/mockPlanning.ts) then has: an overall UZS limit of
 * 8 752 000 soʻm with 5 469 500 spent (62%, 205 156,25 soʻm a day for the 16 days left), one
 * category over its limit (125%), one past its alert level (85%) and one under (33%); goals
 * "Mashina" (USD, 381,32 $ a month) and "Futbol toʻpi" (achieved); a linked Telegram group.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const U = { ...uz, ...uzPlan };
type Key = keyof typeof U;
const fill = (key: Key, params: Record<string, string | number> = {}) =>
  Object.entries(params).reduce<string>((s, [k, v]) => s.replace(`{${k}}`, String(v)), U[key]);

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

async function open(route: string, options: MockOptions = {}, wrap?: (inner: FetchLike) => FetchLike, shell?: Shell) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  renderWithApp(<App />, wrap ? wrap(mock.fetch) : mock.fetch, shell, route);
  return { user, mock };
}

/** Replaces the response of matching requests (method + path pattern). */
const override =
  (method: string, pattern: RegExp, respond: (request: Request) => Response | Promise<Response>) =>
  (inner: FetchLike): FetchLike =>
  async (request) =>
    request.method === method && pattern.test(new URL(request.url).pathname) ? respond(request) : inner(request);

const overall = (over: Record<string, unknown>) => ({
  id: 900,
  categoryId: null,
  currency: 'UZS',
  amountMinor: 300_000_000,
  alertPercent: 80,
  archived: false,
  spentMinor: 0,
  remainingMinor: 300_000_000,
  percent: 0,
  safeToSpendTodayMinor: 18_750_000,
  ...over,
});
const budgetsWith = (items: unknown[]) => override('GET', /\/budgets$/, () => jsonResponse(200, { month: '2026-11', items }));

describe('Home: "Bugun yana … sarflash mumkin"', () => {
  it('shows today`s figure with the month`s progress, and an approximate soʻm total of the balance', async () => {
    await open('/');
    const card = await screen.findByRole('region', { name: U['home.safe.label'] });
    expect(card).toHaveTextContent(U['home.safe.today']);
    expect(card).toHaveTextContent('205 156,25 soʻm');
    expect(card).toHaveTextContent(fill('home.safe.used', { month: 'Noyabr', spent: '5 469 500 soʻm', limit: '8 752 000 soʻm', percent: 62 }));
    expect(card).not.toHaveTextContent(U['home.safe.note']);
    expect(within(card).getByRole('link', { name: U['home.safe.open'] })).toHaveAttribute('href', '/budgets');
    // UZS and USD accounts: "≈ … soʻm" from the Central Bank rate, with the rate's date.
    const balance = screen.getByRole('region', { name: uz['home.balance'] });
    await waitFor(() => expect(balance).toHaveTextContent(/≈ .* soʻm — taxminan, Markaziy bank kursi boʻyicha \(14-noyabr\)/));
  });

  it('exactly at the limit: "toʻliq ishlatildi", with the note that nothing is blocked', async () => {
    await open('/', {}, budgetsWith([overall({ spentMinor: 300_000_000, remainingMinor: 0, percent: 100, safeToSpendTodayMinor: 0 })]));
    const card = await screen.findByRole('region', { name: U['home.safe.label'] });
    expect(card).toHaveTextContent(U['home.safe.full']);
    expect(card).toHaveTextContent(U['home.safe.note']);
    expect(card).not.toHaveTextContent(U['home.safe.today']);
  });

  it('overspent: by how much, never "0 soʻm mumkin"', async () => {
    await open('/', {}, budgetsWith([overall({ spentMinor: 345_000_000, remainingMinor: -45_000_000, percent: 115, safeToSpendTodayMinor: 0 })]));
    const card = await screen.findByRole('region', { name: U['home.safe.label'] });
    expect(card).toHaveTextContent(fill('home.safe.over', { amount: '450 000 soʻm' }));
    expect(card).toHaveTextContent(U['home.safe.note']);
    expect(card).toHaveTextContent('115%');
  });

  it('money left but less than a tiyin a day: what is left, not a zero', async () => {
    await open('/', {}, budgetsWith([overall({ spentMinor: 299_999_990, remainingMinor: 10, percent: 99, safeToSpendTodayMinor: 0 })]));
    const card = await screen.findByRole('region', { name: U['home.safe.label'] });
    expect(card).toHaveTextContent(fill('home.safe.left', { amount: '0,10 soʻm' }));
  });

  it('without a limit: managers are invited to set one, viewers only see the forecast', async () => {
    await open('/', {}, budgetsWith([]));
    expect(await screen.findByRole('link', { name: U['home.safe.setUp'] })).toHaveAttribute('href', '/budgets?new=overall');

    vi.useFakeTimers({ toFake: ['Date'], now: NOW });
    document.body.innerHTML = '';
    let asked = 0;
    await open('/', { role: 'viewer' }, (inner) => {
      const wrapped = budgetsWith([])(inner);
      return async (r) => {
        if (/\/budgets$/.test(new URL(r.url).pathname)) asked++;
        return wrapped(r);
      };
    });
    await screen.findByRole('region', { name: uz['home.balance'] });
    await waitFor(() => expect(asked).toBeGreaterThan(0));
    expect(screen.queryByRole('link', { name: U['home.safe.setUp'] })).toBeNull();
    expect(screen.queryByRole('region', { name: U['home.safe.label'] })).toBeNull();
    // Where the month is heading is for every reader (Forecast.test.tsx).
    expect(await screen.findByRole('region', { name: U['home.forecast.label'] })).toBeInTheDocument();
  });

  it('no rates on the server: no approximate line at all', async () => {
    const { mock } = await open('/', { rates: 'none' });
    await screen.findByRole('region', { name: U['home.safe.label'] });
    await waitFor(() => expect(mock.find('GET', /\/api\/v1\/rates$/)).toHaveLength(1));
    expect(screen.queryByText(/taxminan, Markaziy bank/)).toBeNull();
  });
});

describe('budgets', () => {
  it('each row says where it stands in words, not only by colour', async () => {
    await open('/budgets');
    const overallSection = (await screen.findByRole('heading', { name: U['budget.overall'] })).closest('section')!;
    const overallRow = within(overallSection).getByRole('listitem');
    expect(overallRow).toHaveAttribute('data-state', 'ok');
    expect(overallRow).toHaveTextContent('5 469 500 soʻm / 8 752 000 soʻm');
    expect(overallRow).toHaveTextContent(fill('budget.state.ok', { amount: '3 282 500 soʻm' }));
    expect(overallRow).toHaveTextContent(fill('budget.safeToday', { amount: '205 156,25 soʻm' }));

    const categories = (screen.getByRole('heading', { name: U['budget.byCategory'] })).closest('section')!;
    const rows = within(categories).getAllByRole('listitem');
    expect(rows.map((r) => r.getAttribute('data-state'))).toEqual(['over', 'alert', 'ok']);
    expect(rows[0]).toHaveTextContent('125%');
    expect(rows[0]).toHaveTextContent(fill('budget.state.over', { amount: '413 000 soʻm' }));
    expect(rows[1]).toHaveTextContent(fill('budget.state.alert', { percent: 85, alert: 80 }));
    expect(rows[2]).toHaveTextContent('33%');
    // A category row opens that category's history for the month.
    expect(within(rows[0]!).getAllByRole('link')[0]).toHaveAttribute('href', expect.stringMatching(/^\/history\?category=\d+&month=2026-11$/));
  });

  it('month switcher: never past the current month, at most eleven months back', async () => {
    const { user, mock } = await open('/budgets');
    await screen.findByRole('heading', { name: U['budget.overall'] });
    expect(screen.getByRole('button', { name: U['plan.nextMonth'] })).toBeDisabled();
    await user.click(screen.getByRole('button', { name: U['plan.prevMonth'] }));
    await waitFor(() => expect(mock.find('GET', /\/budgets$/).some((r) => r.query.get('month') === '2026-10')).toBe(true));
    expect(screen.getByRole('heading', { level: 2, name: 'Oktabr' })).toBeInTheDocument();
    // Today's figure belongs to the current month only.
    expect(await screen.findByText(U['budget.pastMonth'])).toBeInTheDocument();
  });

  it('the oldest month cannot go further back; a month beyond the range falls back to it', async () => {
    const { mock } = await open('/budgets?month=2024-01');
    await screen.findByRole('heading', { name: U['budget.overall'] });
    expect(mock.find('GET', /\/budgets$/).at(-1)!.query.get('month')).toBe('2025-12');
    expect(screen.getByRole('button', { name: U['plan.prevMonth'] })).toBeDisabled();
  });

  it('a second overall limit in the same currency: 409 conflict explained; a category budget is created once on a double tap', async () => {
    const { user, mock } = await open('/budgets');
    await screen.findByRole('heading', { name: U['budget.overall'] });
    await user.click(screen.getAllByRole('button', { name: U['budget.add'] })[0]!);
    let dialog = await screen.findByRole('dialog', { name: U['budget.new'] });
    await user.click(within(dialog).getByRole('radio', { name: U['budget.kind.overall'] }));
    await user.type(within(dialog).getByLabelText(U['budget.amount']), '5000000');
    await user.click(within(dialog).getByRole('button', { name: uz['common.save'] }));
    expect(await within(dialog).findByRole('alert')).toHaveTextContent(U['budget.err.conflict']);

    await user.click(within(dialog).getByRole('button', { name: uz['common.close'] }));
    await user.click(screen.getAllByRole('button', { name: U['budget.add'] })[0]!);
    dialog = await screen.findByRole('dialog', { name: U['budget.new'] });
    await user.click(within(dialog).getByRole('radio', { name: U['budget.kind.category'] }));
    const select = within(dialog).getByLabelText(U['budget.category']);
    // Categories that already have a budget in this currency cannot be picked again.
    const taken = within(select).getAllByRole('option').filter((o) => (o as HTMLOptionElement).disabled);
    expect(taken).toHaveLength(3);
    await user.selectOptions(select, 'Dam olish');
    await user.type(within(dialog).getByLabelText(U['budget.amount']), '400000');
    const save = within(dialog).getByRole('button', { name: uz['common.save'] });
    await user.dblClick(save);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    const posts = mock.find('POST', /\/budgets$/).filter((r) => r.status === 201);
    expect(posts).toHaveLength(1);
    expect(posts[0]!.body).toMatchObject({ currency: 'UZS', amountMinor: 40_000_000, alertPercent: 80 });
    expect(await screen.findByRole('link', { name: /^Dam olish/ })).toBeInTheDocument();
  });

  it('edits a limit and archives a budget', async () => {
    const { user, mock } = await open('/budgets');
    const overallSection = (await screen.findByRole('heading', { name: U['budget.overall'] })).closest('section')!;
    await user.click(within(overallSection).getByRole('button', { name: fill('plan.editLabel', { name: U['budget.overall'] }) }));
    const dialog = await screen.findByRole('dialog', { name: U['budget.editTitle'] });
    const amount = within(dialog).getByLabelText(U['budget.amount']);
    expect(amount).toHaveValue('8 752 000');
    await user.clear(amount);
    await user.type(amount, '9000000');
    await user.click(within(dialog).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(mock.find('PATCH', /\/budgets\/\d+$/)[0]!.body).toEqual({ amountMinor: 900_000_000 });

    await user.click(within(overallSection).getByRole('button', { name: fill('plan.editLabel', { name: U['budget.overall'] }) }));
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: U['plan.archive'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/budgets\/\d+$/).at(-1)!.body).toEqual({ archived: true }));
    await waitFor(() => expect(screen.queryByRole('heading', { name: U['budget.overall'] })).toBeNull());
  });

  it('an archived budget can be restored: the screen asks for archived budgets explicitly', async () => {
    const { user, mock } = await open('/budgets');
    const overallSection = (await screen.findByRole('heading', { name: U['budget.overall'] })).closest('section')!;
    await user.click(within(overallSection).getByRole('button', { name: fill('plan.editLabel', { name: U['budget.overall'] }) }));
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: U['plan.archive'] }));
    await waitFor(() => expect(screen.queryByRole('heading', { name: U['budget.overall'] })).toBeNull());
    // Like the real server, the mock lists archived budgets only when asked.
    expect(mock.find('GET', /\/budgets$/).every((r) => r.query.get('includeArchived') === 'true')).toBe(true);
    await user.click(await screen.findByText(fill('plan.archivedCount', { count: 1 })));
    await user.click(screen.getByRole('button', { name: fill('plan.editLabel', { name: U['budget.overall'] }) }));
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: U['plan.unarchive'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/budgets\/\d+$/).at(-1)!.body).toEqual({ archived: false }));
    expect(await screen.findByRole('heading', { name: U['budget.overall'] })).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByText(/^Arxivlangan \(/)).toBeNull());
  });

  it('the mock, like the server, lists active budgets only unless archived ones are asked for', async () => {
    const mock = recordingMock();
    const base = 'http://app.test/api/v1/households/100/budgets';
    const list = async (query: string) => ((await (await mock.fetch(new Request(`${base}?${query}`))).json()) as { items: { id: number; archived: boolean }[] }).items;
    const [first] = await list('month=2026-11');
    await mock.fetch(new Request(`${base}/${first!.id}`, { method: 'PATCH', body: JSON.stringify({ archived: true }), headers: { 'Content-Type': 'application/json' } }));
    expect((await list('month=2026-11')).some((b) => b.archived)).toBe(false);
    expect((await list('month=2026-11&includeArchived=true')).filter((b) => b.archived).map((b) => b.id)).toEqual([first!.id]);
  });
});

describe('goals', () => {
  it('progress, what a month needs, the transfer shortcut, and achieved goals', async () => {
    await open('/goals');
    const car = await screen.findByRole('listitem', { name: 'Mashina' });
    expect(car).toHaveTextContent('755 $ / 8 000 $');
    expect(car).toHaveTextContent('9%');
    expect(car).toHaveTextContent(fill('goal.monthly', { amount: '381,32 $' }));
    expect(car).toHaveTextContent(fill('goal.left', { amount: '7 245 $' }));
    expect(within(car).getByRole('link', { name: fill('goal.addMoneyLabel', { name: 'Mashina' }) })).toHaveAttribute('href', expect.stringMatching(/^\/tx\/new\?type=transfer&to=\d+$/));
    const ball = screen.getByRole('listitem', { name: 'Futbol toʻpi' });
    expect(ball).toHaveTextContent(U['goal.achieved']);
    expect(ball).toHaveTextContent('100%');
    expect(within(ball).getByRole('button', { name: U['goal.finish'] })).toBeInTheDocument();
    expect(screen.getByText(U['goal.explain'])).toBeInTheDocument();
  });

  it('"Pul qoʻshish" is a transfer into the goal`s account even when that account is the usual source', async () => {
    const { user } = await open('/goals');
    const car = await screen.findByRole('listitem', { name: 'Mashina' });
    const link = within(car).getByRole('link', { name: fill('goal.addMoneyLabel', { name: 'Mashina' }) });
    const goalAccount = /to=(\d+)/.exec(link.getAttribute('href')!)![1]!;
    // The last transfer went out of the savings account, so it is the remembered default source.
    const key = 'rozgor.lastAccount.100.transfer';
    localStorage.setItem(key, goalAccount);
    try {
      await user.click(link);
      const to = await screen.findByRole('radiogroup', { name: uz['tx.toAccount'] });
      expect(within(to).getByRole('radio', { name: /^Dollar jamgʻarma/ })).toHaveAttribute('aria-checked', 'true');
      const from = screen.getByRole('radiogroup', { name: uz['tx.fromAccount'] });
      const source = within(from).getAllByRole('radio').find((r) => r.getAttribute('aria-checked') === 'true');
      expect(source).toBeDefined();
      expect(source!.textContent).not.toMatch(/^Dollar jamgʻarma/);
    } finally {
      localStorage.removeItem(key);
    }
  });

  it('a goal past its date says so, with what is still missing', async () => {
    const past = override('GET', /\/goals$/, () =>
      jsonResponse(200, {
        items: [{ id: 5, title: 'Kontrakt', icon: 'education', targetMinor: 1_200_000_000, currency: 'UZS', accountId: 101, memberId: null, targetOn: '2026-09-01', savedMinor: 200_000_000, percent: 16, monthlyNeededMinor: 1_000_000_000, achieved: false, archived: false, createdAt: '2026-01-01T00:00:00Z' }],
      }),
    );
    await open('/goals', {}, past);
    const card = await screen.findByRole('listitem', { name: 'Kontrakt' });
    expect(card).toHaveTextContent(fill('goal.overdue', { date: '1-sentabr', amount: '10 000 000 soʻm' }));
    expect(card).not.toHaveTextContent(fill('goal.monthly', { amount: '10 000 000 soʻm' }));
  });

  it('finishing an achieved goal archives it', async () => {
    const { user, mock } = await open('/goals');
    const ball = await screen.findByRole('listitem', { name: 'Futbol toʻpi' });
    await user.click(within(ball).getByRole('button', { name: U['goal.finish'] }));
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: U['goal.finish'] }));
    await waitFor(() => expect(screen.queryByRole('listitem', { name: 'Futbol toʻpi' })).toBeNull());
    expect(mock.find('PATCH', /\/goals\/\d+$/)[0]!.body).toEqual({ archived: true });
  });

  it('new goal with a new savings account: one request on a double tap, then back to the list', async () => {
    const { user, mock } = await open('/goals/new');
    const form = await screen.findByRole('form', { name: U['goal.new'] });
    await user.type(within(form).getByLabelText(U['goal.field.title']), 'Toʻy');
    await user.click(within(form).getByLabelText(U['goal.field.newName']));
    expect(within(form).getByLabelText(U['goal.field.newName'])).toHaveValue(fill('goal.field.newNameDefault', { title: 'Toʻy' }));
    await user.click(within(form).getByRole('radio', { name: uz['account.type.deposit'] }));
    await user.type(within(form).getByLabelText(U['goal.field.target']), '60000000');
    await user.type(within(form).getByLabelText(U['goal.field.date']), '2027-09-01');
    await user.dblClick(within(form).getByRole('button', { name: U['goal.create'] }));
    await screen.findByRole('listitem', { name: 'Toʻy' });
    const posts = mock.find('POST', /\/goals$/);
    expect(posts).toHaveLength(1);
    expect(posts[0]!.body).toEqual({
      title: 'Toʻy',
      icon: 'coins',
      targetMinor: 6_000_000_000,
      newAccount: { name: 'Toʻy uchun', type: 'deposit', currency: 'UZS', ownerMemberId: null },
      memberId: null,
      targetOn: '2027-09-01',
    });
  });

  it('new goal on an existing account: accounts with a goal cannot be picked', async () => {
    const { user, mock } = await open('/goals/new');
    const form = await screen.findByRole('form', { name: U['goal.new'] });
    await user.type(within(form).getByLabelText(U['goal.field.title']), 'Safar');
    await user.click(within(form).getByRole('radio', { name: U['goal.field.accountExisting'] }));
    const select = within(form).getByLabelText(U['goal.field.accountExisting']);
    const disabled = within(select).getAllByRole('option').filter((o) => (o as HTMLOptionElement).disabled).map((o) => o.textContent);
    expect(disabled).toEqual([fill('goal.field.accountTaken', { name: 'Dollar jamgʻarma' }), fill('goal.field.accountTaken', { name: 'Choʻntak puli' })]);
    const humo = within(select).getAllByRole('option').find((o) => o.textContent?.startsWith('Humo karta'))!;
    await user.selectOptions(select, humo);
    await user.type(within(form).getByLabelText(U['goal.field.target']), '15000000');
    await user.click(within(form).getByRole('button', { name: U['goal.create'] }));
    await screen.findByRole('listitem', { name: 'Safar' });
    expect(mock.find('POST', /\/goals$/)[0]!.body).toEqual({ title: 'Safar', icon: 'coins', targetMinor: 1_500_000_000, accountId: Number((humo as HTMLOptionElement).value), memberId: null });
  });

  it('a server limit is explained and the form stays', async () => {
    const limited = override('POST', /\/goals$/, () => jsonResponse(409, { error: { code: 'limit_reached', message: 'x', details: { limit: 'goals' } } }));
    const { user } = await open('/goals/new', {}, limited);
    const form = await screen.findByRole('form', { name: U['goal.new'] });
    await user.type(within(form).getByLabelText(U['goal.field.title']), 'Toʻy');
    await user.type(within(form).getByLabelText(U['goal.field.newName']), 'Toʻy puli');
    await user.type(within(form).getByLabelText(U['goal.field.target']), '1000');
    await user.click(within(form).getByRole('button', { name: U['goal.create'] }));
    expect(await within(form).findByRole('alert')).toHaveTextContent(U['goal.err.limit']);
  });
});

describe('roles', () => {
  it('viewer: reads budgets and goals, changes nothing', async () => {
    await open('/budgets', { role: 'viewer' });
    await screen.findByRole('heading', { name: U['budget.overall'] });
    expect(screen.queryByRole('button', { name: U['budget.add'] })).toBeNull();
    expect(screen.queryAllByRole('button', { name: /tahrirlash$/ })).toHaveLength(0);

    document.body.innerHTML = '';
    await open('/goals', { role: 'viewer' });
    const car = await screen.findByRole('listitem', { name: 'Mashina' });
    expect(within(car).queryByRole('link', { name: /pul qoʻshish|tahrirlash/i })).toBeNull();
    expect(screen.queryByRole('link', { name: U['goal.add'] })).toBeNull();
    expect(screen.queryByRole('button', { name: U['goal.finish'] })).toBeNull();
  });

  it('proxy: may add money to a goal (a transfer), not edit it', async () => {
    await open('/goals', { role: 'proxy' });
    const car = await screen.findByRole('listitem', { name: 'Mashina' });
    expect(within(car).getByRole('link', { name: fill('goal.addMoneyLabel', { name: 'Mashina' }) })).toBeInTheDocument();
    expect(within(car).queryByRole('link', { name: fill('plan.editLabel', { name: 'Mashina' }) })).toBeNull();
  });

  it('the goal form refuses roles that may not manage goals', async () => {
    const { mock } = await open('/goals/new', { role: 'proxy' });
    expect(await screen.findByText(uz['error.forbidden'])).toBeInTheDocument();
    expect(mock.find('POST', /\/goals$/)).toHaveLength(0);
  });

  it('only the owner sees the household copy and the group settings', async () => {
    await open('/export', { role: 'adult' });
    await screen.findByRole('heading', { name: U['export.csv'] });
    expect(screen.queryByRole('heading', { name: U['export.household'] })).toBeNull();

    document.body.innerHTML = '';
    const adult = await open('/households/100', { role: 'adult' });
    await screen.findByRole('heading', { name: uz['household.members'] });
    expect(screen.queryByRole('heading', { name: U['group.title'] })).toBeNull();
    expect(adult.mock.find('GET', /\/chat$/)).toHaveLength(0);
  });
});

describe('analytics', () => {
  it('months as bars per currency; a bar picks the month for the breakdown below', async () => {
    const { user, mock } = await open('/analytics');
    const chart = await screen.findByRole('group', { name: `${U['an.byMonth']} · UZS` });
    const bars = within(chart).getAllByRole('button');
    expect(bars).toHaveLength(6);
    expect(bars[5]).toHaveAttribute('aria-pressed', 'true');
    expect(mock.find('GET', /\/analytics\/monthly$/)[0]!.query.toString()).toBe('from=2026-06&to=2026-11');
    // June: the family wedding of the seed.
    expect(bars[0]!.getAttribute('aria-label')).toMatch(/^Iyun: xarajat .*\ssoʻm, daromad .*\ssoʻm$/);
    await user.click(bars[0]!);
    expect(await screen.findByRole('heading', { name: fill('an.period', { month: 'Iyun' }) })).toBeInTheDocument();
    await waitFor(() => expect(mock.find('GET', /\/analytics\/breakdown$/).some((r) => r.query.get('from') === '2026-05-31T19:00:00.000Z' && r.query.get('to') === '2026-06-30T19:00:00.000Z')).toBe(true));
    const wedding = await screen.findByRole('link', { name: /Toʻy va marosimlar/ });
    expect(wedding).toHaveAttribute('href', expect.stringMatching(/^\/history\?category=\d+&month=2026-06$/));

    await user.click(screen.getByRole('radio', { name: U['an.range.12'] }));
    await waitFor(() => expect(within(screen.getByRole('group', { name: `${U['an.byMonth']} · UZS` })).getAllByRole('button')).toHaveLength(12));
  });

  it('by member links to that member`s history; account types are not links', async () => {
    const { user } = await open('/analytics');
    await user.click(await screen.findByRole('radio', { name: U['an.cut.member'] }));
    const [jasur] = await screen.findAllByRole('link', { name: /^Jasur/ });
    expect(jasur).toHaveAttribute('href', expect.stringMatching(/^\/history\?member=\d+&month=2026-11$/));
    await user.click(screen.getByRole('radio', { name: U['an.cut.accountType'] }));
    expect((await screen.findAllByText(uz['account.type.card'])).length).toBeGreaterThan(0);
    expect(screen.queryByRole('link', { name: new RegExp(`^${uz['account.type.card']}`) })).toBeNull();
    expect(screen.getAllByText(U['an.accountType.none']).length).toBeGreaterThan(0);
  });

  it('by day: a calendar of the month whose days open that day`s history', async () => {
    const { user, mock } = await open('/analytics?by=day');
    const calendar = await screen.findByRole('group', { name: `${U['an.calendar']} · UZS` });
    const days = within(calendar).getAllByRole('link');
    expect(days).toHaveLength(30);
    expect(days[0]).toHaveAttribute('href', '/history?day=2026-11-01');
    const today = days[14]!;
    expect(today).toHaveAttribute('href', '/history?day=2026-11-15');
    // 23:30 local on the 13th is still the 13th (18:30 UTC).
    expect(days[12]!.getAttribute('aria-label')).toMatch(/^13-noyabr: /);
    await user.click(days[9]!);
    await screen.findByRole('heading', { name: uz['history.title'] });
    expect(screen.getByRole('button', { name: fill('history.removeFilter', { name: fill('history.filter.day', { date: '10-noyabr' }) }) })).toBeInTheDocument();
    const list = mock.find('GET', /\/transactions$/).at(-1)!;
    expect(list.query.get('from')).toBe('2026-11-09T19:00:00.000Z');
    expect(list.query.get('to')).toBe('2026-11-10T19:00:00.000Z');
  });

  it('the month summary links here', async () => {
    await open('/summary?month=2026-10');
    expect(await screen.findByRole('link', { name: uz['summary.openAnalytics'] })).toHaveAttribute('href', '/analytics?month=2026-10');
  });

  it('an older month asked for widens the window instead of falling back to the current month', async () => {
    const { mock } = await open('/analytics?month=2026-01');
    const chart = await screen.findByRole('group', { name: `${U['an.byMonth']} · UZS` });
    expect(within(chart).getAllByRole('button')).toHaveLength(12);
    expect(mock.find('GET', /\/analytics\/monthly$/)[0]!.query.toString()).toBe('from=2025-12&to=2026-11');
    expect(screen.getByRole('heading', { name: fill('an.period', { month: 'Yanvar' }) })).toBeInTheDocument();
    expect(screen.getByRole('radio', { name: U['an.range.12'] })).toHaveAttribute('aria-checked', 'true');
    await waitFor(() => expect(mock.find('GET', /\/analytics\/breakdown$/).some((r) => r.query.get('from') === '2025-12-31T19:00:00.000Z')).toBe(true));

    document.body.innerHTML = '';
    const wide = await open('/analytics?month=2025-02');
    await screen.findByRole('heading', { name: fill('an.period', { month: fill('date.monthYear', { month: 'Fevral', year: 2025 }) }) });
    expect(wide.mock.find('GET', /\/analytics\/monthly$/)[0]!.query.toString()).toBe('from=2024-12&to=2026-11');
    expect(screen.getByRole('radio', { name: U['an.range.24'] })).toHaveAttribute('aria-checked', 'true');
  });

  describe('odatdagidan koʻp', () => {
    const title = `${U['an.unusual.title']} · UZS`;
    const money = (minor: number) => formatMoney(minor, 'UZS');

    it('the current month: a row per category that opens its history, the days compared, between the totals and the cut', async () => {
      const { mock } = await open('/analytics');
      const section = (await screen.findByRole('heading', { name: title })).closest('section')!;
      expect(mock.find('GET', /\/analytics\/unusual$/).map((r) => r.query.toString())).toEqual(['month=2026-11']);
      const rows = within(section).getAllByRole('link');
      expect(rows).toHaveLength(1);
      const row = within(section).getByRole('link', { name: fill('an.unusual.label', { name: 'Uy-roʻzgʻor', amount: money(75_300_000), usual: money(9_900_000), percent: 660 }) });
      expect(row).toHaveAttribute('href', expect.stringMatching(/^\/history\?category=\d+&month=2026-11$/));
      expect(row).toHaveTextContent('Uy-roʻzgʻor');
      expect(row).toHaveTextContent('−753 000 soʻm');
      expect(row).toHaveTextContent(`${fill('an.unusual.usual', { amount: '99 000 soʻm' })} · ${fill('an.unusual.more', { percent: 660 })}`);
      expect(section).toHaveTextContent(fill('an.unusual.days', { day: 15 }));
      // After the month's totals, before the cut selector — whichever cut is chosen.
      const totals = screen.getByRole('heading', { name: U['an.totals'] });
      const cut = screen.getByRole('radiogroup', { name: U['an.cut'] });
      expect(totals.compareDocumentPosition(section) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
      expect(section.compareDocumentPosition(cut) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    });

    it('a past month: compared with the three months before it, largest excess first; stays with another cut', async () => {
      const { user } = await open('/analytics?month=2026-09');
      const section = (await screen.findByRole('heading', { name: title })).closest('section')!;
      expect(within(section).getAllByRole('link').map((l) => l.getAttribute('aria-label')!.split(':')[0])).toEqual(['Taksi', 'Yoqilgʻi']);
      expect(within(section).getAllByRole('link')[0]).toHaveAttribute('href', expect.stringMatching(/^\/history\?category=\d+&month=2026-09$/));
      expect(section).toHaveTextContent(fill('an.unusual.months', { from: 'iyun', to: 'avgust' }));
      await user.click(screen.getByRole('radio', { name: U['an.cut.member'] }));
      await screen.findAllByRole('link', { name: /^Jasur/ });
      expect(screen.getByRole('heading', { name: title })).toBeInTheDocument();
    });

    it('nothing unusual: no section at all', async () => {
      const { mock } = await open('/analytics?month=2026-10');
      await screen.findByRole('heading', { name: fill('an.period', { month: 'Oktabr' }) });
      await waitFor(() => expect(mock.find('GET', /\/analytics\/unusual$/).map((r) => r.status)).toEqual([200]));
      await screen.findByRole('heading', { name: `${U['an.expense']} · UZS` });
      expect(screen.queryByRole('heading', { name: new RegExp(`^${U['an.unusual.title']}`) })).toBeNull();
    });

    it('a failure is one line with a retry inside the section', async () => {
      let failures = 1;
      const flaky = (inner: FetchLike): FetchLike => async (request) =>
        /\/analytics\/unusual$/.test(new URL(request.url).pathname) && failures-- > 0 ? jsonResponse(500, { error: { code: 'internal', message: 'x' } }) : inner(request);
      const { user } = await open('/analytics', {}, flaky);
      const section = (await screen.findByRole('heading', { name: U['an.unusual.title'] })).closest('section')!;
      expect(section).toHaveTextContent(U['an.unusual.error']);
      await user.click(within(section).getByRole('button', { name: uz['common.retry'] }));
      expect(await screen.findByRole('heading', { name: title })).toBeInTheDocument();
      expect(screen.queryByText(U['an.unusual.error'])).toBeNull();
    });
  });

  it('a month older than 24 months: says so and opens the current month', async () => {
    await open('/analytics?month=2023-05');
    expect(await screen.findByRole('status')).toHaveTextContent(fill('an.tooOld', { month: fill('date.monthYear', { month: 'May', year: 2023 }) }));
    expect(screen.getByRole('heading', { name: fill('an.period', { month: 'Noyabr' }) })).toBeInTheDocument();
    expect(screen.queryByRole('radio', { name: U['an.range.24'] })).toBeNull();
  });
});

describe('export', () => {
  const telegram = (platform: string, openLink = vi.fn(), openTelegramLink = vi.fn()): Shell => ({
    kind: 'telegram',
    webApp: { platform, openLink, openTelegramLink, isVersionAtLeast: () => false, BackButton: { show() {}, hide() {}, onClick() {}, offClick() {} } } as unknown as TelegramWebApp,
    haptic: () => {},
  });
  const stubAnchor = () => {
    const created: Blob[] = [];
    const clicks: string[] = [];
    URL.createObjectURL = vi.fn((b: Blob) => {
      created.push(b);
      return 'blob:x';
    });
    URL.revokeObjectURL = vi.fn();
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      clicks.push(this.download);
    });
    return { created, clicks };
  };
  const withShare = async (share: (data: ShareData) => Promise<void>, body: () => Promise<void>) => {
    Object.assign(navigator, { share, canShare: () => true });
    try {
      await body();
    } finally {
      Object.assign(navigator, { share: undefined, canShare: undefined });
    }
  };
  const fileNow = 'rozgor-amallar-2026-11-01_2026-11-15.xlsx';
  const xlsxType = 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet';
  const csvSection = async () => (await screen.findByRole('heading', { name: U['export.csv'] })).closest('section')!;

  it('browser: fetches the Excel file for the chosen days (household zone) and says the download started — not that it was saved', async () => {
    const { created, clicks } = stubAnchor();
    const { user, mock } = await open('/export');
    await user.click(await screen.findByRole('radio', { name: U['export.preset.lastMonth'] }));
    expect(screen.getByRole('radio', { name: U['export.format.xlsx'] })).toHaveAttribute('aria-checked', 'true');
    expect(screen.queryByRole('button', { name: U['export.viaBot'] })).toBeNull();
    await user.click(screen.getByRole('button', { name: U['export.download'] }));
    const status = await screen.findByRole('status');
    expect(status).toHaveTextContent(fill('export.started', { name: 'rozgor-amallar-2026-10-01_2026-10-31.xlsx' }));
    expect(status).toHaveTextContent(U['export.startedHint']);
    const request = mock.find('GET', /\/export\/transactions\.xlsx$/)[0]!;
    expect(request.query.get('from')).toBe('2026-09-30T19:00:00.000Z');
    expect(request.query.get('to')).toBe('2026-10-31T19:00:00.000Z');
    expect(mock.find('GET', /\/export\/transactions\.csv$/)).toHaveLength(0);
    expect(clicks).toEqual(['rozgor-amallar-2026-10-01_2026-10-31.xlsx']);
    expect(created[0]!.type).toBe(xlsxType);
    expect([...new Uint8Array(await created[0]!.arrayBuffer()).slice(0, 4)]).toEqual([0x50, 0x4b, 0x03, 0x04]); // "PK\3\4"
    // The owner also gets the full copy, with the note about the monthly bot message.
    expect(screen.getByText(U['export.householdHint'])).toBeInTheDocument();
  });

  it('browser: CSV on request — UTF-8 with a BOM, and the choice survives "open in the browser"', async () => {
    const { created, clicks } = stubAnchor();
    const { user, mock } = await open('/export?from=2026-10-01&to=2026-10-31&format=csv');
    expect(await screen.findByRole('radio', { name: U['export.format.csv'] })).toHaveAttribute('aria-checked', 'true');
    await user.click(screen.getByRole('button', { name: U['export.download'] }));
    expect(await screen.findByRole('status')).toHaveTextContent(fill('export.started', { name: 'rozgor-amallar-2026-10-01_2026-10-31.csv' }));
    expect(mock.find('GET', /\/export\/transactions\.csv$/)).toHaveLength(1);
    expect(mock.find('GET', /\/export\/transactions\.xlsx$/)).toHaveLength(0);
    expect(clicks).toEqual(['rozgor-amallar-2026-10-01_2026-10-31.csv']);
    // UTF-8 with a BOM, so Excel reads the Uzbek letters right.
    const bytes = new Uint8Array(await created[0]!.arrayBuffer());
    expect([...bytes.slice(0, 3)]).toEqual([0xef, 0xbb, 0xbf]);
    expect(new TextDecoder().decode(bytes)).toMatch(/^Sana;Turi;Summa/);
    // Back to Excel: the next download is a workbook.
    await user.click(screen.getByRole('radio', { name: U['export.format.xlsx'] }));
    expect(screen.queryByRole('status')).toBeNull();
    await user.click(screen.getByRole('button', { name: U['export.download'] }));
    await screen.findByText(fill('export.started', { name: 'rozgor-amallar-2026-10-01_2026-10-31.xlsx' }));
    expect(mock.find('GET', /\/export\/transactions\.xlsx$/)).toHaveLength(1);
  });

  it('a range the server would refuse is stopped before any request', async () => {
    const { user, mock } = await open('/export');
    const from = await screen.findByLabelText(U['export.from']);
    await user.clear(from);
    await user.type(from, '2025-01-01');
    expect(screen.getByRole('alert')).toHaveTextContent(U['export.err.tooLong']);
    expect(screen.getByRole('button', { name: U['export.download'] })).toBeDisabled();
    expect(mock.find('GET', /\/export\//)).toHaveLength(0);
  });

  it('Telegram on a phone: "Botda olish" is the main action and the file arrives in the bot chat', async () => {
    const openLink = vi.fn();
    const openTelegramLink = vi.fn();
    const { user, mock } = await open('/export', {}, undefined, telegram('android', openLink, openTelegramLink));
    await user.click(await screen.findByRole('radio', { name: U['export.preset.lastMonth'] }));
    // No share sheet for files here: no "save on this device" button that could only fail.
    expect(screen.queryByRole('button', { name: U['export.saveHere'] })).toBeNull();
    expect(screen.getByText(U['export.viaBotHint'])).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: U['export.viaBot'] }));
    const status = await screen.findByRole('status');
    expect(status).toHaveTextContent(fill('export.bot.sent', { bot: 'rozgor_dev_bot' }));
    const posts = mock.find('POST', /\/export\/transactions\/send$/);
    expect(posts).toHaveLength(1);
    expect(posts[0]!.status).toBe(202);
    expect(posts[0]!.body).toEqual({ from: '2026-09-30T19:00:00.000Z', to: '2026-10-31T19:00:00.000Z', format: 'xlsx' });
    expect(mock.find('GET', /\/export\//)).toHaveLength(0);
    await user.click(within(status).getByRole('button', { name: U['export.openBot'] }));
    expect(openTelegramLink).toHaveBeenCalledWith('https://t.me/rozgor_dev_bot');
    const csvSection = (screen.getByRole('heading', { name: U['export.csv'] })).closest('section')!;
    await user.click(within(csvSection).getByRole('button', { name: U['export.openBrowser'] }));
    expect(openLink).toHaveBeenCalledWith(`${window.location.origin}/export?from=2026-10-01&to=2026-10-31&format=xlsx`);
    // The bot sends the CSV just as well.
    await user.click(screen.getByRole('radio', { name: U['export.format.csv'] }));
    await user.click(screen.getByRole('button', { name: U['export.viaBot'] }));
    await screen.findByText(fill('export.bot.sent', { bot: 'rozgor_dev_bot' }));
    expect(mock.find('POST', /\/export\/transactions\/send$/)[1]!.body).toEqual({ from: '2026-09-30T19:00:00.000Z', to: '2026-10-31T19:00:00.000Z', format: 'csv' });
  });

  it('"Botda olish": asked too often (429) and bot not configured (503) are explained', async () => {
    const { user } = await open('/export', {}, undefined, telegram('android'));
    const button = await screen.findByRole('button', { name: U['export.viaBot'] });
    for (let i = 0; i < 3; i++) {
      await user.click(button);
      await screen.findByText(fill('export.bot.sent', { bot: 'rozgor_dev_bot' }));
    }
    await user.click(button);
    expect(await screen.findByRole('alert')).toHaveTextContent(U['export.bot.tooOften']);

    document.body.innerHTML = '';
    const openLink = vi.fn();
    const off = override('POST', /\/export\/transactions\/send$/, () => jsonResponse(503, { error: { code: 'telegram_not_configured', message: 'x' } }));
    const second = await open('/export', {}, off, telegram('android', openLink));
    await second.user.click(await screen.findByRole('button', { name: U['export.viaBot'] }));
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent(U['export.bot.unavailable']);
    await second.user.click(within(alert).getByRole('button', { name: U['export.openBrowser'] }));
    expect(openLink).toHaveBeenCalledTimes(1);
  });

  it('Telegram for iOS: share() refused for lack of a tap keeps the file, and the next tap shares it at once', async () => {
    let calls = 0;
    const share = vi.fn(async () => {
      calls++;
      if (calls === 1) throw new DOMException('needs a gesture', 'NotAllowedError');
    });
    await withShare(share, async () => {
      const { user, mock } = await open('/export', {}, undefined, telegram('ios'));
      await user.click(within(await csvSection()).getByRole('button', { name: U['export.saveHere'] }));
      const ready = await screen.findByRole('status');
      expect(ready).toHaveTextContent(U['export.shareReady']);
      await user.click(within(ready).getByRole('button', { name: U['export.shareNow'] }));
      expect(await screen.findByText(U['export.shared'])).toBeInTheDocument();
      // One fetch: the second tap reused the file.
      expect(mock.find('GET', /\/export\/transactions\.xlsx$/)).toHaveLength(1);
      expect(share).toHaveBeenCalledTimes(2);
      expect(share).toHaveBeenLastCalledWith(expect.objectContaining({ title: fileNow }));
    });
  });

  it('Telegram for iOS: refused again on the tap, so the other ways are offered', async () => {
    const share = vi.fn(async () => {
      throw new DOMException('no', 'NotAllowedError');
    });
    await withShare(share, async () => {
      const { user } = await open('/export', {}, undefined, telegram('ios'));
      await user.click(within(await csvSection()).getByRole('button', { name: U['export.saveHere'] }));
      await user.click(within(await screen.findByRole('status')).getByRole('button', { name: U['export.shareNow'] }));
      const text = await screen.findByText(U['export.shareRefused']);
      const box = text.closest('[role="status"]') as HTMLElement;
      expect(box).toHaveTextContent(U['export.fallback.csv']);
      expect(within(box).getByRole('button', { name: U['export.viaBot'] })).toBeInTheDocument();
      expect(within(box).getByRole('button', { name: U['export.openBrowser'] })).toBeInTheDocument();
      expect(within(box).getByRole('button', { name: U['export.shareNow'] })).toBeInTheDocument();
    });
  });

  it('Telegram Desktop: the download is only said to have started, with the bot and the browser as ways out', async () => {
    const { clicks } = stubAnchor();
    const { user } = await open('/export', {}, undefined, telegram('tdesktop'));
    await user.click(within(await csvSection()).getByRole('button', { name: U['export.saveHere'] }));
    const status = await screen.findByRole('status');
    expect(status).toHaveTextContent(fill('export.started', { name: fileNow }));
    expect(status).toHaveTextContent(U['export.startedHintTelegram']);
    expect(within(status).getByRole('button', { name: U['export.viaBot'] })).toBeInTheDocument();
    expect(within(status).getByRole('button', { name: U['export.openBrowser'] })).toBeInTheDocument();
    expect(clicks).toEqual([fileNow]);
  });

  it('Telegram: the owner`s full copy points to /nusxa in the bot, and to the browser', async () => {
    const openLink = vi.fn();
    const openTelegramLink = vi.fn();
    const { user, mock } = await open('/export', {}, undefined, telegram('android', openLink, openTelegramLink));
    const section = (await screen.findByRole('heading', { name: U['export.household'] })).closest('section')!;
    expect(within(section).getByText(U['export.copyTelegram'])).toBeInTheDocument();
    expect(within(section).queryByRole('button', { name: U['export.saveHere'] })).toBeNull();
    await user.click(await within(section).findByRole('button', { name: U['export.openBot'] }));
    expect(openTelegramLink).toHaveBeenCalledWith('https://t.me/rozgor_dev_bot');
    await user.click(within(section).getByRole('button', { name: U['export.openBrowser'] }));
    expect(openLink).toHaveBeenCalledWith(`${window.location.origin}/export`);
    expect(mock.find('GET', /\/export\/household\.json$/)).toHaveLength(0);
  });
});

describe('family Telegram group', () => {
  it('owner: switches what is sent, and unlinks; then the three steps appear', async () => {
    const { user, mock } = await open('/households/100');
    const section = (await screen.findByRole('heading', { name: U['group.title'] })).closest('section')!;
    expect(await within(section).findByText(fill('group.linked', { title: 'Karimovlar oilasi' }))).toBeInTheDocument();
    const weekly = within(section).getByRole('switch', { name: new RegExp(U['group.weekly']) });
    const monthly = within(section).getByRole('switch', { name: new RegExp(U['group.monthly']) });
    expect(weekly).toBeChecked();
    expect(monthly).not.toBeChecked();
    await user.click(monthly);
    await waitFor(() => expect(monthly).toBeChecked());
    expect(mock.find('PATCH', /\/chat$/)[0]!.body).toEqual({ monthlyReport: true });

    await user.click(within(section).getByRole('button', { name: U['group.unlink'] }));
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: U['group.unlink'] }));
    expect(await screen.findByText(U['group.notLinked'])).toBeInTheDocument();
    expect(mock.find('DELETE', /\/chat$/)).toHaveLength(1);
    expect(screen.getByText(fill('group.step1', { bot: 'rozgor_dev_bot' }))).toBeInTheDocument();
    expect(screen.getByText(U['group.step2'])).toBeInTheDocument();
    expect(screen.getByText(U['group.step3'])).toBeInTheDocument();
  });
});

describe('error wording', () => {
  const err = (status: number, code: string, details?: Record<string, unknown>) => new ApiError(status, code, 'x', details);
  it('limit, conflict, archived and field reasons per action', () => {
    expect(planErrorKey(err(409, 'limit_reached'), 'budget')).toBe('budget.err.limit');
    expect(planErrorKey(err(409, 'limit_reached', { limit: 'goals' }), 'goal')).toBe('goal.err.limit');
    expect(planErrorKey(err(409, 'limit_reached', { limit: 'accounts' }), 'goal')).toBe('goal.err.limitAccounts');
    expect(planErrorKey(err(409, 'conflict'), 'budget')).toBe('budget.err.conflict');
    expect(planErrorKey(err(409, 'conflict'), 'goal')).toBe('goal.err.conflict');
    expect(planErrorKey(err(422, 'archived'), 'goal')).toBe('goal.err.accountArchived');
    expect(planErrorKey(err(422, 'validation_failed', { fields: { categoryId: 'kind_mismatch' } }), 'budget')).toBe('budget.err.kind');
    expect(planErrorKey(err(422, 'validation_failed', { fields: { accountId: 'currency_mismatch' } }), 'goal')).toBe('goal.err.currency');
    expect(planErrorKey(err(403, 'forbidden'), 'goal')).toBe('error.forbidden');
    expect(planErrorKey(new TypeError('fetch failed'), 'export')).toBe('error.network');
    expect(planErrorKey(err(503, 'telegram_not_configured'), 'exportBot')).toBe('export.bot.unavailable');
    expect(planErrorKey(err(429, 'rate_limited'), 'exportBot')).toBe('export.bot.tooOften');
  });
});
