/**
 * listFrequentExpenses over the mock ledger (contract: `GET …/frequent-expenses`): the "category +
 * account" pairs the requesting member recorded most often as expenses in the last 90 days, for the
 * expense form's quick-entry buttons. A pure function of the stored rows; loaded only with mock.ts.
 */
import type { components } from './schema';

type S = components['schemas'];

/** The contract's window, minimum and maximum. */
export const FREQUENT_DAYS = 90;
export const FREQUENT_MIN = 2;
export const FREQUENT_MAX = 6;

export interface FrequentInput {
  /** The household's transactions as stored (a secret expense sealed: "Sirli xarajat", `secret`). */
  txs: readonly S['Transaction'][];
  accounts: readonly S['Account'][];
  categories: readonly S['Category'][];
  /** The requesting member: only what they recorded themselves (`createdBy`) counts. */
  memberId: number;
  now: Date;
  /** Row-level security for a child: only expenses from these accounts (their own wallet). */
  visibleAccounts?: ReadonlySet<number>;
  /** Expenses written by paySharedUtility (mockSharedUtilities.ts): a tap would not link them to the circle. */
  circlePayments?: ReadonlySet<number>;
}

/**
 * Left out (contract): secret expenses (the author's too — the stored category is "Sirli xarajat"),
 * fees (`relatedId`), expenses linked to a utility service, a recurring rule or a debt, `system`
 * rows, archived categories and accounts. Order: count, then the latest use, then categoryId,
 * accountId; pairs seen fewer than twice are not returned; at most six. Also left out: the expense
 * paySharedUtility writes for a utility shared in the circle (`circlePayments`).
 */
export function frequentExpenses(input: FrequentInput): S['FrequentExpense'][] {
  const since = input.now.getTime() - FREQUENT_DAYS * 864e5;
  const category = new Map(input.categories.map((c) => [c.id, c]));
  const account = new Map(input.accounts.map((a) => [a.id, a]));
  const pairs = new Map<string, { categoryId: number; accountId: number; count: number; last: number }>();
  for (const tx of input.txs) {
    if (tx.type !== 'expense' || tx.createdBy !== input.memberId || tx.source === 'system') continue;
    if (tx.accountId === null || tx.categoryId === null) continue;
    if (tx.secret || tx.relatedId !== null || tx.utilityServiceId !== null || tx.recurringRuleId !== null || tx.debtId !== null) continue;
    if (input.circlePayments?.has(tx.id)) continue;
    const at = Date.parse(tx.occurredAt);
    if (!(at >= since)) continue;
    const c = category.get(tx.categoryId);
    const a = account.get(tx.accountId);
    if (!c || c.archived || c.systemKey === 'secret' || !a || a.archived) continue;
    if (input.visibleAccounts && !input.visibleAccounts.has(a.id)) continue;
    const key = `${c.id}:${a.id}`;
    const pair = pairs.get(key);
    if (pair) {
      pair.count += 1;
      pair.last = Math.max(pair.last, at);
    } else {
      pairs.set(key, { categoryId: c.id, accountId: a.id, count: 1, last: at });
    }
  }
  return [...pairs.values()]
    .filter((p) => p.count >= FREQUENT_MIN)
    .sort((x, y) => y.count - x.count || y.last - x.last || x.categoryId - y.categoryId || x.accountId - y.accountId)
    .slice(0, FREQUENT_MAX)
    .map(({ categoryId, accountId, count }) => ({ categoryId, accountId, count }));
}
