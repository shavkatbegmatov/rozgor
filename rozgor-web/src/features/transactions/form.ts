/**
 * The transaction form's state, validation and request bodies — pure functions, so every rule is
 * unit-tested without rendering. Rules mirror createTransaction / updateTransaction in the contract.
 */
import type { Account, Category, Transaction, TransactionCreate, TransactionType, TransactionUpdate } from '../../api/types';
import { minorToInput, minorToNumber, parseAmount, type AmountError } from '../../lib/amount';
import { dayKey, occurredAtForDay, parseDayKey } from '../../lib/dates';

export type EntryType = 'expense' | 'income' | 'transfer';
export const ENTRY_TYPES: readonly EntryType[] = ['expense', 'income', 'transfer'];

export function isEntryType(value: unknown): value is EntryType {
  return value === 'expense' || value === 'income' || value === 'transfer';
}

/** opening / adjustment: only the signed amount, the date and the note can change. */
export function isBalanceEntry(type: TransactionType): type is 'opening' | 'adjustment' {
  return type === 'opening' || type === 'adjustment';
}

export interface TxFormState {
  type: TransactionType;
  amount: string;
  /** Transfer between different currencies: what arrived on the destination account. */
  toAmount: string;
  categoryId: number | null;
  accountId: number | null;
  toAccountId: number | null;
  /** Local calendar day (YYYY-MM-DD) in the household zone. */
  day: string;
  memberId: number | null;
  note: string;
}

export type TxErrorCode =
  | 'required'
  | 'invalid'
  | 'too_precise'
  | 'too_large'
  | 'positive'
  | 'nonzero'
  | 'same_account'
  | 'kind_mismatch'
  | 'archived'
  | 'future'
  | 'too_long';

export type TxField = 'amount' | 'toAmount' | 'category' | 'account' | 'toAccount' | 'day' | 'note';
export type TxErrors = Partial<Record<TxField, TxErrorCode>>;

export interface TxContext {
  accounts: readonly Account[];
  categories: readonly Category[];
  /** Currency used to read the amount before an account is picked. */
  fallbackCurrency: string;
  timezone: string;
  now: Date;
}

export const NOTE_MAX = 500;

export function accountById(accounts: readonly Account[], id: number | null): Account | undefined {
  return id === null ? undefined : accounts.find((a) => a.id === id);
}

/** Currency of the main amount: the (source) account's, or the fallback before one is picked. */
export function amountCurrency(state: TxFormState, ctx: TxContext): string {
  return accountById(ctx.accounts, state.accountId)?.currency ?? ctx.fallbackCurrency;
}

/** True when a transfer needs the second "arrived" amount. */
export function needsToAmount(state: TxFormState, ctx: TxContext): boolean {
  if (state.type !== 'transfer') return false;
  const from = accountById(ctx.accounts, state.accountId);
  const to = accountById(ctx.accounts, state.toAccountId);
  return !!from && !!to && from.currency !== to.currency;
}

function amountError(error: AmountError): TxErrorCode {
  if (error === 'empty') return 'required';
  if (error === 'negative') return 'invalid';
  return error;
}

interface Parsed {
  amount: bigint;
  toAmount: bigint | null;
}

/**
 * Validates the form. `original` is the transaction being edited (null when creating): an account or
 * category that is archived is still fine if the transaction already used it.
 */
export function validateTxForm(
  state: TxFormState,
  ctx: TxContext,
  original: Transaction | null = null,
): { errors: TxErrors; parsed: Parsed | null } {
  const errors: TxErrors = {};
  const balanceEntry = isBalanceEntry(state.type);

  const parsedAmount = parseAmount(state.amount, amountCurrency(state, ctx), { allowNegative: balanceEntry });
  let amount: bigint | null = null;
  if (!parsedAmount.ok) errors.amount = amountError(parsedAmount.error);
  else if (balanceEntry && parsedAmount.minor === 0n) errors.amount = 'nonzero';
  else if (!balanceEntry && parsedAmount.minor <= 0n) errors.amount = 'positive';
  else amount = parsedAmount.minor;

  const account = accountById(ctx.accounts, state.accountId);
  const usable = (a: Account | undefined, originalId: number | null | undefined) =>
    !!a && (!a.archived || a.id === originalId);

  if (!balanceEntry) {
    if (!account) errors.account = 'required';
    else if (!usable(account, original?.accountId)) errors.account = 'archived';
  }

  if (state.type === 'expense' || state.type === 'income') {
    const category = ctx.categories.find((c) => c.id === state.categoryId);
    if (!category) errors.category = 'required';
    else if (category.kind !== state.type) errors.category = 'kind_mismatch';
    else if (category.archived && category.id !== original?.categoryId) errors.category = 'archived';
  }

  let toAmount: bigint | null = null;
  if (state.type === 'transfer') {
    const to = accountById(ctx.accounts, state.toAccountId);
    if (!to) errors.toAccount = 'required';
    else if (to.id === state.accountId) errors.toAccount = 'same_account';
    else if (!usable(to, original?.toAccountId)) errors.toAccount = 'archived';

    if (needsToAmount(state, ctx) && to) {
      const parsedTo = parseAmount(state.toAmount, to.currency);
      if (!parsedTo.ok) errors.toAmount = amountError(parsedTo.error);
      else if (parsedTo.minor <= 0n) errors.toAmount = 'positive';
      else toAmount = parsedTo.minor;
    }
  }

  const day = parseDayKey(state.day);
  if (!day) errors.day = 'required';
  else if (state.day > dayKey(ctx.now, ctx.timezone)) errors.day = 'future';

  if (state.note.trim().length > NOTE_MAX) errors.note = 'too_long';

  if (Object.keys(errors).length > 0 || amount === null) return { errors, parsed: null };
  return { errors, parsed: { amount, toAmount } };
}

