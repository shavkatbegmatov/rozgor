/**
 * Debts: grouping, wording and request bodies — pure functions, unit-tested without rendering.
 * Signs follow the contract (Debt.balanceMinor, createTransaction 2-bosqich rules):
 *   external — balance ≥ 0 is what is still owed; `lent`: they owe us, `borrowed`: we owe them.
 *   internal — one number for the pair: > 0 means member B owes member A, < 0 means A owes B.
 */
import type {
  Account,
  Category,
  CategoryKind,
  Counterparty,
  CounterpartyPatch,
  CounterpartyKind,
  Debt,
  DebtCreate,
  DebtDirection,
  TransactionCreate,
} from '../../api/types';
import type { MessageKey, Params } from '../../i18n';
import { minorToNumber, parseAmount, type AmountError } from '../../lib/amount';
import { dayKey, occurredAtForDay, parseDayKey } from '../../lib/dates';
import { formatDay } from '../../lib/dateLabels';
import { formatMoney, toMinor } from '../../lib/money';
import { internalPosition } from './wording';

type T = (key: MessageKey, params?: Params) => string;

export const COUNTERPARTY_KIND_KEY: Record<CounterpartyKind, MessageKey> = {
  person: 'cp.kind.person',
  shop: 'cp.kind.shop',
  bank: 'cp.kind.bank',
  other: 'cp.kind.other',
};

// ── Due dates ──────────────────────────────────────────────────────────────

/** "muddat: 17-noyabr" or null. */
export function dueText(t: T, dueOn: string | null, todayKey: string): string | null {
  return dueOn ? t('debts.dueOn', { date: formatDay(t, dueOn, todayKey) }) : null;
}

export { DUE_SOON_DAYS, dueStatus, groupDebts, householdDebtTotals, type DebtGroups, type DueStatus } from './grouping';

// ── Internal debts: who owes whom (wording.ts, kept small: the transaction form loads it eagerly) ──

export { internalPosition, internalWording, type InternalPosition } from './wording';

// ── Movement actions on an external debt ───────────────────────────────────

/**
 * `opening` is not in the action grid: it is the starting balance of a debt that existed before the
 * app (debt_opening), offered separately on the debt's page.
 */
export type MovementAction = 'more' | 'repaid' | 'writeOff' | 'surcharge' | 'purchase' | 'forgiven' | 'opening';

const ACTIONS: Record<DebtDirection, readonly MovementAction[]> = {
  lent: ['more', 'repaid', 'writeOff', 'surcharge'],
  borrowed: ['more', 'repaid', 'purchase', 'forgiven'],
};

export function actionsFor(direction: DebtDirection): readonly MovementAction[] {
  return ACTIONS[direction];
}

const ACTION_LABEL: Record<DebtDirection, Partial<Record<MovementAction, MessageKey>>> = {
  lent: {
    more: 'debt.action.lentMore',
    repaid: 'debt.action.lentRepaid',
    writeOff: 'debt.action.lentWriteOff',
    surcharge: 'debt.action.lentSurcharge',
    opening: 'debt.action.opening',
  },
  borrowed: {
    more: 'debt.action.borrowedMore',
    repaid: 'debt.action.borrowedRepaid',
    purchase: 'debt.action.borrowedPurchase',
    forgiven: 'debt.action.borrowedForgiven',
    opening: 'debt.action.opening',
  },
};

const ACTION_HINT: Record<DebtDirection, Partial<Record<MovementAction, MessageKey>>> = {
  lent: {
    more: 'debt.actionHint.lentMore',
    repaid: 'debt.actionHint.lentRepaid',
    writeOff: 'debt.actionHint.lentWriteOff',
    surcharge: 'debt.actionHint.lentSurcharge',
    opening: 'debt.actionHint.openingLent',
  },
  borrowed: {
    more: 'debt.actionHint.borrowedMore',
    repaid: 'debt.actionHint.borrowedRepaid',
    purchase: 'debt.actionHint.borrowedPurchase',
    forgiven: 'debt.actionHint.borrowedForgiven',
    opening: 'debt.actionHint.openingBorrowed',
  },
};

