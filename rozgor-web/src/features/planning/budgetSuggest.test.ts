import { describe, expect, it, vi } from 'vitest';
import { ApiError } from '../../api/errors';
import type { Budget, BudgetInput, BudgetSuggestion, Category } from '../../api/types';
import { makeAccount, makeCategory } from '../../test/fixtures';
import {
  DEFAULT_ALERT_PERCENT,
  basisMonths,
  budgetBodies,
  budgetCurrencies,
  createInTurn,
  dealtWith,
  miniBars,
  offeredSuggestions,
  selectedRows,
  stillOffered,
  suggestionFor,
  suggestionKey,
} from './budgetSuggest';

const categories: Category[] = [
  makeCategory({ id: 1, kind: 'expense', name: 'Oziq-ovqat', icon: 'basket' }),
  makeCategory({ id: 11, kind: 'expense', name: 'Bozor', parentId: 1 }),
  makeCategory({ id: 2, kind: 'expense', name: 'Transport', icon: 'bus' }),
  makeCategory({ id: 3, kind: 'expense', name: 'Jurnallar', archived: true }),
  makeCategory({ id: 4, kind: 'expense', name: 'Sirli xarajat', systemKey: 'secret', archived: true }),
  makeCategory({ id: 5, kind: 'income', name: 'Ish haqi' }),
  makeCategory({ id: 6, kind: 'expense', name: 'Kafe' }),
];
const lookupsOf = (list: Category[]) => ({ categories: list, category: (id: number | null | undefined) => list.find((c) => c.id === id) });
const lookups = lookupsOf(categories);

const item = (categoryId: number | null, suggestedMinor: number, over: Partial<BudgetSuggestion> = {}): BudgetSuggestion => ({
  categoryId,
  currency: 'UZS',
  monthsMinor: [suggestedMinor, suggestedMinor, suggestedMinor],
  usualMinor: suggestedMinor,
  suggestedMinor,
  ...over,
});
const budget = (categoryId: number | null, over: Partial<Budget> = {}): Budget => ({
  id: 900 + (categoryId ?? 0),
  categoryId,
  currency: 'UZS',
  amountMinor: 100_000,
  alertPercent: 80,
  archived: false,
  spentMinor: 0,
  remainingMinor: 100_000,
  percent: 0,
  safeToSpendTodayMinor: null,
  ...over,
});
const offer = (items: BudgetSuggestion[], budgets: Budget[] = [], currencies = ['UZS', 'USD'], list = lookups) =>
  offeredSuggestions(items, { budgets, lookups: list, currencies });
const keys = (rows: { key: string }[]) => rows.map((r) => r.key);