export function buildCreateBody(state: TxFormState, ctx: TxContext, clientId: string): { errors: TxErrors; body: TransactionCreate | null } {
  const { errors, parsed } = validateTxForm(state, ctx);
  if (!parsed || !isEntryType(state.type) || state.accountId === null) return { errors, body: null };
  const note = state.note.trim();
  const body: TransactionCreate = {
    type: state.type,
    amountMinor: minorToNumber(parsed.amount),
    accountId: state.accountId,
    occurredAt: occurredAtForDay(state.day, ctx.timezone, ctx.now),
    clientId,
  };
  if (state.type !== 'transfer' && state.categoryId !== null) body.categoryId = state.categoryId;
  if (state.type === 'transfer' && state.toAccountId !== null) {
    body.toAccountId = state.toAccountId;
    if (parsed.toAmount !== null) body.toAmountMinor = minorToNumber(parsed.toAmount);
  }
  if (state.memberId !== null) body.memberId = state.memberId;
  if (note) body.note = note;
  return { errors, body };
}

/** Only the fields that changed (the endpoint takes a partial update). Empty object = nothing to save. */
export function buildUpdateBody(
  original: Transaction,
  state: TxFormState,
  ctx: TxContext,
): { errors: TxErrors; body: TransactionUpdate | null } {
  const { errors, parsed } = validateTxForm(state, ctx, original);
  if (!parsed) return { errors, body: null };
  const body: TransactionUpdate = {};
  const amount = minorToNumber(parsed.amount);
  // Moved to an account in another currency: the amount is a new value in that currency and must be
  // sent even if the digits happen to match (the server answers 422 currency_mismatch otherwise).
  if (amount !== original.amountMinor || currencyMoved(original, state, ctx)) body.amountMinor = amount;
  if (state.day !== dayKey(original.occurredAt, ctx.timezone)) body.occurredAt = occurredAtForDay(state.day, ctx.timezone, ctx.now);
  const note = state.note.trim();
  if (note !== original.note) body.note = note;

  if (!isBalanceEntry(original.type)) {
    if (state.accountId !== null && state.accountId !== original.accountId) body.accountId = state.accountId;
    if (state.memberId !== null && state.memberId !== original.memberId) body.memberId = state.memberId;
    if (original.type !== 'transfer' && state.categoryId !== null && state.categoryId !== original.categoryId) {
      body.categoryId = state.categoryId;
    }
    if (original.type === 'transfer') {
      if (state.toAccountId !== null && state.toAccountId !== original.toAccountId) body.toAccountId = state.toAccountId;
      if (parsed.toAmount !== null) {
        const toAmount = minorToNumber(parsed.toAmount);
        // Send it whenever anything about the cross-currency pair changed, so the server sees a consistent pair.
        if (toAmount !== original.toAmountMinor || body.accountId !== undefined || body.toAccountId !== undefined || body.amountMinor !== undefined) {
          body.toAmountMinor = toAmount;
        }
      }
    }
  }
  return { errors, body };
}

/** Editing: the (source) account now has a different currency than the transaction was recorded in. */
export function currencyMoved(original: Transaction | null, state: TxFormState, ctx: TxContext): boolean {
  if (!original || isBalanceEntry(original.type)) return false;
  const account = accountById(ctx.accounts, state.accountId);
  return !!account && account.currency !== original.currency;
}

/** Editing a transfer: the destination account now has a different currency than before. */
export function toCurrencyMoved(original: Transaction | null, state: TxFormState, ctx: TxContext): boolean {
  if (!original || original.type !== 'transfer') return false;
  const to = accountById(ctx.accounts, state.toAccountId);
  return !!to && original.toCurrency !== null && to.currency !== original.toCurrency;
}

/** Form state for an existing transaction. */
export function stateFromTransaction(tx: Transaction, timezone: string): TxFormState {
  return {
    type: tx.type,
    amount: minorToInput(tx.amountMinor, tx.currency),
    toAmount: tx.toAmountMinor !== null && tx.toCurrency ? minorToInput(tx.toAmountMinor, tx.toCurrency) : '',
    categoryId: tx.categoryId,
    accountId: tx.accountId,
    toAccountId: tx.toAccountId,
    day: dayKey(tx.occurredAt, timezone),
    memberId: tx.memberId,
    note: tx.note,
  };
}