export function actionLabelKey(direction: DebtDirection, action: MovementAction): MessageKey {
  return ACTION_LABEL[direction][action] ?? 'debt.action.save';
}

export function actionHintKey(direction: DebtDirection, action: MovementAction): MessageKey {
  return ACTION_HINT[direction][action] ?? 'debt.action.save';
}

/** Which transaction type each plain-words action is (contract: createTransaction, 2-bosqich). */
export function movementType(direction: DebtDirection, action: MovementAction): 'debt_out' | 'debt_in' | 'debt_charge' | 'debt_opening' {
  if (action === 'opening') return 'debt_opening';
  if (action === 'writeOff' || action === 'purchase' || action === 'forgiven' || action === 'surcharge') return 'debt_charge';
  const moneyLeaves = direction === 'lent' ? action === 'more' : action === 'repaid';
  return moneyLeaves ? 'debt_out' : 'debt_in';
}

/** debt_charge: the category kind that gives the right sign; null when an account moves (or nothing does). */
export function actionCategoryKind(action: MovementAction): CategoryKind | null {
  if (action === 'writeOff' || action === 'purchase') return 'expense';
  if (action === 'forgiven' || action === 'surcharge') return 'income';
  return null;
}

/** Actions that lower what is owed (cannot go below zero: 422 out_of_range). */
export function reducesBalance(action: MovementAction): boolean {
  return action === 'repaid' || action === 'writeOff' || action === 'forgiven';
}

/**
 * Write-off and "forgiven" preselect their system categories, a surcharge "Boshqa daromad"; a nasiya
 * purchase is chosen by the user.
 */
export function defaultMovementCategory(action: MovementAction, categories: readonly Category[]): number | null {
  const key = action === 'writeOff' ? 'debt_writeoff' : action === 'forgiven' ? 'debt_forgiven' : action === 'surcharge' ? 'other_income' : null;
  if (!key) return null;
  return categories.find((c) => c.systemKey === key && !c.archived)?.id ?? null;
}

export interface MovementForm {
  amount: string;
  accountId: number | null;
  categoryId: number | null;
  /** Local day key in the household zone. */
  day: string;
  note: string;
}

export type MovementErrorCode = 'required' | 'invalid' | 'too_precise' | 'too_large' | 'positive' | 'overpay' | 'kind_mismatch' | 'currency' | 'future' | 'too_long';
export type MovementField = 'amount' | 'account' | 'category' | 'day' | 'note';
export type MovementErrors = Partial<Record<MovementField, MovementErrorCode>>;

export interface MovementContext {
  accounts: readonly Account[];
  categories: readonly Category[];
  timezone: string;
  now: Date;
}

function amountCode(error: AmountError): MovementErrorCode {
  return error === 'empty' ? 'required' : error === 'negative' ? 'invalid' : error;
}

/** Validates one movement and builds its createTransaction body. */
export function buildMovementBody(
  debt: Debt,
  action: MovementAction,
  form: MovementForm,
  ctx: MovementContext,
  clientId: string,
): { errors: MovementErrors; body: TransactionCreate | null } {
  const errors: MovementErrors = {};
  const direction = debt.direction ?? 'lent';
  const type = movementType(direction, action);

  const parsed = parseAmount(form.amount, debt.currency);
  let amount: bigint | null = null;
  if (!parsed.ok) errors.amount = amountCode(parsed.error);
  else if (parsed.minor <= 0n) errors.amount = 'positive';
  else if (reducesBalance(action) && parsed.minor > (toMinor(debt.balanceMinor) ?? 0n)) errors.amount = 'overpay';
  else amount = parsed.minor;

  const kind = actionCategoryKind(action);
  if (type === 'debt_charge') {
    const category = ctx.categories.find((c) => c.id === form.categoryId);
    if (!category) errors.category = 'required';
    else if (category.kind !== kind) errors.category = 'kind_mismatch';
  } else if (type !== 'debt_opening') {
    const account = ctx.accounts.find((a) => a.id === form.accountId);
    if (!account || account.archived) errors.account = 'required';
    else if (account.currency !== debt.currency) errors.account = 'currency';
  }

  if (!parseDayKey(form.day)) errors.day = 'required';
  else if (form.day > dayKey(ctx.now, ctx.timezone)) errors.day = 'future';
  const note = form.note.trim();
  if (note.length > 500) errors.note = 'too_long';

  if (Object.keys(errors).length > 0 || amount === null) return { errors, body: null };
  const body: TransactionCreate = {
    type,
    amountMinor: minorToNumber(amount),
    debtId: debt.id,
    occurredAt: occurredAtForDay(form.day, ctx.timezone, ctx.now),
    clientId,
  };
  // debt_opening carries only the debt (contract): no account, no category.
  if (type === 'debt_charge') body.categoryId = form.categoryId!;
  else if (type !== 'debt_opening') body.accountId = form.accountId!;
  if (note) body.note = note;
  return { errors, body };
}

