/**
 * The transaction form's state, validation and request bodies — pure functions, so every rule is
 * unit-tested without rendering. Rules mirror createTransaction / updateTransaction in the contract.
 */
import { toMinor } from '../../lib/money';
import type {
  Account,
  Category,
  CategoryKind,
  Debt,
  InternalDebtMode,
  Transaction,
  TransactionCreate,
  TransactionType,
  TransactionUpdate,
  TransferPurpose,
  UtilityService,
} from '../../api/types';
import { minorToInput, minorToNumber, parseAmount, type AmountError } from '../../lib/amount';
import { dayKey, occurredAtForDay, parseDayKey, shiftDay } from '../../lib/dates';

export type EntryType = 'expense' | 'income' | 'transfer';
export const ENTRY_TYPES: readonly EntryType[] = ['expense', 'income', 'transfer'];

export function isEntryType(value: unknown): value is EntryType {
  return value === 'expense' || value === 'income' || value === 'transfer';
}

/** opening / adjustment: only the signed amount, the date and the note can change. */
export function isBalanceEntry(type: TransactionType): type is 'opening' | 'adjustment' {
  return type === 'opening' || type === 'adjustment';
}

/** debt_out / debt_in / debt_charge / debt_opening: created from a debt's screen, edited here. */
export function isDebtMovement(type: TransactionType): type is 'debt_out' | 'debt_in' | 'debt_charge' | 'debt_opening' {
  return type === 'debt_out' || type === 'debt_in' || type === 'debt_charge' || type === 'debt_opening';
}

/** Types recorded without an account: debt_charge (with a category) and debt_opening (with neither). */
export function hasNoAccount(type: TransactionType): boolean {
  return type === 'debt_charge' || type === 'debt_opening';
}

/** What a transfer between two members' accounts is: a purpose, or an internal loan (lend / repay). */
export type TransferChoice = TransferPurpose | InternalDebtMode;
export const PURPOSE_CHOICES: readonly TransferPurpose[] = ['household', 'allowance', 'gift', 'other'];
export const LOAN_CHOICES: readonly InternalDebtMode[] = ['lend', 'repay'];

