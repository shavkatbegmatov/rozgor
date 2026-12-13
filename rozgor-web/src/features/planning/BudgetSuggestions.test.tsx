import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import type { MockOptions } from '../../api/mock';
import type { Category } from '../../api/types';
import { uz } from '../../i18n/uz';
import { formatMoney } from '../../lib/money';
import { browserShell, type Shell } from '../../shell/ShellContext';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';
import { uzPlan } from './strings';

/**
 * «Tarixdan taklif» on the Budgets screen, over the seeded mock with the clock fixed (Date only) to
 * 15 November 2026, 12:00 in Tashkent. The mock then suggests, from August–October, the overall UZS
 * limit and seven categories; the overall limit, Oziq-ovqat, Kafe va restoran and Uy-roʻzgʻor already
 * have budgets, so the screen offers Transport (2 300 000 soʻm), Salomatlik (920 000), Kommunal
 * (820 000) and Bolalar (450 000).
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const U = { ...uz, ...uzPlan };
type Key = keyof typeof U;
const fill = (key: Key, params: Record<string, string | number> = {}) =>
  Object.entries(params).reduce<string>((s, [k, v]) => s.replace(`{${k}}`, String(v)), U[key]);
const money = (minor: number) => formatMoney(minor, 'UZS');
/** Text as `getByText` sees it: its default normalizer turns the no-break spaces of an amount into spaces. */
const txt = (s: string) => s.replace(/\s+/g, ' ');
const FOLLOWING = Node.DOCUMENT_POSITION_FOLLOWING;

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
  /** A category's id by its name, from the categories the screen loaded. */
  const id = (name: string) => (mock.find('GET', /\/categories$/)[0]!.response as { items: Category[] }).items.find((c) => c.name === name)!.id;
  return { user, mock, id };
}

const findSection = async () => (await screen.findByRole('heading', { name: U['budget.suggest.title'] })).closest('section')!;
const itemName = (name: string, suggestedMinor: number) => fill('budget.suggest.item', { name, amount: money(suggestedMinor) });

/** Answers `method` on paths matching `pattern` with `respond`; everything else goes to the mock. */
const override =
  (method: string, pattern: RegExp, respond: (request: Request) => Response | Promise<Response>) =>
  (inner: FetchLike): FetchLike =>
  async (request) =>
    request.method === method && pattern.test(new URL(request.url).pathname) ? respond(request) : inner(request);
const noBudgets = override('GET', /\/budgets$/, () => jsonResponse(200, { month: '2026-11', items: [] }));

