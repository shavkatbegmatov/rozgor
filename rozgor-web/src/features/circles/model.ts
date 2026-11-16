import type { Circle, CircleHousehold, Household, Pot, PotCreate, PotDetail, PotEntry, PotEntryCreate, PotEntryPatch, PotMember, PotRecord, PotSettlement, PotUpdate } from '../../api/types';
import { minorToInput, minorToNumber, parseAmount } from '../../lib/amount';
import { formatMoney, toMinor } from '../../lib/money';
import type { CT } from './i18n';

/**
 * Pure rules of the circle screens. Positions and settlements always come from the server; the
 * client only words them. A client-side figure here (a monthly contribution per household) is a
 * display-only product of server numbers, exact in BigInt.
 */

// ── Who is who ─────────────────────────────────────────────────────────────

export const TITLE_MAX = 80;

/** Flash key: the entry form tells the pot screen that the server had it saved already (200). */
export const ENTRY_REPLAYED = 'circle.entry.replayed';

/** A route id that can exist (a positive safe integer): anything else is "not found" at once. */
export const isId = (value: number) => Number.isSafeInteger(value) && value > 0;
export const NOTE_MAX = 300;
export const WEIGHT_MAX = 1000;

/**
 * Circles belong to the user across all their households (contract: owner or adult of a member
 * household). The entry points show when the user is an owner or adult in ANY household — not
 * only the selected one; inside a circle `isMine` and the server decide.
 */
export const canUseCircles = (households: readonly Pick<Household, 'myRole'>[]) => households.some((h) => h.myRole === 'owner' || h.myRole === 'adult');

/** A household's circle label; one that has left the circle is marked "(chiqib ketgan)" when `t` is given. */
export function labelOf(circle: Pick<Circle, 'households'>, householdId: number | null, t?: CT): string {
  if (householdId === null) return '…';
  const h = circle.households.find((x) => x.householdId === householdId);
  if (!h) return '…';
  return !h.active && t ? t('circle.departedLabel', { label: h.label }) : h.label;
}

/** Households still in the circle (pickers and the member list never offer departed ones). */
export const activeHouseholds = (circle: Pick<Circle, 'households'>): CircleHousehold[] => circle.households.filter((h) => h.active);

/** Households of the circle I may act for, in circle order. */
export const myCircleHouseholds = (circle: Pick<Circle, 'households'>): CircleHousehold[] => circle.households.filter((h) => h.active && h.isMine);

/** My households among a pot's members, in circle order. */
export function myPotHouseholds(circle: Pick<Circle, 'households'>, members: readonly PotMember[]): CircleHousehold[] {
  return circle.households.filter((h) => h.active && h.isMine && members.some((m) => m.householdId === h.householdId));
}

/** Am I the owner of that household (renaming its label, leaving)? Known from /me. */
export const ownsHousehold = (households: readonly Household[], householdId: number) => households.some((h) => h.id === householdId && h.myRole === 'owner');

export type HouseholdAction = 'rename' | 'makeAdmin' | 'removeAdmin' | 'remove' | 'leave';

/** What I may do with a household of the circle (contract: updateCircleHousehold, leaveCircle). */
export function householdActions(circle: Pick<Circle, 'iAmAdmin'>, h: CircleHousehold, myHouseholds: readonly Household[]): HouseholdAction[] {
  const owner = h.isMine && ownsHousehold(myHouseholds, h.householdId);
  const out: HouseholdAction[] = [];
  if (owner || circle.iAmAdmin) out.push('rename');
  if (circle.iAmAdmin) out.push(h.isAdmin ? 'removeAdmin' : 'makeAdmin');
  if (owner) out.push('leave');
  else if (circle.iAmAdmin) out.push('remove');
  return out;
}

/** Edit, close and reopen: the household that opened the pot, or the circle admin (contract: updatePot). */
export const canManagePot = (circle: Pick<Circle, 'iAmAdmin' | 'households'>, pot: Pick<Pot, 'createdByHouseholdId'>) =>
  circle.iAmAdmin || circle.households.some((h) => h.isMine && h.householdId === pot.createdByHouseholdId);

