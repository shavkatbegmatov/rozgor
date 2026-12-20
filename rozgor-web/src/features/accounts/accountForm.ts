import type { Account, AccountCreate, AccountType, AccountUpdate } from '../../api/types';
import { minorToNumber, parseAmount, type AmountError } from '../../lib/amount';

export interface AccountFormState {
  name: string;
  type: AccountType;
  currency: string;
  /** null = shared (umumiy) */
  ownerMemberId: number | null;
  cardLast4: string;
  openingBalance: string;
  allowNegative?: boolean;
}

export type AccountFormErrors = Partial<{
  name: 'required' | 'too_long';
  currency: 'invalid';
  cardLast4: 'invalid';
  openingBalance: Exclude<AmountError, 'empty' | 'negative'>;
}>;

export const ACCOUNT_NAME_MAX = 60;
export const CURRENCIES = ['UZS', 'USD', 'EUR', 'RUB'] as const;

function validateCommon(state: Pick<AccountFormState, 'name' | 'type' | 'cardLast4'>): AccountFormErrors {
  const errors: AccountFormErrors = {};
  const name = state.name.trim();
  if (!name) errors.name = 'required';
  else if (name.length > ACCOUNT_NAME_MAX) errors.name = 'too_long';
  if (state.type === 'card' && state.cardLast4 && !/^\d{4}$/.test(state.cardLast4)) errors.cardLast4 = 'invalid';
  return errors;
}

/** POST body for createAccount; the opening balance may be negative (a card in debt) and is omitted when zero. */
export function buildAccountCreate(state: AccountFormState): { errors: AccountFormErrors; body: AccountCreate | null } {
  const errors = validateCommon(state);
  if (!/^[A-Z]{3}$/.test(state.currency)) errors.currency = 'invalid';
  let opening = 0n;
  if (state.openingBalance.trim()) {
    const parsed = parseAmount(state.openingBalance, state.currency, { allowNegative: true });
    if (parsed.ok) opening = parsed.minor;
    else errors.openingBalance = parsed.error === 'empty' || parsed.error === 'negative' ? 'invalid' : parsed.error;
  }
  if (Object.keys(errors).length > 0) return { errors, body: null };
  const body: AccountCreate = {
    name: state.name.trim(),
    type: state.type,
    currency: state.currency,
    ownerMemberId: state.ownerMemberId,
    // Always sent (the contract defaults: 0 and false).
    openingBalanceMinor: minorToNumber(opening),
    allowNegative: !!state.allowNegative,
  };
  if (state.type === 'card' && state.cardLast4) body.cardLast4 = state.cardLast4;
  return { errors, body };
}

/** PATCH body with only what changed (type and currency never change). */
export function buildAccountUpdate(account: Account, state: AccountFormState): { errors: AccountFormErrors; body: AccountUpdate | null } {
  const errors = validateCommon({ ...state, type: account.type });
  if (Object.keys(errors).length > 0) return { errors, body: null };
  const body: AccountUpdate = {};
  const name = state.name.trim();
  if (name !== account.name) body.name = name;
  if (state.ownerMemberId !== account.ownerMemberId) body.ownerMemberId = state.ownerMemberId;
  if (account.type === 'card') {
    const last4 = state.cardLast4 || null;
    if (last4 !== account.cardLast4) body.cardLast4 = last4;
  }
  if (state.allowNegative !== undefined && state.allowNegative !== account.allowNegative) {
    body.allowNegative = state.allowNegative;
  }
  return { errors, body };
}

/** Balance correction: the real amount counted, which may be negative for a card in debt. */
export function parseActualBalance(text: string, currency: string): { error: AmountError | null; minor: number | null } {
  const parsed = parseAmount(text, currency, { allowNegative: true });
  if (!parsed.ok) return { error: parsed.error, minor: null };
  return { error: null, minor: minorToNumber(parsed.minor) };
}
