/**
 * Smart entry (phase 6) — turning a parse draft into the normal form's state. Pure functions.
 * The server only drafts; the user always sees the form and saves it (contract: parseBankMessage,
 * parseReceipt).
 */
import { ApiError } from '../../api/errors';
import type { Account, Category } from '../../api/types';
import { minorToInput } from '../../lib/amount';
import { dayKey } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { suggestCashbackAccount, type TxFormState } from '../transactions/form';
import type { BankDraft, ReceiptContent, ReceiptDraft, ReceiptItemInput } from './api';

export const BANK_TEXT_MAX = 2000;
export const RECEIPT_TEXT_MAX = 600;
export const PDF_MAX_BYTES = 2 * 1024 * 1024;

/** `422 validation_failed` with `text: unrecognized`: not a message (or receipt) the server knows. */
export function isUnrecognized(error: unknown): boolean {
  if (!(error instanceof ApiError) || error.code !== 'validation_failed') return false;
  const fields = error.details?.fields;
  return !!fields && typeof fields === 'object' && (fields as Record<string, unknown>).text === 'unrecognized';
}

export function pdfErrorKind(error: unknown): 'too_large' | 'unrecognized' | null {
  if (!(error instanceof ApiError)) return null;
  if (error.status === 413) return 'too_large';
  if (error.code !== 'validation_failed') return null;
  const fields = error.details?.fields;
  if (!fields || typeof fields !== 'object') return null;
  const f = fields as Record<string, unknown>;
  if (f.file === 'too_large' || f.pdfBase64 === 'too_long') return 'too_large';
  if (f.file === 'unrecognized' || f.file === 'invalid' || f.file === 'required') return 'unrecognized';
  return null;
}

export async function fileToBase64(file: Blob): Promise<string> {
  const bytes = new Uint8Array(await file.arrayBuffer());
  const parts: string[] = [];
  for (let i = 0; i < bytes.length; i += 8192) {
    parts.push(String.fromCharCode(...bytes.subarray(i, i + 8192)));
  }
  return btoa(parts.join(''));
}

const activeAccount = (accounts: readonly Account[], id: number | null) => (id === null ? undefined : accounts.find((a) => a.id === id && !a.archived));

/** The remembered category, only if it is still there and fits the direction. */
function draftCategory(categories: readonly Category[], id: number | null, kind: 'expense' | 'income'): number | null {
  const c = id === null ? undefined : categories.find((x) => x.id === id);
  return c && !c.archived && c.kind === kind ? c.id : null;
}

/**
 * A bank draft as the form's starting point: the account only when the server matched one (else the
 * user picks — with the card digits as a hint), the merchant as the note, the message's day.
 */
export function bankToForm(draft: BankDraft, ctx: { accounts: readonly Account[]; categories: readonly Category[]; timezone: string; myMemberId: number; now?: Date }): TxFormState {
  const hasCashback = draft.type === 'expense' && draft.cashbackMinor !== null && draft.cashbackMinor > 0;
  return {
    type: draft.type,
    amount: minorToInput(draft.amountMinor, draft.currency),
    toAmount: '',
    categoryId: draftCategory(ctx.categories, draft.categoryId, draft.type),
    accountId: activeAccount(ctx.accounts, draft.accountId)?.id ?? null,
    toAccountId: null,
    day: dayKey(draft.occurredAt ?? ctx.now ?? new Date(), ctx.timezone),
    memberId: ctx.myMemberId,
    note: draft.merchant ?? '',
    purpose: null,
    fee: '',
    cashback: hasCashback && draft.cashbackMinor !== null ? minorToInput(draft.cashbackMinor, draft.currency) : '',
    cashbackAccountId: hasCashback ? suggestCashbackAccount(ctx.accounts, draft.currency) : null,
    expenseLoan: false,
    utilityServiceId: null,
    utilityPeriod: null,
    // "Sirli" is offered as on any new expense (a receipt is not: one with a receipt cannot be secret).
    secretUntil: null,
    ...(draft.balanceAfterMinor !== null
      ? { statedBalance: minorToInput(draft.balanceAfterMinor, draft.currency), statedBalanceSource: 'bank' as const }
      : {}),
  };
}

/**
 * A receipt is an expense on its date. The QR code holds no amount (contract): the user types it,
 * reading it from the receipt (or the tax site's page) — or asks for the receipt's content
 * (fetchReceipt), which is then merged into the open form (SmartDraft.prefill). The account is the
 * usual default.
 */
export function receiptToForm(draft: ReceiptDraft, ctx: { timezone: string; myMemberId: number; accountId: number | null }): TxFormState {
  return {
    type: 'expense',
    amount: draft.amountMinor !== null ? minorToInput(draft.amountMinor, draft.currency) : '',
    toAmount: '',
    categoryId: null,
    accountId: ctx.accountId,
    toAccountId: null,
    day: dayKey(draft.occurredAt, ctx.timezone),
    memberId: ctx.myMemberId,
    note: '',
    purpose: null,
    fee: '',
    expenseLoan: false,
    utilityServiceId: null,
    utilityPeriod: null,
  };
}

/** The fetched lines as createTransaction's receiptItems (the server owns position and unit price). */
export function receiptItemInputs(content: ReceiptContent): ReceiptItemInput[] {
  return content.items.map((i) => ({
    name: i.name,
    quantity: i.quantity,
    unit: i.unit,
    totalMinor: i.totalMinor,
    discountMinor: i.discountMinor,
    vatMinor: i.vatMinor,
    vatPercent: i.vatPercent,
    productCode: i.productCode,
    barcode: i.barcode,
  }));
}

/** Why "Chekdan olish" did not work: too many requests now, or no usable answer (then: type it). */
export function receiptFetchProblem(error: unknown): 'busy' | 'failed' | 'other' {
  if (!(error instanceof ApiError)) return 'other';
  if (error.code === 'rate_limited') return 'busy';
  return error.code === 'receipt_fetch_failed' || error.code === 'receipt_fetch_disabled' ? 'failed' : 'other';
}

/** A quantity as people write it: up to three decimals, no trailing zeros ("2", "0.29"). */
export function formatQuantity(q: number): string {
  return String(Math.round(q * 1000) / 1000);
}

/**
 * "Bu doʻkonni eslab qol": offered for a merchant the household has not taught yet (on by default),
 * or when the user picks another category than the remembered one (off by default). Never to a child
 * (the server ignores it from them).
 */
export function rememberOffer(draft: BankDraft, isChild: boolean): { phrase: string; on: boolean } | null {
  const phrase = draft.merchant?.trim();
  if (!phrase || isChild) return null;
  return { phrase: phrase.slice(0, 60), on: draft.categoryId === null };
}

/** The quiet hint: what the bank says is on the account versus what Roʻzgʻor has (after this transaction). */
export function balanceHint(draft: BankDraft): { more: boolean; amount: string } | null {
  if (draft.balanceDiffMinor === null || draft.balanceDiffMinor === 0 || draft.accountId === null || draft.existingTransactionId !== null) return null;
  const diff = draft.balanceDiffMinor;
  return { more: diff > 0, amount: formatMoney(Math.abs(diff), draft.currency) };
}

/** Active accounts a draft in `currency` may go to — never the same digits in another currency. */
export function accountsInCurrency<T extends Pick<Account, 'archived' | 'currency'>>(accounts: readonly T[], currency: string): T[] {
  return accounts.filter((a) => !a.archived && a.currency === currency);
}