/** The acting household by default: the current one when it can act here, else the first of mine. */
export function defaultActing(options: readonly CircleHousehold[], currentHouseholdId: number): number | null {
  return (options.find((h) => h.householdId === currentHouseholdId) ?? options[0])?.householdId ?? null;
}

// ── Positions ──────────────────────────────────────────────────────────────

export type PositionSign = 'plus' | 'minus' | 'zero';

export function positionSign(netMinor: number | bigint): PositionSign {
  const v = toMinor(netMinor) ?? 0n;
  return v > 0n ? 'plus' : v < 0n ? 'minus' : 'zero';
}

const abs = (v: number | bigint): number | bigint => (typeof v === 'bigint' ? (v < 0n ? -v : v) : Math.abs(v));

/**
 * One household's position in words. Mine, when I act for only one household in the pot: "Sizga …
 * qaytishi kerak" / "Siz … berishingiz kerak" / "Hisob-kitob teng". Mine when I act for several:
 * the same with the household's label in front (otherwise "siz" would be ambiguous). Another
 * household: "{label}: ularga … qaytishi kerak" / "{label}: ular … berishi kerak".
 */
export function positionText(t: CT, p: { netMinor: number | bigint; currency: string; mine: boolean; label: string; mineCount: number }): string {
  const sign = positionSign(p.netMinor);
  const amount = formatMoney(abs(p.netMinor), p.currency);
  const label = p.label;
  if (p.mine && p.mineCount <= 1) return sign === 'zero' ? t('pos.zero') : t(sign === 'plus' ? 'pos.you.plus' : 'pos.you.minus', { amount });
  if (sign === 'zero') return t('pos.named.zero', { label });
  if (p.mine) return t(sign === 'plus' ? 'pos.mine.plus' : 'pos.mine.minus', { label, amount });
  return t(sign === 'plus' ? 'pos.other.plus' : 'pos.other.minus', { label, amount });
}

/** A pot's line in lists: my households' position (the server's `myNetMinor`), or "not taking part". */
export function potSummaryText(t: CT, pot: Pick<Pot, 'myNetMinor' | 'currency'>): string {
  if (pot.myNetMinor === null) return t('pos.notMember');
  return positionText(t, { netMinor: pot.myNetMinor, currency: pot.currency, mine: true, label: '', mineCount: 1 });
}

/** Rows of the positions list: mine first, then the others in circle order. */
export function orderedBalances(circle: Pick<Circle, 'households'>, pot: Pick<PotDetail, 'balances'>) {
  const order = (id: number) => {
    const i = circle.households.findIndex((h) => h.householdId === id);
    return i < 0 ? Number.MAX_SAFE_INTEGER : i;
  };
  const mine = (id: number) => circle.households.some((h) => h.householdId === id && h.isMine);
  return [...pot.balances].sort((a, b) => Number(mine(b.householdId)) - Number(mine(a.householdId)) || order(a.householdId) - order(b.householdId));
}

/** Monthly contribution of each member of a fund: `monthlyMinor × weight` (display only, exact). */
export function monthlyByMember(pot: Pick<PotDetail, 'monthlyMinor' | 'members'>): { householdId: number; amount: bigint }[] {
  if (pot.monthlyMinor === null) return [];
  const per = toMinor(pot.monthlyMinor) ?? 0n;
  return pot.members.filter((m) => m.weight > 0).map((m) => ({ householdId: m.householdId, amount: per * BigInt(m.weight) }));
}

// ── Settlement → a prefilled transfer ──────────────────────────────────────

/** Query string of the entry form for a suggested settlement: a transfer from → to of that amount. */
export function settlementQuery(s: PotSettlement): string {
  return new URLSearchParams({ kind: 'transfer', from: String(s.fromHouseholdId), to: String(s.toHouseholdId), amount: String(s.amountMinor) }).toString();
}

// ── Pot form ───────────────────────────────────────────────────────────────

export interface PotFormState {
  kind: PotCreate['kind'];
  title: string;
  householdId: number | null;
  currency: string;
  startsOn: string;
  note: string;
  /** Included households and their shares (weight); absent = not taking part. */
  members: Record<number, number>;
  unequal: boolean;
  custodianId: number | null;
  monthly: string;
}

