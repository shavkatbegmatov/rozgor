import { describe, expect, it } from 'vitest';
import type { Account, Category, FrequentExpense, Member } from '../../api/types';
import { makeAccount, makeCategory } from '../../test/fixtures';
import { QUICK_MAX, quickEntryItems, quickEntryOffered, quickItemPressed } from './quickEntry';

const member = (id: number, displayName: string): Member => ({
  id,
  userId: null,
  displayName,
  role: 'adult',
  isVirtual: true,
  isMe: false,
  username: null,
  photoUrl: null,
  joinedAt: '2026-11-01T10:00:00Z',
});

const members = [member(1, 'Dilnoza'), member(2, 'Jasur')];
const accounts: Account[] = [
  makeAccount({ id: 1, name: 'Naqd pul', ownerMemberId: 1 }),
  makeAccount({ id: 2, name: 'Naqd pul', ownerMemberId: 2 }),
  makeAccount({ id: 3, name: 'Humo karta', ownerMemberId: 1 }),
  makeAccount({ id: 4, name: 'Roʻzgʻor uchun', ownerMemberId: null }),
  makeAccount({ id: 5, name: 'Eski Visa', archived: true }),
  // Archived: its name no longer needs telling apart.
  makeAccount({ id: 6, name: 'Humo karta', ownerMemberId: 2, archived: true }),
];
const categories: Category[] = [
  makeCategory({ id: 10, kind: 'expense', name: 'Oziq-ovqat', icon: 'basket' }),
  makeCategory({ id: 11, kind: 'expense', name: 'Bozor', icon: 'basket', parentId: 10 }),
  makeCategory({ id: 12, kind: 'expense', name: 'Transport', icon: 'bus' }),
  makeCategory({ id: 13, kind: 'expense', name: 'Boshqa', parentId: 10 }),
  makeCategory({ id: 14, kind: 'expense', name: 'boshqa ', parentId: 12 }),
  makeCategory({ id: 15, kind: 'expense', name: 'Jurnallar', archived: true }),
  makeCategory({ id: 16, kind: 'expense', name: 'Eski', archived: true }),
  makeCategory({ id: 17, kind: 'expense', name: 'Qolgan', parentId: 16 }),
  makeCategory({ id: 18, kind: 'expense', name: 'Sirli xarajat', systemKey: 'secret' }),
  makeCategory({ id: 20, kind: 'income', name: 'Ish haqi' }),
];

const byId = <T extends { id: number }>(list: readonly T[]) => (id: number | null | undefined) => list.find((x) => x.id === id);
const lookups = { accounts, categories, account: byId(accounts), category: byId(categories), member: byId(members) };
const pair = (categoryId: number, accountId: number, count = 2): FrequentExpense => ({ categoryId, accountId, count });

describe('quick entry: when it is offered', () => {
  it('a new, plain form only', () => {
    expect(quickEntryOffered({ editing: false, prefilled: false, linkedServiceId: null })).toBe(true);
    expect(quickEntryOffered({ editing: false, prefilled: false, linkedServiceId: undefined })).toBe(true);
    expect(quickEntryOffered({ editing: true, prefilled: false, linkedServiceId: null })).toBe(false);
    // A bank message or a receipt brings its own category and account.
    expect(quickEntryOffered({ editing: false, prefilled: true, linkedServiceId: null })).toBe(false);
    // "Toʻlov yozish" on a utility service: the service's category.
    expect(quickEntryOffered({ editing: false, prefilled: false, linkedServiceId: 7 })).toBe(false);
  });
});

describe('quick entry: the buttons', () => {
  it('in the server’s order, with the category’s icon and name and the account’s name', () => {
    expect(quickEntryItems([pair(12, 3, 9), pair(11, 4, 4)], lookups)).toEqual([
      { categoryId: 12, accountId: 3, icon: 'bus', category: 'Transport', account: 'Humo karta' },
      { categoryId: 11, accountId: 4, icon: 'basket', category: 'Bozor', account: 'Roʻzgʻor uchun' },
    ]);
  });

  it('every member’s "Naqd pul" names its owner; a name nobody else uses stays as it is', () => {
    const items = quickEntryItems([pair(12, 1), pair(12, 2), pair(12, 3)], lookups);
    expect(items.map((i) => i.account)).toEqual(['Naqd pul · Dilnoza', 'Naqd pul · Jasur', 'Humo karta']);
  });

  it('a subcategory whose name another category shares also names its parent', () => {
    const items = quickEntryItems([pair(13, 3), pair(14, 3), pair(11, 3)], lookups);
    expect(items.map((i) => i.category)).toEqual(['Oziq-ovqat · Boshqa', 'Transport · boshqa ', 'Bozor']);
  });

  it.each<[string, FrequentExpense]>([
    ['an archived account', pair(12, 5)],
    ['an account the member cannot see', pair(12, 99)],
    ['an archived category', pair(15, 3)],
    ['a subcategory of an archived category', pair(17, 3)],
    ['a category that is gone', pair(99, 3)],
    ['"Sirli xarajat"', pair(18, 3)],
    ['an income category', pair(20, 3)],
  ])('never offers %s', (_, unusable) => {
    expect(quickEntryItems([unusable, pair(12, 3)], lookups).map((i) => [i.categoryId, i.accountId])).toEqual([[12, 3]]);
    expect(quickEntryItems([unusable], lookups)).toEqual([]);
  });

  it('a pair once, and at most six', () => {
    expect(quickEntryItems([pair(12, 3), pair(12, 3)], lookups)).toHaveLength(1);
    const many = [10, 11, 12, 13].flatMap((c) => [1, 3, 4].map((a) => pair(c, a)));
    expect(quickEntryItems(many, lookups)).toHaveLength(QUICK_MAX);
    expect(quickEntryItems([], lookups)).toEqual([]);
  });

  it('pressed while the form holds exactly its pair', () => {
    const item = { categoryId: 12, accountId: 3 };
    expect(quickItemPressed(item, { categoryId: 12, accountId: 3 })).toBe(true);
    expect(quickItemPressed(item, { categoryId: 12, accountId: 1 })).toBe(false);
    expect(quickItemPressed(item, { categoryId: null, accountId: 3 })).toBe(false);
  });
});