describe('budget suggestions: what is offered', () => {
  it('keeps the server`s order and reads the amounts exactly', () => {
    const rows = offer([item(null, 1_500_000_000, { monthsMinor: [2_019_900_000, 1_530_800_000, 809_700_000], usualMinor: 1_453_466_667 }), item(1, 620_000_000), item(2, 230_000_000)]);
    expect(keys(rows)).toEqual(['UZS:all', 'UZS:1', 'UZS:2']);
    expect(rows[0]).toMatchObject({ categoryId: null, category: null, name: null, months: [2_019_900_000n, 1_530_800_000n, 809_700_000n], usual: 1_453_466_667n, suggested: 1_500_000_000n, suggestedMinor: 1_500_000_000 });
    expect(rows[1]).toMatchObject({ category: categories[0], name: 'Oziq-ovqat' });
  });

  it('an active budget with the same key is not offered again; an archived one or another currency`s is no obstacle', () => {
    const items = [item(null, 1_000), item(1, 1_000), item(2, 1_000), item(6, 1_000), item(null, 500, { currency: 'USD' })];
    const budgets = [budget(null), budget(1), budget(2, { archived: true }), budget(6, { currency: 'USD' })];
    expect(keys(offer(items, budgets))).toEqual(['UZS:2', 'UZS:6', 'USD:all']);
  });

  it('a category the form could not save is never offered', () => {
    // Archived, a subcategory, income, "Sirli xarajat", unknown.
    const items = [3, 11, 5, 4, 77, 2].map((id) => item(id, 1_000));
    expect(keys(offer(items))).toEqual(['UZS:2']);
  });

  it('only in a currency the form offers: the household`s own or an active account`s', () => {
    const currencies = budgetCurrencies('UZS', [makeAccount({ id: 1, currency: 'UZS' }), makeAccount({ id: 2, currency: 'USD' }), makeAccount({ id: 3, currency: 'EUR', archived: true }), makeAccount({ id: 4, currency: 'USD' })]);
    expect(currencies).toEqual(['UZS', 'USD']);
    expect(keys(offer([item(null, 1_000, { currency: 'EUR' }), item(null, 1_000, { currency: 'USD' })], [], currencies))).toEqual(['USD:all']);
  });

  it('an item the API could not carry is left out; a repeated key is offered once', () => {
    const items = [
      item(1, 1_000, { monthsMinor: [1_000, 1_000] }),
      item(1, 1_000, { monthsMinor: [1_000, -5, 1_000] }),
      item(1, 0),
      item(1, 2 ** 53),
      item(2, 1_000, { usualMinor: 1.5 }),
      item(6, 1_000),
      item(6, 2_000),
    ];
    const rows = offer(items);
    expect(keys(rows)).toEqual(['UZS:6']);
    expect(rows[0]!.suggestedMinor).toBe(1_000);
  });

  it('a category whose name another active top-level category shares is told apart by its subcategories', () => {
    const list = [
      ...categories,
      makeCategory({ id: 20, kind: 'expense', name: 'boshqa ' }),
      makeCategory({ id: 21, kind: 'expense', name: 'Boshqa' }),
      makeCategory({ id: 22, kind: 'expense', name: 'Kitoblar', parentId: 21 }),
      makeCategory({ id: 23, kind: 'expense', name: 'Eski', parentId: 21, archived: true }),
      makeCategory({ id: 24, kind: 'expense', name: 'Jurnallar', parentId: 21 }),
      makeCategory({ id: 25, kind: 'expense', name: 'Gazetalar', parentId: 21 }),
      makeCategory({ id: 26, kind: 'expense', name: 'Transport', archived: true }),
    ];
    const rows = offer([item(20, 1_000), item(21, 1_000), item(2, 1_000)], [], ['UZS'], lookupsOf(list));
    // No subcategories: the name as it is (the icon tells them apart); an archived twin does not count.
    expect(rows.map((r) => r.name)).toEqual(['boshqa ', 'Boshqa (Kitoblar, Jurnallar, …)', 'Transport']);
  });
});

describe('budget suggestions: the form, the chart, the plan', () => {
  it('the suggestion for the form`s current key', () => {
    const items = [item(null, 1_000), item(1, 2_000), item(1, 300, { currency: 'USD' })];
    expect(suggestionFor(items, { categoryId: null, currency: 'UZS' })?.suggestedMinor).toBe(1_000);
    expect(suggestionFor(items, { categoryId: 1, currency: 'USD' })?.suggestedMinor).toBe(300);
    expect(suggestionFor(items, { categoryId: 2, currency: 'UZS' })).toBeUndefined();
    expect(suggestionFor(undefined, { categoryId: null, currency: 'UZS' })).toBeUndefined();
    expect(suggestionKey({ categoryId: null, currency: 'UZS' })).toBe('UZS:all');
  });

  it('the three months, oldest first; an unreadable list names none', () => {
    expect(basisMonths(['2026-11', '2026-12', '2027-01'])).toEqual([
      { year: 2026, month: 11 },
      { year: 2026, month: 12 },
      { year: 2027, month: 1 },
    ]);
    expect(basisMonths(['2026-08', '2026-09'])).toBeNull();
    expect(basisMonths(['2026-08', 'sep', '2026-10'])).toBeNull();
  });

  it('bars against the tallest month; any spending is at least a sliver', () => {
    expect(miniBars([2_019_900_000n, 1_530_800_000n, 809_700_000n])).toEqual([100, 75, 40]);
    expect(miniBars([10_800_000n, 123_500_000n, 0n])).toEqual([8, 100, 0]);
    expect(miniBars([0n, 0n, 0n])).toEqual([0, 0, 0]);
  });

  it('the ticked rows, in order, become createBudget bodies with the usual alert level', () => {
    const rows = offer([item(null, 1_500_000_000), item(2, 230_000_000), item(1, 620_000_000, { currency: 'USD' })]);
    const ticked = selectedRows(rows, new Set(['UZS:2']));
    expect(budgetBodies(ticked)).toEqual([
      { categoryId: null, currency: 'UZS', amountMinor: 1_500_000_000, alertPercent: DEFAULT_ALERT_PERCENT },
      { categoryId: 1, currency: 'USD', amountMinor: 620_000_000, alertPercent: 80 },
    ]);
  });
});

