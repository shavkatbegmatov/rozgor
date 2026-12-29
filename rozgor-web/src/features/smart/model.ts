/**
 * Smart entry (phase 6) — turning a parse draft into the normal form's state. Pure functions.
 * The server only drafts; the user always sees the form and saves it (contract: parseBankMessage,
 * parseReceipt).
 */
import { ApiError } from '../../api/errors';
import type { Account, Category } from '../../api/types';
import { minorToInput } from '../../lib/amount';
import { cardPairs, type Side } from '../../lib/cardPairs';
import { dayKey } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { suggestCashbackAccount, type TxFormState } from '../transactions/form';
import type { SmartMove } from '../transactions/smartMove';
import type { BankDraft, ReceiptContent, ReceiptDraft, ReceiptItemInput } from './api';

export const BANK_TEXT_MAX = 2000;
export const BANK_BATCH_TEXT_MAX = 12000;
export const BANK_BALANCE_TEXT_MAX = 4000;
export const RECEIPT_TEXT_MAX = 600;
export const PDF_MAX_BYTES = 2 * 1024 * 1024;

const TX_MARKERS = /[➖➕🔻🔺]|\b(to['ʻʼ]?lov|oplat|pokupk|spisan|popolnen|postuplen|zachislen|perevod|amaliyot|kirim|chiqim|xarid|vozvrat|otmen|payment|purchase|transfer|refund)/iu;
const REJECT_MARKERS = /\b(otkaz|rad etildi|nedostatochno|declin|failed|podtver|tasdiqlash|aksiya|aktsiya|chegirma|skidk|keshbek|cashback|bloklangan|zablokirovan)\b/i;
const BALANCE_MARKERS = /[🔹🔸💵💰]|\b(balans|qoldiq|ostatok|balance|available)\b/iu;
const CARD_MASK = /(?:[*•·●∗]+\s*\d{4}\b|\b[xX]{2,}\d{4}\b)/;
const TG_COPY_HEADER = /^.+?,\s*\[\d{1,2}[./-]\d{1,2}[./-]\d{2,4}\s+\d{1,2}:\d{2}(?::\d{2})?\]\s*$/m;
const STACKED_ALERT = /^[💸🎉🔴🟢📥📤]/gmu;

/**
 * Classifies pasted bank text so a single input box handles HUMO "Balans" card lists,
 * multi-message batch pastes, and single notifications seamlessly.
 */
export function detectBankPasteMode(raw: string): 'balances' | 'batch' | 'single' {
  const text = raw.trim();
  if (
    text.length <= BANK_BALANCE_TEXT_MAX &&
    CARD_MASK.test(text) &&
    BALANCE_MARKERS.test(text) &&
    !TX_MARKERS.test(text) &&
    !REJECT_MARKERS.test(text)
  ) {
    return 'balances';
  }
  if (text.length > BANK_TEXT_MAX) return 'batch';
  if (TG_COPY_HEADER.test(text)) return 'batch';
  const emojiStarts = text.match(STACKED_ALERT);
  if (emojiStarts && emojiStarts.length >= 2) return 'batch';
  const blocks = text.split(/\n\s*\n/).map((b) => b.trim()).filter(Boolean);
  if (blocks.length >= 2 && blocks.filter((b) => TX_MARKERS.test(b)).length >= 2) return 'batch';
  return 'single';
}

/** Friendly short account name suggestion for an unmatched HUMO / bank card. */
export function suggestCardAccountName(cardName: string | null, last4: string): string {
  const clean = (cardName ?? '').trim();
  if (!clean) return `Karta *${last4}`;
  if (clean.length <= 28) return clean;
  if (/^HUMOCARD\b/i.test(clean)) return `Humo *${last4}`;
  if (/^UZCARD\b/i.test(clean)) return `Uzcard *${last4}`;
  return clean.slice(0, 28).trim();
}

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

/** A bank draft as one side of a transfer; `other` is the other card's message, when it came along. */
export function bankMove(draft: BankDraft, initial: TxFormState, partnerId: number | null, other?: BankDraft): SmartMove {
  return {
    accountId: initial.accountId,
    type: draft.type,
    partnerId,
    balance: initial.statedBalance ?? '',
    partnerBalance: other && other.balanceAfterMinor !== null ? minorToInput(other.balanceAfterMinor, other.currency) : '',
    start: { categoryId: initial.categoryId, cashback: initial.cashback, cashbackAccountId: initial.cashbackAccountId },
  };
}

/**
 * The messages of one paste that are the two sides of one transfer (lib/cardPairs.ts), both ways, by
 * their place in the list. Only what is still to be written: not recorded, no similar entry to look at.
 */
export function batchPairs(items: readonly BankDraft[], saved: Readonly<Record<string, number>>): Map<number, number> {
  const pairs = new Map<number, number>();
  const cards = new Map<string, Map<number, Side[]>>(); // by currency, then by account
  items.forEach((d, source) => {
    if (d.accountId === null || d.occurredAt === null || d.existingTransactionId !== null || d.possibleDuplicateId !== null || saved[d.clientId] !== undefined) return;
    const byAccount = cards.get(d.currency) ?? new Map<number, Side[]>();
    cards.set(d.currency, byAccount);
    const delta = BigInt(d.amountMinor);
    byAccount.set(d.accountId, [...(byAccount.get(d.accountId) ?? []), { source, at: Date.parse(d.occurredAt), delta: d.type === 'income' ? delta : -delta }]);
  });
  for (const byAccount of cards.values()) {
    for (const [account, own] of byAccount) {
      const others = [...byAccount].filter(([a]) => a !== account).map(([, rows]) => rows);
      for (const p of cardPairs(own, others)) pairs.set(p.source, p.other);
    }
  }
  return pairs;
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
 * "Bu doʻkonni eslab qol": offered for a merchant the household has not decided about yet (on by
 * default; a category that only comes from earlier entries is no decision), or when the user picks
 * another category than the remembered one or the note rule's (off by default). Never to a child (the
 * server ignores it from them).
 */
export function rememberOffer(draft: BankDraft, isChild: boolean): { phrase: string; on: boolean } | null {
  const phrase = draft.merchant?.trim();
  if (!phrase || isChild) return null;
  return { phrase: phrase.slice(0, 60), on: draft.categorySource === null || draft.categorySource === 'history' };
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
