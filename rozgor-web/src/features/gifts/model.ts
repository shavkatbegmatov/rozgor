import { ApiError } from '../../api/errors';
import type { Counterparty, Gift, GiftDirection, GiftInput, GiftTotal } from '../../api/types';
import { minorToNumber, parseAmount } from '../../lib/amount';
import { archivedKey, errorKey } from '../../lib/errorMessage';
import { formatMoney } from '../../lib/money';
import type { GiftKey, GT } from './i18n';

export const OCCASION_MAX = 120;

/** Flash key: the form tells the page it returns to that the server had the gift saved already (200). */
export const GIFT_REPLAYED = 'gift.replayed';
export const NOTE_MAX = 300;
export const NAME_MAX = 80;

/** Common occasions offered as one-tap chips (the text stays editable). */
export const OCCASIONS = ['gift.occasion.wedding', 'gift.occasion.sunnat', 'gift.occasion.beshik', 'gift.occasion.housewarming', 'gift.occasion.birthday'] as const;

/** Lower case, without the apostrophe-like marks people type in so many ways (ʻ ʼ ' ‘ ’ `). */
export function normalizeName(text: string): string {
  return text
    .toLocaleLowerCase('uz')
    .replace(/[ʻʼ'‘’`]/g, '')
    .replace(/\s+/g, ' ')
    .trim();
}

/** Counterparties whose name contains the query (case- and apostrophe-insensitive); active first. */
export function matchPeople(counterparties: readonly Counterparty[], query: string): Counterparty[] {
  const q = normalizeName(query);
  if (!q) return [];
  return counterparties
    .filter((c) => normalizeName(c.name).includes(q))
    .sort((a, b) => Number(a.archived) - Number(b.archived) || Number(!normalizeName(b.name).startsWith(q)) - Number(!normalizeName(a.name).startsWith(q)) || a.name.localeCompare(b.name));
}

/** An existing counterparty with exactly this name (so typing "Toshmatovlar" picks it, not a duplicate). */
export function exactPerson(counterparties: readonly Counterparty[], name: string): Counterparty | undefined {
  const q = normalizeName(name);
  return q ? counterparties.find((c) => !c.archived && normalizeName(c.name) === q) : undefined;
}

/** "1 000 000 soʻm, 100 $" per direction from the server's totals; null when nothing that way. */
export function totalsLine(totals: readonly GiftTotal[], direction: GiftDirection): string | null {
  const parts = totals.filter((x) => (direction === 'given' ? x.givenMinor : x.receivedMinor) !== 0).map((x) => formatMoney(direction === 'given' ? x.givenMinor : x.receivedMinor, x.currency));
  return parts.length > 0 ? parts.join(', ') : null;
}

/** "Biz berganmiz: …; ular berishgan: …" for one family. */
export function personSummary(t: GT, totals: readonly GiftTotal[]): { given: string; received: string } {
  return { given: totalsLine(totals, 'given') ?? t('gift.person.nothing'), received: totalsLine(totals, 'received') ?? t('gift.person.nothing') };
}

// ── Form ───────────────────────────────────────────────────────────────────

export interface GiftFormState {
  direction: GiftDirection;
  counterpartyId: number | null;
  /** Typed name while nobody is picked: an existing name picks it, another creates a counterparty. */
  whoText: string;
  occasion: string;
  occurredOn: string;
  amount: string;
  currency: string;
  note: string;
  record: boolean;
  accountId: number | null;
  categoryId: number | null;
}

export type GiftFormError = 'who' | 'amount' | 'occasion' | 'record' | 'note';
export type GiftErrors = Partial<Record<GiftFormError, true>>;

function who(state: GiftFormState, counterparties: readonly Counterparty[]): { counterpartyId: number } | { name: string } | null {
  if (state.counterpartyId !== null) return { counterpartyId: state.counterpartyId };
  const name = state.whoText.trim();
  if (!name || name.length > NAME_MAX) return null;
  const existing = exactPerson(counterparties, name);
  return existing ? { counterpartyId: existing.id } : { name };
}

function check(state: GiftFormState, counterparties: readonly Counterparty[], withRecord: boolean) {
  const errors: GiftErrors = {};
  const person = who(state, counterparties);
  if (!person) errors.who = true;
  const parsed = parseAmount(state.amount, state.currency);
  const amount = parsed.ok && parsed.minor >= 1n ? parsed.minor : null;
  if (amount === null) errors.amount = true;
  if (state.occasion.length > OCCASION_MAX) errors.occasion = true;
  if (state.note.length > NOTE_MAX) errors.note = true;
  if (withRecord && state.record && (state.accountId === null || state.categoryId === null)) errors.record = true;
  return { errors, person, amount };
}

/** A new gift: a picked counterparty, or one created inline (kind person); `record` when asked for. */
export function buildGiftCreate(state: GiftFormState, counterparties: readonly Counterparty[]): { body: GiftInput | null; errors: GiftErrors } {
  const { errors, person, amount } = check(state, counterparties, true);
  if (Object.keys(errors).length > 0 || !person || amount === null) return { body: null, errors };
  const body: GiftInput = {
    direction: state.direction,
    ...('counterpartyId' in person ? { counterpartyId: person.counterpartyId } : { counterparty: { name: person.name, kind: 'person' } }),
    occasion: state.occasion.trim(),
    occurredOn: state.occurredOn,
    amountMinor: minorToNumber(amount),
    currency: state.currency,
  };
  if (state.note.trim()) body.note = state.note.trim();
  if (state.record && state.accountId !== null && state.categoryId !== null) body.record = { accountId: state.accountId, categoryId: state.categoryId };
  return { body, errors };
}

/** Only what changed (the linked ledger transaction is never touched by an edit). */
export function buildGiftPatch(original: Gift, state: GiftFormState, counterparties: readonly Counterparty[]): { body: GiftInput | null; errors: GiftErrors } {
  const { errors, person, amount } = check(state, counterparties, false);
  if (Object.keys(errors).length > 0 || !person || amount === null) return { body: null, errors };
  const body: GiftInput = {};
  if (state.direction !== original.direction) body.direction = state.direction;
  if ('counterpartyId' in person) {
    if (person.counterpartyId !== original.counterpartyId) body.counterpartyId = person.counterpartyId;
  } else body.counterparty = { name: person.name, kind: 'person' };
  if (state.occasion.trim() !== original.occasion) body.occasion = state.occasion.trim();
  if (state.occurredOn !== original.occurredOn) body.occurredOn = state.occurredOn;
  const next = minorToNumber(amount);
  if (next !== original.amountMinor) body.amountMinor = next;
  if (state.currency !== original.currency) body.currency = state.currency;
  if (state.note.trim() !== original.note) body.note = state.note.trim();
  return { body, errors };
}

/** A server error worded for the gift form (contract: createGift / updateGift). */
export function giftErrorKey(error: unknown): GiftKey {
  if (error instanceof ApiError) {
    if (error.code === 'validation_failed' && error.details?.fields && Object.values(error.details.fields as Record<string, unknown>).includes('out_of_range')) return 'gift.err.outOfRange';
    // A replayed `clientId` whose earlier gift differs from this request.
    if (error.code === 'conflict') return 'gift.err.replayConflict';
    if (error.code === 'limit_reached') return 'gift.err.limit';
    if (error.code === 'archived') return archivedKey(error);
    if (error.code === 'currency_mismatch') return 'gift.err.recordCurrency';
  }
  return errorKey(error);
}