export type PotFormError = 'title' | 'members' | 'weights' | 'monthly' | 'custodian';
export type PotErrors = Partial<Record<PotFormError, true>>;

function potMembers(state: PotFormState, order: readonly number[]): PotMember[] {
  return order.filter((id) => state.members[id] !== undefined).map((id) => ({ householdId: id, weight: state.unequal ? state.members[id]! : 1 }));
}

function checkPot(state: PotFormState, order: readonly number[]): { errors: PotErrors; members: PotMember[]; monthly: bigint | null } {
  const errors: PotErrors = {};
  const title = state.title.trim();
  if (!title || title.length > TITLE_MAX) errors.title = true;
  const members = potMembers(state, order);
  if (members.length < 2) errors.members = true;
  else if (members.every((m) => m.weight === 0)) errors.weights = true;
  let monthly: bigint | null = null;
  if (state.kind === 'fund') {
    if (state.monthly.trim()) {
      const parsed = parseAmount(state.monthly, state.currency);
      if (!parsed.ok || parsed.minor < 1n) errors.monthly = true;
      else monthly = parsed.minor;
    }
    if (state.custodianId !== null && !members.some((m) => m.householdId === state.custodianId)) errors.custodian = true;
  }
  return { errors, members, monthly };
}

/** A new pot. Equal shares send weight 1 for everyone; fund fields only for a fund. */
export function buildPotCreate(state: PotFormState, order: readonly number[]): { body: PotCreate | null; errors: PotErrors } {
  const { errors, members, monthly } = checkPot(state, order);
  if (Object.keys(errors).length > 0 || state.householdId === null) return { body: null, errors };
  const body: PotCreate = { kind: state.kind, title: state.title.trim(), householdId: state.householdId, currency: state.currency, members };
  if (state.startsOn) body.startsOn = state.startsOn;
  if (state.note.trim()) body.note = state.note.trim();
  if (state.kind === 'fund') {
    if (state.custodianId !== null) body.custodianHouseholdId = state.custodianId;
    if (monthly !== null) body.monthlyMinor = minorToNumber(monthly);
  }
  return { body, errors };
}

const sameMembers = (a: readonly PotMember[], b: readonly PotMember[]) =>
  a.length === b.length && a.every((m) => b.some((x) => x.householdId === m.householdId && x.weight === m.weight));

/** Only what changed; an empty object means "nothing to save". */
export function buildPotUpdate(original: PotDetail, state: PotFormState, order: readonly number[]): { body: PotUpdate | null; errors: PotErrors } {
  const { errors, members, monthly } = checkPot(state, order);
  if (Object.keys(errors).length > 0) return { body: null, errors };
  const body: PotUpdate = {};
  if (state.title.trim() !== original.title) body.title = state.title.trim();
  if (state.note.trim() !== original.note) body.note = state.note.trim();
  if (!sameMembers(members, original.members)) body.members = members;
  if (original.kind === 'fund') {
    if (state.custodianId !== original.custodianHouseholdId) body.custodianHouseholdId = state.custodianId;
    const nextMonthly = monthly === null ? null : minorToNumber(monthly);
    if (nextMonthly !== original.monthlyMinor) body.monthlyMinor = nextMonthly;
  }
  return { body, errors };
}

/** Form state of an existing pot; shares are shown as unequal as soon as any differs from 1. */
export function potFormFrom(pot: PotDetail): PotFormState {
  const members: Record<number, number> = {};
  for (const m of pot.members) members[m.householdId] = m.weight;
  return {
    // A gap is never edited here (its own screen); the form knows events and funds only.
    kind: pot.kind === 'fund' ? 'fund' : 'event',
    title: pot.title,
    householdId: pot.createdByHouseholdId,
    currency: pot.currency,
    startsOn: pot.startsOn,
    note: pot.note,
    members,
    unequal: pot.members.some((m) => m.weight !== 1),
    custodianId: pot.custodianHouseholdId,
    monthly: pot.monthlyMinor === null ? '' : minorToInput(pot.monthlyMinor, pot.currency),
  };
}

// ── Entry form ─────────────────────────────────────────────────────────────

