/**
 * What may change in the workbench, and to what. The client pre-validates for comfort (a value it
 * refuses never enters the draft); the server stays the authority and re-checks every operation.
 *
 * Per type (contract: createTransaction / updateTransaction):
 *   expense, income   date, time, amount, category (same kind), account, member, note
 *                      — a transfer's fee row (`relatedId`) follows the transfer's account
 *   transfer          date, time, amount, from- and to-account (different), member, note, and the
 *                      received amount when the currencies differ
 *   opening, adjustment  signed amount, date, time, note
 *   debt_out, debt_in date, time, amount, account, note
 *   debt_charge       date, time, amount, category (the same kind as now), note
 *   debt_opening      date, time, amount, note
 * Re-linking a debt, loan flags, utility and recurring links stay in the full form.
 *
 * Accounts change only within one currency (a move to another currency needs a new amount: the full
 * form). Archived accounts and categories and the "Sirli xarajat" system category are never offered
 * as new values (the saved value itself stays acceptable). A secret expense sealed for me — someone
 * else's, until it opens — cannot be changed at all.
 */
import type { Account, Category, Member, Transaction, TransactionType } from '../../../api/types';
import { dayKey, parseDayKey, timeOfDay, zonedParts, zonedToUtc } from '../../../lib/dates';
import type { EditField, FieldValue, NewValues, Patch } from './types';

/** The contract's "Chegaralar": one amount is at most 10^13 minor units, balance up to 9*10^15. */
export const MAX_AMOUNT = 10_000_000_000_000;
export const MAX_BALANCE = 9_000_000_000_000_000;
export const MAX_NOTE = 500;
/** `occurredAt` may be at most 24 hours ahead of now. */
const FUTURE_SLACK_MS = 24 * 3600_000;
const SECRET_KEY = 'secret';

export interface RulesContext {
  myMemberId: number;
  timezone: string;
  now: () => Date;
  account: (id: number | null | undefined) => Account | undefined;
  category: (id: number | null | undefined) => Category | undefined;
  member: (id: number | null | undefined) => Member | undefined;
}

export type ValueError =
  | 'not_editable'
  | 'sealed'
  | 'unknown'
  | 'kind_mismatch'
  | 'archived'
  | 'currency'
  | 'same_account'
  | 'future'
  | 'amount_positive'
  | 'amount_nonzero'
  | 'too_large'
  | 'too_long'
  | 'invalid';

export type CheckResult = { ok: true; patch: Patch } | { ok: false; error: ValueError };

/** Someone else's secret expense, sealed until it opens: shown, never changed. */
export function isSealed(tx: Pick<Transaction, 'secret' | 'createdBy'>, myMemberId: number): boolean {
  return tx.secret && tx.createdBy !== myMemberId;
}

/** A transfer's fee: an expense linked to it by `relatedId`; it lives and dies with the transfer. */
export function isFeeRow(tx: Pick<Transaction, 'relatedId' | 'type'>): boolean {
  return tx.relatedId !== null && tx.type === 'expense';
}

/**
 * Written as a part of another row and deleted with it by the server: a transfer's fee, or the
 * cashback of an expense (a linked income; unlike a fee, its account is its own).
 */
export function isLinkedRow<T extends Pick<Transaction, 'relatedId'>>(tx: T): tx is T & { relatedId: number } {
  return tx.relatedId !== null;
}

export function isCrossCurrency(tx: Pick<Transaction, 'type' | 'currency' | 'toCurrency'>): boolean {
  return tx.type === 'transfer' && tx.toCurrency !== null && tx.toCurrency !== tx.currency;
}

const BY_TYPE: Record<TransactionType, readonly EditField[]> = {
  expense: ['date', 'time', 'amount', 'statedBalance', 'category', 'account', 'member', 'note'],
  income: ['date', 'time', 'amount', 'statedBalance', 'category', 'account', 'member', 'note'],
  transfer: ['date', 'time', 'amount', 'statedBalance', 'account', 'toAccount', 'toAmount', 'member', 'note'],
  opening: ['date', 'time', 'amount', 'statedBalance', 'note'],
  adjustment: ['date', 'time', 'amount', 'statedBalance', 'note'],
  debt_out: ['date', 'time', 'amount', 'statedBalance', 'account', 'note'],
  debt_in: ['date', 'time', 'amount', 'statedBalance', 'account', 'note'],
  debt_charge: ['date', 'time', 'amount', 'category', 'note'],
  debt_opening: ['date', 'time', 'amount', 'note'],
};

/** Why a cell is read-only (for its hint), or null when it can be edited. */
export type ReadOnlyReason = 'sealed' | 'fee_account' | 'same_currency' | 'type';