// ── Opening a debt ─────────────────────────────────────────────────────────

/** Shop credit and bank loans are "borrowed" with a counterparty of that kind. */
export type DebtVariant = 'lent' | 'borrowed' | 'shop' | 'bank';
export const DEBT_VARIANTS: readonly DebtVariant[] = ['lent', 'borrowed', 'shop', 'bank'];

export function variantDirection(variant: DebtVariant): DebtDirection {
  return variant === 'lent' ? 'lent' : 'borrowed';
}

export function variantCounterpartyKind(variant: DebtVariant): CounterpartyKind {
  return variant === 'shop' ? 'shop' : variant === 'bank' ? 'bank' : 'person';
}

export interface DebtFormState {
  variant: DebtVariant;
  /** Picked from the list; ignored while `newCounterparty` is on. */
  counterpartyId: number | null;
  newCounterparty: boolean;
  cpName: string;
  cpKind: CounterpartyKind;
  cpPhone: string;
  /**
   * `now` (default): money moves today — an optional first movement, amount + account together.
   * `existing`: the debt was there before the app — the amount still owed, no account (debt_opening).
   */
  start?: DebtStart;
  amount: string;
  accountId: number | null;
  /** Debt currency when there is no first movement (otherwise the account's). */
  currency: string;
  title: string;
  memberId: number | null;
  /** Opened on (and the first movement's day). */
  day: string;
  /** Optional due date, YYYY-MM-DD or ''. */
  dueOn: string;
  planOn: boolean;
  planAmount: string;
  planDay: number | null;
}

export type DebtStart = 'now' | 'existing';

export type DebtFormField = 'counterparty' | 'cpName' | 'cpPhone' | 'amount' | 'account' | 'title' | 'day' | 'dueOn' | 'planAmount' | 'planDay';
export type DebtFormErrorCode = 'required' | 'invalid' | 'too_precise' | 'too_large' | 'positive' | 'too_long' | 'future' | 'before_opened';
export type DebtFormErrors = Partial<Record<DebtFormField, DebtFormErrorCode>>;

export interface DebtFormContext {
  accounts: readonly Account[];
  counterparties: readonly Counterparty[];
  timezone: string;
  now: Date;
}

export const PHONE_PATTERN = /^\+?[0-9]{7,15}$/;

/** Phone as typed ("+998 90 123-45-67") → contract form ("+998901234567"); '' stays ''. */
export function normalizePhone(text: string): string {
  return text.replace(/[\s()-]/g, '');
}

/** The currency the amount is read in: the account's once picked (money moving now), else the chosen one. */
export function debtFormCurrency(state: DebtFormState, accounts: readonly Account[]): string {
  if (state.start === 'existing') return state.currency;
  return accounts.find((a) => a.id === state.accountId)?.currency ?? state.currency;
}

