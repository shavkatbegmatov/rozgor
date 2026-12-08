/** Shared fixtures for the expert model's unit tests (imported by tests only). */
import type { Account, Category, Member, Transaction } from '../../../api/types';
import { makeAccount, makeCategory, makeTx } from '../../../test/fixtures';
import { deriveRows, draftReducer, EMPTY_DRAFT, type Built, type DraftState, type GridRow } from './draft';
import type { RulesContext } from './rules';

export const TZ = 'Asia/Tashkent';
export const NOW = new Date('2026-11-20T09:00:00Z');
export const ME = 1;

export const accounts: Account[] = [
  makeAccount({ id: 1, name: 'Naqd', sortOrder: 1 }),
  makeAccount({ id: 2, name: 'Karta', type: 'card', sortOrder: 2 }),
  makeAccount({ id: 3, name: 'Dollar', currency: 'USD', sortOrder: 3 }),
  makeAccount({ id: 4, name: 'Eski karta', archived: true, sortOrder: 4 }),
  makeAccount({ id: 5, name: 'Dollar 2', currency: 'USD', sortOrder: 5 }),
];

export const categories: Category[] = [
  makeCategory({ id: 10, kind: 'expense', name: 'Oziq-ovqat', sortOrder: 1 }),
  makeCategory({ id: 11, kind: 'expense', name: 'Non', parentId: 10, sortOrder: 1 }),
  makeCategory({ id: 12, kind: 'expense', name: 'Transport', sortOrder: 2 }),
  makeCategory({ id: 13, kind: 'expense', name: 'Eski toifa', archived: true, sortOrder: 3 }),
  makeCategory({ id: 20, kind: 'income', name: 'Maosh', sortOrder: 1 }),
  makeCategory({ id: 30, kind: 'expense', name: 'Sirli xarajat', systemKey: 'secret', archived: true, sortOrder: 9 }),
];

const member = (id: number, displayName: string): Member => ({
  id,
  userId: id,
  displayName,
  role: 'adult',
  isVirtual: false,
  isMe: id === ME,
  username: null,
  photoUrl: null,
  joinedAt: '2026-01-01T00:00:00Z',
});

export const members: Member[] = [member(1, 'Dilnoza'), member(2, 'Jasur')];

export function rulesContext(): RulesContext {
  return {
    myMemberId: ME,
    timezone: TZ,
    now: () => NOW,
    account: (id) => accounts.find((a) => a.id === id),
    category: (id) => categories.find((c) => c.id === id),
    member: (id) => members.find((m) => m.id === id),
  };
}

let nextId = 1000;

export function tx(partial: Partial<Transaction> & Pick<Transaction, 'type'>): Transaction {
  return makeTx({ id: nextId++, occurredAt: '2026-11-14T10:00:00Z', categoryId: partial.type === 'expense' ? 10 : null, ...partial });
}

export function loaded(rows: readonly Transaction[]): DraftState {
  return draftReducer(EMPTY_DRAFT, { type: 'server', rows });
}

/** The grid rows of a state. */
export function gridRows(state: DraftState): GridRow[] {
  return deriveRows(state, new Map(), { myMemberId: ME, now: () => NOW, account: (id) => accounts.find((a) => a.id === id) });
}

export const queryContext = {
  account: (id: number | null | undefined) => accounts.find((a) => a.id === id),
  category: (id: number | null | undefined) => categories.find((c) => c.id === id),
  member: (id: number | null | undefined) => members.find((m) => m.id === id),
};

/** Applies a builder's proposal (fails the test when there is none). */
export function apply(state: DraftState, built: Built): DraftState {
  if (!built.proposal) throw new Error('expected a proposal');
  return draftReducer(state, { type: 'apply', proposal: built.proposal });
}