describe('budget suggestions', () => {
  it('owner, current month: the rows not budgeted yet, all ticked, between the lists and the add button', async () => {
    const { mock } = await open('/budgets');
    const section = await findSection();
    const boxes = within(section).getAllByRole('checkbox');
    expect(boxes.map((b) => b.getAttribute('aria-label'))).toEqual([
      itemName('Transport', 230_000_000),
      itemName('Salomatlik', 92_000_000),
      itemName('Kommunal', 82_000_000),
      itemName('Bolalar', 45_000_000),
    ]);
    expect(boxes.every((b) => (b as HTMLInputElement).checked)).toBe(true);
    // The server also suggested the overall limit, Oziq-ovqat, Kafe va restoran and Uy-roʻzgʻor: those have budgets.
    expect((mock.find('GET', /\/budgets\/suggestions$/)[0]!.response as { items: unknown[] }).items).toHaveLength(8);
    expect(within(section).queryByText(U['budget.overall'])).toBeNull();

    // The months in words (the bars are only drawn), then the average in whole soʻm.
    const months = [`Avgust: ${money(176_200_000)}`, `Sentabr: ${money(444_200_000)}`, `Oktabr: ${money(55_600_000)}`].join(', ');
    expect(boxes[0]).toHaveAccessibleDescription(`${months}. ${fill('budget.suggest.usual', { amount: money(225_333_300) })}`);
    expect(section).toHaveTextContent(fill('budget.suggest.basis', { from: 'avgust', to: 'oktabr' }));
    expect(within(section).getByRole('button', { name: fill('budget.suggest.apply', { count: 4 }) })).toBeEnabled();

    const lists = screen.getByRole('heading', { name: U['budget.byCategory'] }).closest('section')!;
    const add = screen.getAllByRole('button', { name: U['budget.add'] }).at(-1)!;
    expect(lists.compareDocumentPosition(section) & FOLLOWING).toBeTruthy();
    expect(section.compareDocumentPosition(add) & FOLLOWING).toBeTruthy();
    // The section says that a limit blocks nothing: the screen's own line is not repeated.
    expect(screen.queryByText(U['budget.intro'])).toBeNull();
  });

  it('not for a viewer: nothing is asked', async () => {
    const { mock } = await open('/budgets', { role: 'viewer' });
    await screen.findByRole('heading', { name: U['budget.overall'] });
    expect(await screen.findByText(U['budget.intro'])).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: U['budget.suggest.title'] })).toBeNull();
    expect(mock.find('GET', /\/budgets\/suggestions$/)).toHaveLength(0);
  });

  it('not on a past month: switching back hides them, opening one asks nothing', async () => {
    const { user } = await open('/budgets');
    await findSection();
    await user.click(screen.getByRole('button', { name: U['plan.prevMonth'] }));
    expect(await screen.findByText(U['budget.pastMonth'])).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: U['budget.suggest.title'] })).toBeNull();

    document.body.innerHTML = '';
    const past = await open('/budgets?month=2026-10');
    await screen.findByText(U['budget.pastMonth']);
    expect(past.mock.find('GET', /\/budgets\/suggestions$/)).toHaveLength(0);
  });

  it('sets the ticked ones in order, once on a double tap, and refreshes the lists once', async () => {
    const haptic = vi.fn();
    const { user, mock, id } = await open('/budgets', {}, undefined, { ...browserShell, haptic });
    const section = await findSection();
    const salomatlik = within(section).getByRole('checkbox', { name: itemName('Salomatlik', 92_000_000) });
    await user.click(salomatlik);
    expect(salomatlik).not.toBeChecked();
    const lists = mock.find('GET', /\/budgets$/).length;

    await user.dblClick(within(section).getByRole('button', { name: fill('budget.suggest.apply', { count: 3 }) }));
    expect(await within(section).findByText(fill('budget.suggest.created', { count: 3 }))).toBeInTheDocument();
    expect(mock.find('POST', /\/budgets$/).map((r) => r.body)).toEqual([
      { categoryId: id('Transport'), currency: 'UZS', amountMinor: 230_000_000, alertPercent: 80 },
      { categoryId: id('Kommunal'), currency: 'UZS', amountMinor: 82_000_000, alertPercent: 80 },
      { categoryId: id('Bolalar'), currency: 'UZS', amountMinor: 45_000_000, alertPercent: 80 },
    ]);
    expect(haptic).toHaveBeenCalledWith('success');

    // The new budgets join the list and leave the suggestions; the unticked row stays, unticked.
    const byCategory = screen.getByRole('heading', { name: U['budget.byCategory'] }).closest('section')!;
    expect(await within(byCategory).findByRole('link', { name: /^Transport:/ })).toBeInTheDocument();
    await waitFor(() => expect(within(section).getAllByRole('checkbox')).toHaveLength(1));
    expect(within(section).getByRole('checkbox', { name: itemName('Salomatlik', 92_000_000) })).not.toBeChecked();
    expect(mock.find('GET', /\/budgets$/)).toHaveLength(lists + 1);
  });

  it('a budget set meanwhile (409 conflict) is skipped, the rest are set', async () => {
    const { user, mock, id } = await open('/budgets');
    const section = await findSection();
    // Someone else sets Salomatlik while the list is on the screen.
    await mock.fetch(
      new Request('http://app.test/api/v1/households/100/budgets', { method: 'POST', body: JSON.stringify({ categoryId: id('Salomatlik'), amountMinor: 50_000_000 }), headers: { 'Content-Type': 'application/json' } }),
    );
    await user.click(within(section).getByRole('button', { name: fill('budget.suggest.apply', { count: 4 }) }));
    expect(await within(section).findByText(fill('budget.suggest.created', { count: 3 }))).toBeInTheDocument();
    expect(within(section).getByText(fill('budget.suggest.skipped', { count: 1 }))).toBeInTheDocument();
    expect(within(section).queryByRole('alert')).toBeNull();
    expect(mock.find('POST', /\/budgets$/).slice(1).map((r) => r.status)).toEqual([201, 409, 201, 201]);
  });

  it('the household`s budget limit stops it there and says so; what was set stays', async () => {
    let attempts = 0;
    const limit = (inner: FetchLike): FetchLike => async (request) => {
      if (request.method === 'POST' && /\/budgets$/.test(new URL(request.url).pathname) && ++attempts > 1) {
        return jsonResponse(409, { error: { code: 'limit_reached', message: 'x', details: { limit: 'budgets', max: 100 } } });
      }
      return inner(request);
    };
    const haptic = vi.fn();
    const { user, mock } = await open('/budgets', {}, limit, { ...browserShell, haptic });
    const section = await findSection();
    await user.click(within(section).getByRole('button', { name: fill('budget.suggest.apply', { count: 4 }) }));
    expect(await within(section).findByRole('alert')).toHaveTextContent(U['budget.err.limit']);
    expect(within(section).getByText(fill('budget.suggest.created', { count: 1 }))).toBeInTheDocument();
    expect(attempts).toBe(2);
    expect(mock.find('POST', /\/budgets$/)).toHaveLength(1);
    expect(haptic).toHaveBeenCalledWith('error');
    // Transport is set; the other three are still offered, ticked.
    await waitFor(() => expect(within(section).getAllByRole('checkbox')).toHaveLength(3));
  });

  it('the pencil opens the form filled with the suggestion; the user adjusts and saves', async () => {
    const { user, mock, id } = await open('/budgets');
    const section = await findSection();
    await user.click(within(section).getByRole('button', { name: fill('budget.suggest.adjust', { name: 'Kommunal' }) }));
    const dialog = await screen.findByRole('dialog', { name: U['budget.new'] });
    expect(within(dialog).getByRole('radio', { name: U['budget.kind.category'] })).toBeChecked();
    expect(within(dialog).getByLabelText(U['budget.category'])).toHaveValue(String(id('Kommunal')));
    const amount = within(dialog).getByLabelText(U['budget.amount']);
    expect(amount).toHaveValue('820 000');
    // Already at the suggestion: the average is said, the "use it" button is not there.
    expect(within(dialog).getByText(txt(fill('budget.suggest.usualHint', { amount: money(81_100_000) })))).toBeInTheDocument();
    expect(within(dialog).queryByRole('button', { name: fill('budget.suggest.use', { amount: money(82_000_000) }) })).toBeNull();

    await user.clear(amount);
    await user.type(amount, '900000');
    await user.selectOptions(within(dialog).getByLabelText(U['budget.alert']), fill('budget.alertOption', { percent: 90 }));
    await user.click(within(dialog).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(mock.find('POST', /\/budgets$/).map((r) => r.body)).toEqual([{ categoryId: id('Kommunal'), currency: 'UZS', amountMinor: 90_000_000, alertPercent: 90 }]);
    await waitFor(() => expect(within(section).queryByRole('checkbox', { name: itemName('Kommunal', 82_000_000) })).toBeNull());
    expect(within(section).getAllByRole('checkbox')).toHaveLength(3);
  });

  it('the form: the average under the amount, and a button that puts the suggestion in', async () => {
    const { user, mock } = await open('/budgets');
    await findSection();
    // Editing the overall limit (8 752 000 soʻm): the server suggests 15 000 000.
    const overall = screen.getByRole('heading', { name: U['budget.overall'] }).closest('section')!;
    await user.click(within(overall).getByRole('button', { name: fill('plan.editLabel', { name: U['budget.overall'] }) }));
    let dialog = await screen.findByRole('dialog', { name: U['budget.editTitle'] });
    expect(within(dialog).getByText(txt(fill('budget.suggest.usualHint', { amount: money(1_453_466_700) })))).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: fill('budget.suggest.use', { amount: money(1_500_000_000) }) }));
    expect(within(dialog).getByLabelText(U['budget.amount'])).toHaveValue('15 000 000');
    expect(within(dialog).queryByRole('button', { name: fill('budget.suggest.use', { amount: money(1_500_000_000) }) })).toBeNull();
    await user.click(within(dialog).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(mock.find('PATCH', /\/budgets\/\d+$/)[0]!.body).toEqual({ amountMinor: 1_500_000_000 });

    // A new budget: nothing until a category is chosen; then that category's suggestion, if it has one.
    await user.click(screen.getAllByRole('button', { name: U['budget.add'] }).at(-1)!);
    dialog = await screen.findByRole('dialog', { name: U['budget.new'] });
    expect(within(dialog).queryByText(/^Oldingi 3 oyda/)).toBeNull();
    const category = within(dialog).getByLabelText(U['budget.category']);
    await user.selectOptions(category, 'Transport');
    expect(within(dialog).getByText(txt(fill('budget.suggest.usualHint', { amount: money(225_333_300) })))).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: fill('budget.suggest.use', { amount: money(230_000_000) }) }));
    expect(within(dialog).getByLabelText(U['budget.amount'])).toHaveValue('2 300 000');
    await user.selectOptions(category, 'Dam olish');
    expect(within(dialog).queryByText(/^Oldingi 3 oyda/)).toBeNull();
  });

  it('no budgets yet: the suggestions are the main content, the add button follows them', async () => {
    const { mock } = await open('/budgets', {}, noBudgets);
    const section = await findSection();
    expect(within(section).getAllByRole('checkbox').map((b) => b.getAttribute('aria-label'))).toEqual([
      itemName(U['budget.overall'], 1_500_000_000),
      itemName('Oziq-ovqat', 620_000_000),
      itemName('Transport', 230_000_000),
      itemName('Kafe va restoran', 140_000_000),
      itemName('Salomatlik', 92_000_000),
      itemName('Kommunal', 82_000_000),
      itemName('Uy-roʻzgʻor', 65_000_000),
      itemName('Bolalar', 45_000_000),
    ]);
    const title = screen.getByRole('heading', { name: U['budget.empty.title'] });
    const adds = screen.getAllByRole('button', { name: U['budget.add'] });
    expect(title.compareDocumentPosition(section) & FOLLOWING).toBeTruthy();
    expect(section.compareDocumentPosition(adds.at(-1)!) & FOLLOWING).toBeTruthy();
    expect(screen.queryByText(U['budget.intro'])).toBeNull();
    expect(mock.find('GET', /\/budgets\/suggestions$/)).toHaveLength(1);
  });

  it('no budgets and no history yet: one quiet line above the usual button', async () => {
    const empty = (inner: FetchLike) => noBudgets(override('GET', /\/budgets\/suggestions$/, () => jsonResponse(200, { baselineMonths: ['2026-08', '2026-09', '2026-10'], items: [] }))(inner));
    await open('/budgets', {}, empty);
    const line = await screen.findByText(U['budget.suggest.notYet']);
    expect(screen.getByText(U['budget.intro'])).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: U['budget.suggest.title'] })).toBeNull();
    const adds = screen.getAllByRole('button', { name: U['budget.add'] });
    expect(line.compareDocumentPosition(adds.at(-1)!) & FOLLOWING).toBeTruthy();
  });

  it('a failed request leaves the screen as it was: no section, no line, no error', async () => {
    const failing = (inner: FetchLike) => noBudgets(override('GET', /\/budgets\/suggestions$/, () => jsonResponse(500, { error: { code: 'internal', message: 'x' } }))(inner));
    await open('/budgets', {}, failing);
    expect(await screen.findByRole('heading', { name: U['budget.empty.title'] })).toBeInTheDocument();
    expect(screen.getByText(U['budget.intro'])).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByText(U['budget.suggest.notYet'])).toBeNull());
    expect(screen.queryByRole('heading', { name: U['budget.suggest.title'] })).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.getAllByRole('button', { name: U['budget.add'] }).length).toBeGreaterThan(0);
  });
});