export function buildDebtCreateBody(state: DebtFormState, ctx: DebtFormContext): { errors: DebtFormErrors; body: DebtCreate | null } {
  const errors: DebtFormErrors = {};
  const currency = debtFormCurrency(state, ctx.accounts);

  let counterparty: DebtCreate['counterparty'] | undefined;
  if (state.newCounterparty) {
    const name = state.cpName.trim();
    if (!name) errors.cpName = 'required';
    else if (name.length > 80) errors.cpName = 'too_long';
    const phone = normalizePhone(state.cpPhone);
    if (phone && !PHONE_PATTERN.test(phone)) errors.cpPhone = 'invalid';
    counterparty = { name, kind: state.cpKind, ...(phone ? { phone } : {}) };
  } else if (!ctx.counterparties.some((c) => c.id === state.counterpartyId && !c.archived)) {
    errors.counterparty = 'required';
  }

  const existing = state.start === 'existing';
  let initialAmount: bigint | null = null;
  // An existing debt is nothing but its outstanding amount, so there the amount is required.
  if (state.amount.trim() || existing) {
    const parsed = parseAmount(state.amount, currency);
    if (!parsed.ok) errors.amount = parsed.error === 'empty' ? 'required' : parsed.error === 'negative' ? 'invalid' : parsed.error;
    else if (parsed.minor <= 0n) errors.amount = 'positive';
    else initialAmount = parsed.minor;
    if (!existing) {
      const account = ctx.accounts.find((a) => a.id === state.accountId);
      if (!account || account.archived) errors.account = 'required';
    }
  }

  const today = dayKey(ctx.now, ctx.timezone);
  if (!parseDayKey(state.day)) errors.day = 'required';
  else if (state.day > today) errors.day = 'future';
  if (state.dueOn) {
    if (!parseDayKey(state.dueOn)) errors.dueOn = 'invalid';
    else if (state.dueOn < state.day) errors.dueOn = 'before_opened';
  }

  let planAmount: bigint | null = null;
  if (state.planOn) {
    const parsed = parseAmount(state.planAmount, currency);
    if (!parsed.ok) errors.planAmount = parsed.error === 'empty' ? 'required' : parsed.error === 'negative' ? 'invalid' : parsed.error;
    else if (parsed.minor <= 0n) errors.planAmount = 'positive';
    else planAmount = parsed.minor;
    if (state.planDay === null || state.planDay < 1 || state.planDay > 28) errors.planDay = 'required';
  }

  const title = state.title.trim();
  if (title.length > 120) errors.title = 'too_long';

  if (Object.keys(errors).length > 0) return { errors, body: null };

  const body: DebtCreate = { direction: variantDirection(state.variant), openedOn: state.day };
  if (counterparty) body.counterparty = counterparty;
  else body.counterpartyId = state.counterpartyId!;
  if (state.memberId !== null) body.memberId = state.memberId;
  if (title) body.title = title;
  if (state.dueOn) body.dueOn = state.dueOn;
  if (planAmount !== null && state.planDay !== null) {
    body.planAmountMinor = minorToNumber(planAmount);
    body.planDay = state.planDay;
  }
  if (initialAmount !== null && existing) {
    // No accountId: the server records a debt_opening, which touches no account balance.
    body.currency = currency;
    body.initial = { amountMinor: minorToNumber(initialAmount), occurredAt: occurredAtForDay(state.day, ctx.timezone, ctx.now) };
  } else if (initialAmount !== null && state.accountId !== null) {
    body.initial = {
      amountMinor: minorToNumber(initialAmount),
      accountId: state.accountId,
      occurredAt: occurredAtForDay(state.day, ctx.timezone, ctx.now),
    };
  } else {
    body.currency = currency;
  }
  return { errors, body };
}

/** "Har oy 15-kuni 1 450 000 soʻm" or null. */
export function planText(debt: Pick<Debt, 'planAmountMinor' | 'planDay' | 'currency'>, t: T): string | null {
  if (debt.planAmountMinor === null || debt.planDay === null) return null;
  return t('debt.info.planValue', { day: debt.planDay, amount: formatMoney(debt.planAmountMinor, debt.currency) });
}

// ── Paying back a family debt ──────────────────────────────────────────────

export interface RepayAccounts {
  debtorId: number;
  creditorId: number;
  /** The debtor's account the money leaves (in the debt's currency), if they have one. */
  fromId: number | null;
  /** The creditor's account the money arrives on (in the debt's currency), if they have one. */
  toId: number | null;
}