export function readOnlyReason(tx: Transaction, field: EditField, myMemberId: number): ReadOnlyReason | null {
  if (isSealed(tx, myMemberId)) return 'sealed';
  if (!BY_TYPE[tx.type].includes(field)) return 'type';
  if (field === 'account' && isFeeRow(tx)) return 'fee_account';
  if (field === 'toAmount' && !isCrossCurrency(tx)) return 'same_currency';
  return null;
}

export function canEdit(tx: Transaction, field: EditField, myMemberId: number): boolean {
  return readOnlyReason(tx, field, myMemberId) === null;
}

/** The fields of the row that can be edited, in column order. */
export function editableFields(tx: Transaction, myMemberId: number): EditField[] {
  return BY_TYPE[tx.type].filter((field) => canEdit(tx, field, myMemberId));
}

/** The current value of a cell: a day key, "HH:MM", minor units, an id, text — or null. */
export function fieldValue(tx: Transaction, field: EditField, timezone: string): FieldValue | null {
  switch (field) {
    case 'date':
      return dayKey(tx.occurredAt, timezone);
    case 'time':
      return timeOfDay(tx.occurredAt, timezone);
    case 'amount':
      return tx.amountMinor;
    case 'toAmount':
      return tx.toAmountMinor;
    case 'category':
      return tx.categoryId;
    case 'account':
      return tx.accountId;
    case 'toAccount':
      return tx.toAccountId;
    case 'member':
      return tx.memberId;
    case 'note':
      return tx.note;
    case 'statedBalance': {
      const b = tx.balances.find((x) => x.accountId === tx.accountId) ?? tx.balances[0];
      return b?.statedBalanceMinor ?? null;
    }
  }
}

const isId = (v: FieldValue): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v > 0;

/** A day in the zone at the instant's own wall-clock time (seconds and milliseconds kept). */
function moveToDay(instant: string, day: string, timezone: string): string | null {
  const d = parseDayKey(day);
  if (!d) return null;
  const date = new Date(instant);
  const p = zonedParts(date, timezone);
  const ms = date.getUTCMilliseconds();
  return new Date(zonedToUtc(d.year, d.month, d.day, p.hour, p.minute, timezone).getTime() + p.second * 1000 + ms).toISOString();
}

/** "HH:MM" on the instant's own local day. */
function moveToTime(instant: string, time: string, timezone: string): string | null {
  const m = /^(\d{2}):(\d{2})$/.exec(time);
  if (!m) return null;
  const hour = Number(m[1]);
  const minute = Number(m[2]);
  if (hour > 23 || minute > 59) return null;
  const p = zonedParts(new Date(instant), timezone);
  return zonedToUtc(p.year, p.month, p.day, hour, minute, timezone).toISOString();
}

/**
 * Checks `value` for `field` of the row (`tx` — its current values, draft included; `saved` — its
 * saved version, null for a row created in the draft) and returns the patch that sets it.
 */
export function checkValue(tx: Transaction, saved: Transaction | null, field: EditField, value: FieldValue, ctx: RulesContext): CheckResult {
  const fail = (error: ValueError): CheckResult => ({ ok: false, error });
  if (isSealed(tx, ctx.myMemberId)) return fail('sealed');
  if (!canEdit(tx, field, ctx.myMemberId)) return fail('not_editable');
  switch (field) {
    case 'date':
    case 'time': {
      if (typeof value !== 'string') return fail('invalid');
      // The same wall-clock value keeps the instant as it is (seconds included).
      if (value === fieldValue(tx, field, ctx.timezone)) return { ok: true, patch: { occurredAt: tx.occurredAt } };
      const next = field === 'date' ? moveToDay(tx.occurredAt, value, ctx.timezone) : moveToTime(tx.occurredAt, value, ctx.timezone);
      if (next === null) return fail('invalid');
      if (Date.parse(next) > ctx.now().getTime() + FUTURE_SLACK_MS) return fail('future');
      return { ok: true, patch: { occurredAt: next } };
    }
    case 'amount': {
      if (typeof value !== 'number' || !Number.isSafeInteger(value)) return fail('invalid');
      const signed = tx.type === 'opening' || tx.type === 'adjustment';
      if (signed ? value === 0 : value < 1) return fail(signed ? 'amount_nonzero' : 'amount_positive');
      if (Math.abs(value) > MAX_AMOUNT) return fail('too_large');
      return { ok: true, patch: { amountMinor: value } };
    }
    case 'toAmount': {
      if (typeof value !== 'number' || !Number.isSafeInteger(value)) return fail('invalid');
      if (value < 1) return fail('amount_positive');
      if (value > MAX_AMOUNT) return fail('too_large');
      return { ok: true, patch: { toAmountMinor: value } };
    }
    case 'category': {
      if (!isId(value)) return fail('invalid');
      const c = ctx.category(value);
      if (!c) return fail('unknown');
      if (c.systemKey === SECRET_KEY) return fail('not_editable');
      const wanted = tx.type === 'debt_charge' ? ctx.category(saved?.categoryId ?? tx.categoryId)?.kind : tx.type;
      if (c.kind !== wanted) return fail('kind_mismatch');
      if (c.archived && value !== saved?.categoryId) return fail('archived');
      return { ok: true, patch: { categoryId: value } };
    }
    case 'account':
    case 'toAccount': {
      if (!isId(value)) return fail('invalid');
      const a = ctx.account(value);
      if (!a) return fail('unknown');
      const savedId = field === 'account' ? saved?.accountId : saved?.toAccountId;
      if (a.archived && value !== savedId) return fail('archived');
      const currency = field === 'account' ? tx.currency : tx.toCurrency;
      // A saved row keeps its currency (its amount means that currency); a new row may still choose.
      if (saved && a.currency !== currency) return fail('currency');
      const other = field === 'account' ? tx.toAccountId : tx.accountId;
      if (tx.type === 'transfer' && value === other) return fail('same_account');
      return { ok: true, patch: field === 'account' ? { accountId: value } : { toAccountId: value } };
    }
    case 'member': {
      if (!isId(value)) return fail('invalid');
      if (!ctx.member(value) && value !== saved?.memberId) return fail('unknown');
      return { ok: true, patch: { memberId: value } };
    }
    case 'note': {
      if (typeof value !== 'string') return fail('invalid');
      if (value.length > MAX_NOTE) return fail('too_long');
      return { ok: true, patch: { note: value } };
    }
    case 'statedBalance': {
      if (value === '') return { ok: true, patch: { statedBalanceMinor: null } };
      if (typeof value !== 'number' || !Number.isSafeInteger(value)) return fail('invalid');
      if (Math.abs(value) > MAX_BALANCE) return fail('too_large');
      return { ok: true, patch: { statedBalanceMinor: value } };
    }
  }
}