export interface EntryFormState {
  kind: PotEntry['kind'];
  fromId: number | null;
  toId: number | null;
  amount: string;
  occurredOn: string;
  note: string;
  record: boolean;
  accountId: number | null;
  categoryId: number | null;
}

export type EntryFormError = 'amount' | 'to' | 'record' | 'note' | 'from';
export type EntryErrors = Partial<Record<EntryFormError, true>>;

function checkEntry(state: EntryFormState, currency: string, withRecord: boolean): { errors: EntryErrors; amount: bigint | null; record: PotRecord | null } {
  const errors: EntryErrors = {};
  const parsed = parseAmount(state.amount, currency);
  const amount = parsed.ok && parsed.minor >= 1n ? parsed.minor : null;
  if (amount === null) errors.amount = true;
  if (state.fromId === null) errors.from = true;
  if (state.kind === 'transfer' && (state.toId === null || state.toId === state.fromId)) errors.to = true;
  if (state.note.length > NOTE_MAX) errors.note = true;
  let record: PotRecord | null = null;
  if (withRecord && state.record) {
    if (state.accountId === null || state.categoryId === null) errors.record = true;
    else record = { accountId: state.accountId, categoryId: state.categoryId };
  }
  return { errors, amount, record };
}

/** A new entry with its idempotency key; `record` only when asked for, with that household's account and category. */
export function buildEntryCreate(state: EntryFormState, currency: string, clientId: string): { body: PotEntryCreate | null; errors: EntryErrors } {
  const { errors, amount, record } = checkEntry(state, currency, true);
  if (Object.keys(errors).length > 0 || amount === null || state.fromId === null) return { body: null, errors };
  const body: PotEntryCreate = { kind: state.kind, fromHouseholdId: state.fromId, amountMinor: minorToNumber(amount), clientId };
  if (state.kind === 'transfer' && state.toId !== null) body.toHouseholdId = state.toId;
  if (state.occurredOn) body.occurredOn = state.occurredOn;
  if (state.note.trim()) body.note = state.note.trim();
  if (record) body.record = record;
  return { body, errors };
}

export function buildEntryPatch(original: PotEntry, state: EntryFormState): { body: PotEntryPatch | null; errors: EntryErrors } {
  const { errors, amount } = checkEntry({ ...state, kind: original.kind, fromId: original.fromHouseholdId }, original.currency, false);
  if (Object.keys(errors).length > 0 || amount === null) return { body: null, errors };
  const body: PotEntryPatch = {};
  const next = minorToNumber(amount);
  if (next !== original.amountMinor) body.amountMinor = next;
  if (original.kind === 'transfer' && state.toId !== null && state.toId !== original.toHouseholdId) body.toHouseholdId = state.toId;
  if (state.occurredOn && state.occurredOn !== original.occurredOn) body.occurredOn = state.occurredOn;
  if (state.note.trim() !== original.note) body.note = state.note.trim();
  return { body, errors };
}

/** Prefill from the query string (?kind=transfer&from=&to=&amount=): only values that make sense here. */
export function entryPrefill(query: URLSearchParams, mine: readonly number[], members: readonly number[]): Partial<EntryFormState> & { amountMinor?: bigint } {
  const out: Partial<EntryFormState> & { amountMinor?: bigint } = {};
  const kind = query.get('kind');
  if (kind === 'expense' || kind === 'transfer') out.kind = kind;
  const from = Number(query.get('from'));
  if (mine.includes(from)) out.fromId = from;
  const to = Number(query.get('to'));
  if (members.includes(to) && to !== out.fromId) out.toId = to;
  const amount = query.get('amount');
  if (amount && /^\d{1,16}$/.test(amount)) {
    const minor = BigInt(amount);
    if (minor >= 1n) out.amountMinor = minor;
  }
  return out;
}

// ── Small shared helpers of the screens ────────────────────────────────────

export function entryTitle(t: CT, circle: Pick<Circle, 'households'>, e: Pick<PotEntry, 'kind' | 'fromHouseholdId' | 'toHouseholdId'>): string {
  const from = labelOf(circle, e.fromHouseholdId, t);
  return e.kind === 'expense' ? t('entry.title.expense', { from }) : t('entry.title.transfer', { from, to: labelOf(circle, e.toHouseholdId, t) });
}