/** A member's first active account in the currency, in the household's account order. */
function ownAccount(accounts: readonly Account[], memberId: number, currency: string): Account | undefined {
  return accounts
    .filter((a) => !a.archived && a.ownerMemberId === memberId && a.currency === currency)
    .sort((a, b) => a.sortOrder - b.sortOrder || a.id - b.id)[0];
}

/** Who pays whom to settle an internal debt, and from / to which accounts; null when settled. */
export function repayAccounts(
  debt: Pick<Debt, 'memberAId' | 'memberBId' | 'balanceMinor' | 'currency'>,
  accounts: readonly Account[],
): RepayAccounts | null {
  const position = internalPosition(debt);
  if (!position) return null;
  return {
    debtorId: position.debtorId,
    creditorId: position.creditorId,
    fromId: ownAccount(accounts, position.debtorId, debt.currency)?.id ?? null,
    toId: ownAccount(accounts, position.creditorId, debt.currency)?.id ?? null,
  };
}

/**
 * The "pay it back" transfer form. Prefilled (both accounts, "Qarzni qaytarish" preselected) only when
 * the debtor and the creditor both have an account in the debt's currency: otherwise the viewer's own
 * default account would fill the gap, and a third member would record a loan between themselves and
 * one of the pair. Then it is a plain transfer form, and the screen says why.
 */
export function repayLink(repay: RepayAccounts | null): string {
  if (!repay || repay.fromId === null || repay.toId === null) return '/tx/new?type=transfer';
  const params = new URLSearchParams({ type: 'transfer', loan: 'repay', from: String(repay.fromId), to: String(repay.toId) });
  return `/tx/new?${params.toString()}`;
}

// ── Counterparties ─────────────────────────────────────────────────────────

export interface CounterpartyForm {
  name: string;
  kind: CounterpartyKind;
  phone: string;
  note: string;
}

export type CounterpartyField = 'name' | 'phone' | 'note';
export type CounterpartyErrors = Partial<Record<CounterpartyField, 'required' | 'too_long' | 'invalid'>>;

export function counterpartyForm(c: Counterparty): CounterpartyForm {
  return { name: c.name, kind: c.kind, phone: c.phone ?? '', note: c.note };
}

/**
 * Validates an edit. The body has what changed (an empty phone clears it: `null`) plus the kind,
 * which is always sent (see CounterpartyPatch); `changed` is false when there is nothing to save.
 */
export function buildCounterpartyUpdate(
  original: Counterparty,
  form: CounterpartyForm,
): { errors: CounterpartyErrors; body: CounterpartyPatch | null; changed: boolean } {
  const errors: CounterpartyErrors = {};
  const name = form.name.trim();
  if (!name) errors.name = 'required';
  else if (name.length > 80) errors.name = 'too_long';
  const phone = normalizePhone(form.phone.trim());
  if (phone && !PHONE_PATTERN.test(phone)) errors.phone = 'invalid';
  const note = form.note.trim();
  if (note.length > 300) errors.note = 'too_long';
  if (Object.keys(errors).length > 0) return { errors, body: null, changed: false };
  const body: CounterpartyPatch = { kind: form.kind };
  if (name !== original.name) body.name = name;
  if ((phone || null) !== original.phone) body.phone = phone || null;
  if (note !== original.note) body.note = note;
  return { errors, body, changed: Object.keys(body).length > 1 || form.kind !== original.kind };
}

/** Active ones first, then archived; by name within each. */
export function sortForManagement(list: readonly Counterparty[]): Counterparty[] {
  return [...list].sort((a, b) => Number(a.archived) - Number(b.archived) || a.name.localeCompare(b.name));
}

/** Counterparty list for the picker: the variant's kind first, then by name. */
export function sortCounterparties(list: readonly Counterparty[], kind: CounterpartyKind): Counterparty[] {
  return list
    .filter((c) => !c.archived)
    .sort((a, b) => Number(b.kind === kind) - Number(a.kind === kind) || a.name.localeCompare(b.name));
}