describe('budget suggestions: creating in turn', () => {
  const bodies: BudgetInput[] = [1, 2, 6, 7].map((id) => ({ categoryId: id, currency: 'UZS', amountMinor: 1_000, alertPercent: 80 }));
  const failingAt = (id: number, error: Error) =>
    vi.fn(async (body: BudgetInput) => {
      if (body.categoryId === id) throw error;
      return body;
    });

  it('one after another, in order, with the progress', async () => {
    const create = vi.fn(async (body: BudgetInput) => body);
    const progress = vi.fn<(done: number) => void>();
    expect(await createInTurn(bodies, create, progress)).toEqual({ created: 4, skipped: 0, stopped: null });
    expect(create.mock.calls.map(([b]) => b.categoryId)).toEqual([1, 2, 6, 7]);
    expect(progress.mock.calls.map(([n]) => n)).toEqual([1, 2, 3, 4]);
  });

  it('a budget that appeared meanwhile (409 conflict) is skipped and the rest go on', async () => {
    const create = failingAt(2, new ApiError(409, 'conflict', 'x'));
    expect(await createInTurn(bodies, create)).toEqual({ created: 3, skipped: 1, stopped: null });
    expect(create).toHaveBeenCalledTimes(4);
  });

  it('the household`s limit stops it there; what was created stays', async () => {
    const limit = new ApiError(409, 'limit_reached', 'x', { limit: 'budgets', max: 100 });
    const create = failingAt(6, limit);
    const progress = vi.fn<(done: number) => void>();
    expect(await createInTurn(bodies, create, progress)).toEqual({ created: 2, skipped: 0, stopped: { error: limit } });
    expect(create).toHaveBeenCalledTimes(3);
    expect(progress).toHaveBeenCalledTimes(2);
  });

  it('the rows a run dealt with leave at once, and are forgotten once the server stops offering them', () => {
    const rows = offer([item(1, 1_000), item(2, 1_000), item(6, 1_000)]);
    // Created, found set already, then the limit: the third was not dealt with.
    expect(dealtWith(rows, { created: 1, skipped: 1, stopped: { error: new Error('limit') } })).toEqual(['UZS:1', 'UZS:2']);
    expect(dealtWith(rows, { created: 3, skipped: 0, stopped: null })).toEqual(['UZS:1', 'UZS:2', 'UZS:6']);

    const dealt = new Set(['UZS:1', 'UZS:2']);
    // The lists are not back yet: the server still offers both.
    expect(stillOffered(dealt, rows)).toBe(dealt);
    // Back: UZS:1 has its budget now; UZS:2 is still offered (as the server sees it).
    expect([...stillOffered(dealt, rows.slice(1))]).toEqual(['UZS:2']);
    expect(stillOffered(dealt, []).size).toBe(0);
  });

  it('any other error stops it too, a network failure included', async () => {
    const archived = new ApiError(422, 'archived', 'x');
    expect(await createInTurn(bodies, failingAt(1, archived))).toEqual({ created: 0, skipped: 0, stopped: { error: archived } });
    const offline = new TypeError('Failed to fetch');
    expect(await createInTurn(bodies, failingAt(7, offline))).toEqual({ created: 3, skipped: 0, stopped: { error: offline } });
  });
});