/** Categories in tree order: each active parent followed by its children, both by sort order. */
export function categoryTree(categories: readonly Category[], include: (c: Category) => boolean): Category[] {
  const byOrder = (a: Category, b: Category) => a.sortOrder - b.sortOrder || a.id - b.id;
  const list = categories.filter(include);
  const ids = new Set(list.map((c) => c.id));
  const out: Category[] = [];
  for (const parent of list.filter((c) => c.parentId === null || !ids.has(c.parentId)).sort(byOrder)) {
    out.push(parent);
    if (parent.parentId === null) out.push(...list.filter((c) => c.parentId === parent.id).sort(byOrder));
  }
  return out;
}

/** What a category cell may become: same kind, active, never the secret system category. */
export function categoryChoices(tx: Transaction, saved: Transaction | null, ctx: RulesContext, categories: readonly Category[]): Category[] {
  const kind = tx.type === 'debt_charge' ? ctx.category(saved?.categoryId ?? tx.categoryId)?.kind : tx.type;
  return categoryTree(categories, (c) => c.kind === kind && c.systemKey !== SECRET_KEY && (!c.archived || c.id === saved?.categoryId));
}

/**
 * What an account cell may become: active, not the other side of a transfer, and — for a saved row —
 * in the same currency (a new row may still choose its currency).
 */
export function accountChoices(tx: Transaction, saved: Transaction | null, side: 'account' | 'toAccount', accounts: readonly Account[]): Account[] {
  const currency = side === 'account' ? tx.currency : tx.toCurrency;
  const savedId = side === 'account' ? saved?.accountId : saved?.toAccountId;
  const other = side === 'account' ? tx.toAccountId : tx.accountId;
  return accounts
    .filter((a) => (!saved || a.currency === currency) && (!a.archived || a.id === savedId) && !(tx.type === 'transfer' && a.id === other))
    .sort((a, b) => a.sortOrder - b.sortOrder || a.id - b.id);
}

/**
 * The first field a row created in the draft still needs before it can be sent (null: complete):
 * an amount, an active account, a category of the row's kind (expense, income) or a different
 * second account (transfer).
 */
export function newRowIssue(values: NewValues, ctx: Pick<RulesContext, 'account' | 'category'>): EditField | null {
  if (!Number.isSafeInteger(values.amountMinor) || values.amountMinor < 1 || values.amountMinor > MAX_AMOUNT) return 'amount';
  if ((values.note ?? '').length > MAX_NOTE) return 'note';
  const account = ctx.account(values.accountId);
  if (!account || account.archived) return 'account';
  if (values.type === 'transfer') {
    const to = ctx.account(values.toAccountId);
    if (!to || to.archived || to.id === account.id) return 'toAccount';
    if (to.currency !== account.currency && !(values.toAmountMinor && values.toAmountMinor > 0)) return 'toAmount';
    return null;
  }
  const category = ctx.category(values.categoryId);
  if (!category || category.archived || category.kind !== values.type || category.systemKey === SECRET_KEY) return 'category';
  return null;
}