export function isLoanChoice(choice: TransferChoice | null | undefined): choice is InternalDebtMode {
  return choice === 'lend' || choice === 'repay';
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
  /** New transfer between two members' accounts: what the money is (optional). */
  purpose?: TransferChoice | null;
  /** New transfer: optional commission, in the source account's currency. */
  fee?: string;
  /** New expense: optional linked cashback amount in the source account's currency. */
  cashback?: string;
  /** New expense with cashback: destination account in the same currency. */
  cashbackAccountId?: number | null;
  /** New expense paid for another member than the account's owner: "they owe me". */
  expenseLoan?: boolean;
  /** Expense: the utility service it pays for (phase 3), or null. */
  utilityServiceId?: number | null;
  /** Linked expense: the month (YYYY-MM) the bill is for; unset means the current month. */
  utilityPeriod?: string | null;
  /**
   * Expense: a secret until this household-local day (YYYY-MM-DD, "Sirli"); null — not secret;
   * undefined — the form does not offer it (not the author, a child).
   */
  secretUntil?: string | null;
  /** Optional post-transaction account balance as stated by the bank or user. */
  statedBalance?: string;
  /** Optional destination post-transaction balance on a transfer. */
  toStatedBalance?: string;
  /** Origin of any stated balance entered in the form. */
  statedBalanceSource?: 'manual' | 'bank';
  /** Mark the primary account balance as verified when creating the transaction. */
  verifyBalance?: boolean;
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
  | 'too_long'
  | 'currency'
  | 'secret_range';

export type TxField =
  | 'amount'
  | 'toAmount'
  | 'category'
  | 'account'
  | 'toAccount'
  | 'day'
  | 'note'
  | 'fee'
  | 'cashback'
  | 'cashbackAccount'
  | 'secretUntil'
  | 'statedBalance'
  | 'toStatedBalance';
export type TxErrors = Partial<Record<TxField, TxErrorCode>>;

export interface TxContext {
  accounts: readonly Account[];
  categories: readonly Category[];
  /** Currency used to read the amount before an account is picked. */
  fallbackCurrency: string;
  timezone: string;
  now: Date;
  /** Utility services an expense may be linked to; absent while unknown (then links are left alone). */
  services?: readonly UtilityService[];
}

export const NOTE_MAX = 500;

/** How far ahead a secret expense's reveal day may lie (contract: 366 days). */
export const SECRET_MAX_DAYS = 366;

/** The expense is to be saved as a secret (the "Sirli" option is on). */
export function isSecret(state: TxFormState): boolean {
  return state.type === 'expense' && typeof state.secretUntil === 'string';
}

/**
 * Whether the "Sirli" option is offered: on a new expense, and when editing only my own expense that
 * is secret already (to move the day or open it now). An expense everybody has seen is never made
 * secret afterwards (contract: `secretUntil` only when it is created).
 */
export function secretOffered(state: TxFormState, original: Transaction | null, myMemberId: number): boolean {
  if (state.type !== 'expense' || state.secretUntil === undefined) return false;
  if (!original) return true;
  return original.secret && original.createdBy === myMemberId;
}

/** A service suits a category when its own category is that one or its parent (or it has none). */
export function serviceFitsCategory(service: Pick<UtilityService, 'categoryId'>, category: Pick<Category, 'id' | 'parentId'> | undefined): boolean {
  return !!category && (service.categoryId === null || service.categoryId === category.id || service.categoryId === category.parentId);
}

/**
 * Services offered for an expense: those that suit the picked category, plus the one it is linked to
 * whatever its category (the server does not tie the two, and a rule's payment can link across them),
 * so an existing link is always visible and only removed on purpose. Only for expenses.
 */
export function serviceOptions(state: TxFormState, ctx: TxContext): UtilityService[] {
  if (state.type !== 'expense' || !ctx.services) return [];
  const category = ctx.categories.find((c) => c.id === state.categoryId);
  const linked = state.utilityServiceId ?? null;
  return ctx.services.filter((s) => s.id === linked || serviceFitsCategory(s, category));
}

/** The service link that will be sent: exactly what the user has (never dropped behind their back). */
export function effectiveServiceId(state: TxFormState, ctx: TxContext): number | null {
  const id = state.utilityServiceId ?? null;
  if (state.type !== 'expense' || id === null) return null;
  return !ctx.services || ctx.services.some((s) => s.id === id) ? id : null;
}

/**
 * After a category change: the linked service when it does not suit the new category — the screen
 * then asks whether to drop the link (it stays unless the user says so).
 */
export function mismatchedService(state: TxFormState, ctx: TxContext): UtilityService | null {
  const id = effectiveServiceId(state, ctx);
  const service = id === null ? undefined : ctx.services?.find((s) => s.id === id);
  if (!service) return null;
  return serviceFitsCategory(service, ctx.categories.find((c) => c.id === state.categoryId)) ? null : service;
}

/** The current month (YYYY-MM) in the household zone: the default period of a utility payment. */
export function currentPeriod(ctx: Pick<TxContext, 'now' | 'timezone'>): string {
  return dayKey(ctx.now, ctx.timezone).slice(0, 7);
}

/** The month a linked expense is for, as shown and sent. */
export function effectivePeriod(state: TxFormState, ctx: Pick<TxContext, 'now' | 'timezone'>): string {
  return state.utilityPeriod ?? currentPeriod(ctx);
}

/** Suggests a cashback destination account in `currency`, preferring an e-wallet with "keshbek"/"cashback". */
export function suggestCashbackAccount(accounts: readonly Account[], currency: string): number | null {
  let fallback: number | null = null;
  for (const a of accounts) {
    if (a.archived || a.currency !== currency) continue;
    if (!/(keshbek|cashback|кешбэк)/i.test(a.name)) continue;
    if (a.type === 'ewallet') return a.id;
    if (fallback === null) fallback = a.id;
  }
  return fallback;
}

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

/**
 * The purpose question is offered for a transfer between accounts of two different members
 * (contract: internalDebt needs both owners, and they must differ).
 */
export function purposeOffered(state: TxFormState, ctx: TxContext): boolean {
  if (state.type !== 'transfer') return false;
  const from = accountById(ctx.accounts, state.accountId);
  const to = accountById(ctx.accounts, state.toAccountId);
  return !!from && !!to && from.ownerMemberId !== null && to.ownerMemberId !== null && from.ownerMemberId !== to.ownerMemberId;
}

/** Lend / repay need one currency on both sides (contract). */
export function loanOffered(state: TxFormState, ctx: TxContext): boolean {
  return purposeOffered(state, ctx) && !needsToAmount(state, ctx);
}

/** "bu qarz" on an expense: paid from an owned account for another member. */
export function expenseLoanOffered(state: TxFormState, ctx: TxContext): boolean {
  if (state.type !== 'expense') return false;
  const owner = accountById(ctx.accounts, state.accountId)?.ownerMemberId ?? null;
  return owner !== null && state.memberId !== null && state.memberId !== owner;
}

/** The choice that will actually be sent: a stale one (accounts changed since) is dropped. */
export function effectiveChoice(state: TxFormState, ctx: TxContext): TransferChoice | null {
  const choice = state.purpose ?? null;
  if (!choice || !purposeOffered(state, ctx)) return null;
  if (isLoanChoice(choice) && !loanOffered(state, ctx)) return null;
  return choice;
}

/** Category kind the form asks for: the type's own, or for debt_charge the kind it was recorded with. */
export function categoryKindFor(state: TxFormState, ctx: TxContext, original: Transaction | null): CategoryKind | null {
  if (state.type === 'expense' || state.type === 'income') return state.type;
  if (state.type !== 'debt_charge') return null;
  return ctx.categories.find((c) => c.id === (original?.categoryId ?? state.categoryId))?.kind ?? null;
}

function amountError(error: AmountError): TxErrorCode {
  if (error === 'empty') return 'required';
  if (error === 'negative') return 'invalid';
  return error;
}

interface Parsed {
  amount: bigint;
  toAmount: bigint | null;
  fee: bigint | null;
  cashback: bigint | null;
  statedBalance: bigint | null;
  toStatedBalance: bigint | null;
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

  if (!balanceEntry && !hasNoAccount(state.type)) {
    if (!account) errors.account = 'required';
    else if (!usable(account, original?.accountId)) errors.account = 'archived';
    // A debt movement stays in the debt's currency.
    else if (isDebtMovement(state.type) && original && account.currency !== original.currency) errors.account = 'currency';
  }

  const kind = categoryKindFor(state, ctx, original);
  if (state.type === 'expense' || state.type === 'income' || state.type === 'debt_charge') {
    const category = ctx.categories.find((c) => c.id === state.categoryId);
    if (!category) errors.category = 'required';
    else if (category.kind !== kind) errors.category = 'kind_mismatch';
    else if (category.archived && category.id !== original?.categoryId) errors.category = 'archived';
  }

  let fee: bigint | null = null;
  if (state.type === 'transfer' && !original && state.fee?.trim()) {
    const parsedFee = parseAmount(state.fee, amountCurrency(state, ctx));
    if (!parsedFee.ok) errors.fee = amountError(parsedFee.error);
    else if (parsedFee.minor <= 0n) errors.fee = 'positive';
    else fee = parsedFee.minor;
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

  let statedBalance: bigint | null = null;
  if (!hasNoAccount(state.type) && state.statedBalance?.trim()) {
    const parsedBal = parseAmount(state.statedBalance, amountCurrency(state, ctx), { allowNegative: true });
    if (!parsedBal.ok) errors.statedBalance = amountError(parsedBal.error);
    else statedBalance = parsedBal.minor;
  }

  let toStatedBalance: bigint | null = null;
  if (state.type === 'transfer' && state.toStatedBalance?.trim()) {
    const toCur = accountById(ctx.accounts, state.toAccountId)?.currency ?? amountCurrency(state, ctx);
    const parsedToBal = parseAmount(state.toStatedBalance, toCur, { allowNegative: true });
    if (!parsedToBal.ok) errors.toStatedBalance = amountError(parsedToBal.error);
    else toStatedBalance = parsedToBal.minor;
  }

  let cashback: bigint | null = null;
  if (!original && state.type === 'expense' && !isSecret(state) && state.cashback?.trim()) {
    const parsedCb = parseAmount(state.cashback, amountCurrency(state, ctx));
    if (!parsedCb.ok) errors.cashback = amountError(parsedCb.error);
    else if (parsedCb.minor <= 0n) errors.cashback = 'positive';
    else cashback = parsedCb.minor;
    const cbAcc = accountById(ctx.accounts, state.cashbackAccountId ?? null);
    if (!cbAcc) errors.cashbackAccount = 'required';
    else if (cbAcc.archived) errors.cashbackAccount = 'archived';
    else if (account && cbAcc.currency !== account.currency) errors.cashbackAccount = 'currency';
    else if (!account && cbAcc.currency !== ctx.fallbackCurrency) errors.cashbackAccount = 'currency';
  }

  // A reveal day is checked when it is set or changed (an unchanged one stays valid until it comes).
  if (isSecret(state) && state.secretUntil !== original?.secretUntil) {
    const until = state.secretUntil as string;
    const today = dayKey(ctx.now, ctx.timezone);
    if (!parseDayKey(until)) errors.secretUntil = 'required';
    else if (until <= today || until > shiftDay(today, SECRET_MAX_DAYS)) errors.secretUntil = 'secret_range';
  }

  if (Object.keys(errors).length > 0 || amount === null) return { errors, parsed: null };
  return { errors, parsed: { amount, toAmount, fee, cashback, statedBalance, toStatedBalance } };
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
  if (parsed.statedBalance !== null) {
    body.statedBalanceMinor = minorToNumber(parsed.statedBalance);
    body.statedBalanceSource = state.statedBalanceSource ?? 'manual';
  }
  if (state.type === 'transfer' && parsed.toStatedBalance !== null) {
    body.toStatedBalanceMinor = minorToNumber(parsed.toStatedBalance);
    body.statedBalanceSource = state.statedBalanceSource ?? 'manual';
  }
  if (state.verifyBalance) body.verifyBalance = true;
  if (state.type === 'transfer') {
    const choice = effectiveChoice(state, ctx);
    if (isLoanChoice(choice)) body.internalDebt = choice;
    else if (choice) body.purpose = choice;
    if (parsed.fee !== null) body.feeMinor = minorToNumber(parsed.fee);
  }
  if (isSecret(state)) {
    // A secret expense carries no loan or utility link (the form hides them while "Sirli" is on).
    body.secretUntil = state.secretUntil as string;
    return { errors, body };
  }
  if (state.type === 'expense' && state.expenseLoan && expenseLoanOffered(state, ctx)) body.internalDebt = 'lend';
  if (state.type === 'expense' && parsed.cashback !== null && state.cashbackAccountId != null) {
    body.cashbackMinor = minorToNumber(parsed.cashback);
    body.cashbackAccountId = state.cashbackAccountId;
  }
  const serviceId = effectiveServiceId(state, ctx);
  if (serviceId !== null) {
    body.utilityServiceId = serviceId;
    body.utilityPeriod = effectivePeriod(state, ctx);
  }
  return { errors, body };
}

/**
 * Whether an existing transfer or expense is linked to a loan between members: `'lend'` (= linked) or
 * null. Lend and repay are not told apart: the server treats both the same (the direction of the money
 * decides the sign), and guessing one from today's pair balance ignores everything recorded later.
 * The edit form describes a linked transfer by its effect instead (loanOutcome, tx.loan.linkedHint).
 */
export function linkedLoan(tx: Transaction, debt: Pick<Debt, 'kind'> | undefined): InternalDebtMode | null {
  if (tx.debtId === null || isDebtMovement(tx.type) || debt?.kind === 'external') return null;
  return tx.type === 'expense' || tx.type === 'transfer' ? 'lend' : null;
}

export type PairBalance = Pick<Debt, 'memberAId' | 'memberBId' | 'balanceMinor' | 'currency'>;

/**
 * A transfer that will be saved as a loan between members: the pair's balance after saving it, from
 * the pair's current balance (everything recorded so far, this transaction's own old effect taken
 * out when it is being edited). Money from member A to B makes B owe A more (balance > 0 grows).
 * null when the form does not describe a valid loan transfer.
 */
export function loanOutcome(
  state: TxFormState,
  ctx: TxContext,
  debts: readonly Debt[],
  original: Transaction | null = null,
  originalLoan: InternalDebtMode | null = null,
): PairBalance | null {
  if (state.type !== 'transfer' || !isLoanChoice(effectiveChoice(state, ctx))) return null;
  const from = accountById(ctx.accounts, state.accountId);
  const to = accountById(ctx.accounts, state.toAccountId);
  const sender = from?.ownerMemberId ?? null;
  const receiver = to?.ownerMemberId ?? null;
  if (!from || sender === null || receiver === null) return null;
  const parsed = parseAmount(state.amount, from.currency);
  if (!parsed.ok || parsed.minor <= 0n) return null;
  const pair = debts.find(
    (d) =>
      d.kind === 'internal' &&
      d.currency === from.currency &&
      ((d.memberAId === sender && d.memberBId === receiver) || (d.memberAId === receiver && d.memberBId === sender)),
  );
  const [a, b] = pair ? [pair.memberAId!, pair.memberBId!] : [Math.min(sender, receiver), Math.max(sender, receiver)];
  let balance = pair ? (toMinor(pair.balanceMinor) ?? 0n) : 0n;
  if (pair && original && originalLoan !== null && original.debtId === pair.id) balance -= toMinor(original.debtDeltaMinor ?? 0) ?? 0n;
  balance += sender === a ? parsed.minor : -parsed.minor;
  return { memberAId: a, memberBId: b, currency: from.currency, balanceMinor: minorToNumber(balance) };
}

/**
 * Edit form state from a transaction; `loan` is its current link (linkedLoan), shown as the
 * transfer's choice or the expense's "bu qarz".
 */
export function stateFromTransactionWithMeaning(tx: Transaction, timezone: string, loan: InternalDebtMode | null): TxFormState {
  const state = stateFromTransaction(tx, timezone);
  if (tx.type === 'transfer') state.purpose = loan ?? tx.purpose;
  if (tx.type === 'expense') {
    state.expenseLoan = loan !== null;
    state.utilityServiceId = tx.utilityServiceId;
    // An old link without a period counts for the month it was paid in (as the server reads it).
    state.utilityPeriod = tx.utilityServiceId === null ? null : (tx.utilityPeriod ?? state.day.slice(0, 7));
    // Only the author is told the date (and may change it); for anyone else the option is absent.
    state.secretUntil = tx.secret && tx.secretUntil === null ? undefined : tx.secretUntil;
  }
  return state;
}

/**
 * What the form says about the transfer's purpose and loan link, against what it was: the fields of
 * the update to send (only changes; `null` clears a purpose or unlinks the loan).
 *   - A loan link that is no longer possible (same owner, two currencies) is unlinked.
 *   - A purpose is changed only where the question is offered (as on creation); otherwise kept.
 */
export function meaningChanges(
  original: Transaction,
  state: TxFormState,
  ctx: TxContext,
  originalLoan: InternalDebtMode | null,
): Pick<TransactionUpdate, 'purpose' | 'internalDebt'> {
  const out: Pick<TransactionUpdate, 'purpose' | 'internalDebt'> = {};
  // undefined: this form state does not carry the meaning at all — leave it as it is.
  if (original.type === 'transfer' && state.purpose !== undefined) {
    const choice = effectiveChoice(state, ctx);
    const loan = isLoanChoice(choice) ? choice : null;
    if (loan !== originalLoan) out.internalDebt = loan;
    if (purposeOffered(state, ctx)) {
      const purpose = isLoanChoice(choice) ? null : choice;
      if (purpose !== original.purpose) out.purpose = purpose;
    }
  } else if (original.type === 'expense' && state.expenseLoan !== undefined) {
    const loan = state.expenseLoan && expenseLoanOffered(state, ctx) ? 'lend' : null;
    if (loan !== originalLoan) out.internalDebt = loan;
  }
  return out;
}

/** Only the fields that changed (the endpoint takes a partial update). Empty object = nothing to save. */
export function buildUpdateBody(
  original: Transaction,
  state: TxFormState,
  ctx: TxContext,
  originalLoan: InternalDebtMode | null = null,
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
    if (!isSecret(state)) Object.assign(body, meaningChanges(original, state, ctx, originalLoan));
    // The link changes only when the user changed it: linked, re-linked or unlinked (null). The
    // period goes with a new link, and otherwise only when it was changed.
    if (original.type === 'expense' && state.utilityServiceId !== undefined && !isSecret(state)) {
      const serviceId = state.utilityServiceId;
      if (serviceId !== original.utilityServiceId) body.utilityServiceId = serviceId;
      if (serviceId !== null) {
        const period = effectivePeriod(state, ctx);
        const before = original.utilityPeriod ?? dayKey(original.occurredAt, ctx.timezone).slice(0, 7);
        if (original.utilityServiceId === null || period !== before) body.utilityPeriod = period;
      }
    }
    // Sealed now, moved to another day, or opened now (null).
    if (original.type === 'expense' && state.secretUntil !== undefined && state.secretUntil !== original.secretUntil) {
      body.secretUntil = state.secretUntil;
    }
  }
  if (!hasNoAccount(original.type)) {
    const src = state.statedBalanceSource ?? 'manual';
    if (state.statedBalance !== undefined) {
      const origPrimary = original.balances.find((b) => b.accountId === original.accountId)?.statedBalanceMinor ?? null;
      const next = parsed.statedBalance !== null ? minorToNumber(parsed.statedBalance) : null;
      if (next !== origPrimary || (next !== null && currencyMoved(original, state, ctx))) {
        body.statedBalanceMinor = next;
        if (next !== null) body.statedBalanceSource = src;
      }
    }
    if (original.type === 'transfer' && state.toStatedBalance !== undefined) {
      const origDest = original.balances.find((b) => b.accountId === original.toAccountId)?.statedBalanceMinor ?? null;
      const nextTo = parsed.toStatedBalance !== null ? minorToNumber(parsed.toStatedBalance) : null;
      if (nextTo !== origDest || (nextTo !== null && toCurrencyMoved(original, state, ctx))) {
        body.toStatedBalanceMinor = nextTo;
        if (nextTo !== null) body.statedBalanceSource = src;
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
  const primaryBal = tx.balances.find((b) => b.accountId === tx.accountId);
  const toBal = tx.type === 'transfer' ? tx.balances.find((b) => b.accountId === tx.toAccountId) : undefined;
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
    statedBalance: primaryBal?.statedBalanceMinor !== null && primaryBal?.statedBalanceMinor !== undefined ? minorToInput(primaryBal.statedBalanceMinor, primaryBal.currency) : '',
    toStatedBalance: toBal?.statedBalanceMinor !== null && toBal?.statedBalanceMinor !== undefined ? minorToInput(toBal.statedBalanceMinor, toBal.currency) : '',
    statedBalanceSource: primaryBal?.statedSource ?? toBal?.statedSource ?? undefined,
  };
}
