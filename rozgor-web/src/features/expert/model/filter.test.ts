import { describe, expect, it } from 'vitest';
import { buildSet, buildToggleDelete } from './draft';
import {
  EMPTY_FILTERS,
  activeFilterCount,
  applyFilters,
  compileFilters,
  createSearchIndex,
  facetCounts,
  linkKinds,
  normalizeText,
  type Filters,
} from './filter';
import { apply, categories, gridRows, loaded, queryContext, rulesContext, tx } from './testkit';
import { serverKey as k } from './types';

const bread = tx({ type: 'expense', categoryId: 11, accountId: 1, memberId: 1, amountMinor: 12_000_00, note: 'Non va sut' });
const taxi = tx({ type: 'expense', categoryId: 12, accountId: 2, memberId: 2, amountMinor: 35_000_00, note: '', source: 'bot' });
const salary = tx({ type: 'income', categoryId: 20, accountId: 2, memberId: 1, amountMinor: 8_000_000_00, note: 'Oktabr maoshi' });
const toUsd = tx({ type: 'transfer', accountId: 1, toAccountId: 3, amountMinor: 1_280_000_00, toAmountMinor: 100_50, toCurrency: 'USD', categoryId: null });
const usd = tx({ type: 'expense', currency: 'USD', accountId: 3, categoryId: 10, amountMinor: 12_50, debtId: 4, debtDeltaMinor: 12_50 });
const all = [bread, taxi, salary, toUsd, usd];

function run(filters: Partial<Filters>, state = loaded(all)) {
  const rows = gridRows(state);
  const index = createSearchIndex(queryContext);
  return applyFilters(rows, compileFilters({ ...EMPTY_FILTERS, ...filters }, categories, index)).map((r) => r.id);
}

describe('filters', () => {
  it('pass everything when empty', () => {
    expect(compileFilters(EMPTY_FILTERS, categories, () => '')).toBeNull();
    expect(run({})).toHaveLength(5);
    expect(activeFilterCount(EMPTY_FILTERS)).toBe(0);
  });

  it('match type, member and source', () => {
    expect(run({ types: ['income', 'transfer'] })).toEqual([salary.id, toUsd.id]);
    expect(run({ members: [2] })).toEqual([taxi.id]);
    expect(run({ sources: ['bot'] })).toEqual([taxi.id]);
  });

  it('match an account on either side of a transfer', () => {
    expect(run({ accounts: [3] })).toEqual([toUsd.id, usd.id]);
  });

  it('a parent category includes its children', () => {
    expect(run({ categories: [10] })).toEqual([bread.id, usd.id]);
    expect(run({ categories: [11] })).toEqual([bread.id]);
  });

  it('compare amounts in each row’s own currency', () => {
    // 12 000 soʻm and 12 000 dollars: the 12,50 dollar row is below its bound.
    expect(run({ amountMin: '12 000' })).toEqual([bread.id, taxi.id, salary.id, toUsd.id]);
    expect(run({ amountMin: '12,50', amountMax: '12 000' })).toEqual([bread.id, usd.id]);
    expect(run({ amountMax: '12,49' })).toEqual([]);
    // An amount that does not parse is ignored rather than hiding everything.
    expect(run({ amountMin: 'abc' })).toHaveLength(5);
    expect(activeFilterCount({ ...EMPTY_FILTERS, amountMin: '1', amountMax: '2', types: ['expense'] })).toBe(2);
  });

  it('match notes and links', () => {
    expect(run({ note: 'with' })).toEqual([bread.id, salary.id]);
    expect(run({ note: 'without' })).toEqual([taxi.id, toUsd.id, usd.id]);
    expect(run({ links: ['debt'] })).toEqual([usd.id]);
    expect(linkKinds(tx({ type: 'expense', relatedId: 5, secret: true, confirmStatus: 'pending' }))).toEqual(['pending', 'secret', 'fee']);
  });

  it('only changed: edited, staged and cascading rows', () => {
    let s = loaded(all);
    s = apply(s, buildSet(s, [k(bread.id)], 'note', 'x', rulesContext()));
    s = apply(s, buildToggleDelete(s, [k(taxi.id)], rulesContext()));
    expect(run({ changedOnly: true }, s)).toEqual([bread.id, taxi.id]);
  });

  it('filter by the current (draft) values', () => {
    let s = loaded(all);
    s = apply(s, buildSet(s, [k(taxi.id)], 'category', 11, rulesContext()));
    expect(run({ categories: [10] }, s)).toEqual([bread.id, taxi.id, usd.id]);
  });
});

describe('search', () => {
  it('needs every word somewhere in the row', () => {
    expect(run({ search: 'non' })).toEqual([bread.id]);
    expect(run({ search: 'oziq' })).toEqual([bread.id, usd.id]); // the parent's name counts
    expect(run({ search: 'karta maosh' })).toEqual([salary.id]);
    expect(run({ search: 'Dollar' })).toEqual([toUsd.id, usd.id]);
    expect(run({ search: 'jasur' })).toEqual([taxi.id]);
  });

  it('finds amounts by their digits, grouped or not', () => {
    expect(run({ search: '35 000' })).toEqual([taxi.id]);
    expect(run({ search: '35000' })).toEqual([taxi.id]);
    expect(run({ search: '12,50' })).toEqual([usd.id]);
    expect(run({ search: '100.50' })).toEqual([toUsd.id]);
  });

  it('ignores case and the apostrophe spelling', () => {
    expect(normalizeText("Oʻzbek O'ZBEK O’zbek")).toBe("o'zbek o'zbek o'zbek");
    const index = createSearchIndex(queryContext);
    const row = tx({ type: 'expense', note: 'Gʻalla' });
    expect(index(row)).toContain("g'alla");
    expect(index(row)).toBe(index(row));
  });
});

describe('facets', () => {
  it('count every loaded row per value', () => {
    let s = loaded(all);
    s = apply(s, buildSet(s, [k(bread.id)], 'note', 'x', rulesContext()));
    const f = facetCounts(gridRows(s));
    expect(f.types.get('expense')).toBe(3);
    expect(f.accounts.get(1)).toBe(2);
    expect(f.accounts.get(3)).toBe(2);
    expect(f.links.get('debt')).toBe(1);
    expect(f.touched).toBe(1);
  });

  it('filters negativeOnly and counts negativeBalance on debit accounts', () => {
    const negRow = tx({
      type: 'expense',
      accountId: 1,
      balances: [
        { accountId: 1, currency: 'UZS', balanceAfterMinor: -5_000, status: 'auto', statedBalanceMinor: null, statedSource: null, diffMinor: null, verifiedAt: null, verifiedBy: null, verifiedBalanceMinor: null, verifiedVia: null },
      ],
    });
    const rows = gridRows(loaded([bread, negRow]));
    const debitAccounts = [{ ...queryContext.account(1)!, allowNegative: false }];
    const creditAccounts = [{ ...queryContext.account(1)!, allowNegative: true }];

    expect(facetCounts(rows, debitAccounts).negativeBalance).toBe(1);
    expect(facetCounts(rows, creditAccounts).negativeBalance).toBe(0);

    const predDebit = compileFilters({ ...EMPTY_FILTERS, negativeOnly: true }, categories, () => '', debitAccounts);
    expect(applyFilters(rows, predDebit).map((r) => r.id)).toEqual([negRow.id]);

    const predCredit = compileFilters({ ...EMPTY_FILTERS, negativeOnly: true }, categories, () => '', creditAccounts);
    expect(applyFilters(rows, predCredit)).toEqual([]);
  });
});
