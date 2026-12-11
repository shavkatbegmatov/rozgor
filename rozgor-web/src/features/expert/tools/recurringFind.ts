/**
 * "Muntazam toʻlovlar": payments and incomes among the loaded rows that come back every month or
 * every week (rent, internet, a phone, a subscription, a kindergarten, a salary), each one a proposal
 * for a recurring rule — which only reminds; it never writes money. Pure; works on the grid's rows as
 * they are now (the draft included, rows staged for deletion left out), like the duplicates.
 *
 * Rows      only a plain expense or income takes part: positive, not a transfer's fee, not linked to
 *           a debt (a rule's payment would drop the link), to a utility service (it reminds on its
 *           own: a rule would remind twice) or to a rule (already covered), in a category that may
 *           still be chosen — and never a secret expense, sealed or the user's own: a rule is seen by
 *           the whole household, so its title and category would tell the secret.
 * Groups    two passes; a row a series of the first pass took is not used by the second.
 *           1. By note: type, currency, category and the note's key (at least 3 letters). The amount
 *              may vary (a bill).
 *           2. By amount: the other rows by type, currency and category, sorted by amount and cut
 *              where one amount is more than 15 % above the one before it; a run is kept when its
 *              largest amount is at most 1.5 × its smallest.
 * Monthly   the anchor is the day of the month closest to all the payments on a 30-day circle (so the
 *           30th, the 1st and the 2nd meet around the month's turn). Months are counted around it
 *           (anchor ± half a month): for an anchor near the middle these are the calendar months, and
 *           a payment made on the 30th for the 1st counts in the month it is for. At least 3 months
 *           with a payment, at least 75 % of the months from the first to the last, at most
 *           max(1, ⌊M / 4⌋) months with two or more (a correction or a double payment is tolerated, a
 *           habit is not); in each month the payment nearest the anchor is at most 7 days from it;
 *           the last one at most 45 days before the reference day (a stopped subscription is not
 *           proposed). A rule's day is 1–28: a payer of the 29th–31st is reminded on the 28th.
 * Weekly    at least 4 payments; at least 75 % of the gaps between them are 6–8 days; at most
 *           max(1, ⌊count / 4⌋) weeks with two or more (weeks centred on the usual weekday); the
 *           weekday is the most common one; the last payment at most 10 days before the reference.
 * Yearly    not looked for: a window of at most 400 days holds at most two payments of a year, which
 *           proves nothing.
 * Reference the earlier of today and the period's last day.
 * Strong    monthly in 6 months or more, weekly 8 payments or more.
 * Next due  the schedule's first date on or after the later of today and the last payment + 15 days
 *           (weekly: + 4) — a period already paid early is not reminded again.
 * Existing  an active (unarchived) rule of the same type, category, currency and frequency, on the
 *           series' day (monthly: at most 7 days from it on the 30-day circle; weekly: the same
 *           weekday), whose amount is open or within 1.5 × of the last payment: the series is shown as
 *           covered. Without the day, two services of one category at a similar price would read as one.
 *
 * Linear apart from the sorts (O(n log n)); 20 000 rows are fine.
 */
import type { Account, Category, Member, RecurringRule } from '../../../api/types';
import { minorToInput } from '../../../lib/amount';
import { dayKey, parseDayKey, shiftDay } from '../../../lib/dates';
import { firstDueOn, TITLE_MAX, type RuleContext, type RuleFormState, type Schedule } from '../../utilities/recurring';
import type { GridRow } from '../model/draft';
import { periodDays, type Period } from '../model/period';
import { isFeeRow } from '../model/rules';
import type { RowKey } from '../model/types';
import { noteKey, suggestable } from './statement/suggest';

export type RecurKind = 'expense' | 'income';
export type RecurBasis = 'note' | 'amount';
export type RecurFrequency = 'monthly' | 'weekly';

export interface RecurAmounts {
  min: bigint;
  max: bigint;
  /** The latest payment's amount. */
  last: bigint;
  /** The median: what the series usually is (orders the list). */
  typical: bigint;
  /** The last amount when the last two payments are equal; null: "har safar har xil". */
  fixed: bigint | null;
}

export interface RecurCandidate {
  /** Basis, group and rows: a dismissal holds while the series stays the same. */
  id: string;
  kind: RecurKind;
  currency: string;
  categoryId: number;
  basis: RecurBasis;
  frequency: RecurFrequency;
  /** Monthly: the day of the month the payments gather around (1–30). */
  anchorDay: number | null;
  /** Monthly: the rule's day, the anchor clamped to 1–28. */
  dayOfMonth: number | null;
  /** Weekly: ISO weekday, 1 = Monday … 7 = Sunday. */
  weekday: number | null;
  /** The series' rows in time order. */
  keys: RowKey[];
  /** Months (weekly: weeks) with a payment, and how many there are from the first to the last. */
  hits: number;
  span: number;
  strong: boolean;
  amount: RecurAmounts;
  /** First and last payment (local days). */
  firstDay: string;
  lastDay: string;
  /** The account a rule would name; null: asked at each payment. */
  accountId: number | null;
  memberId: number;
  title: string;
  /** The day the schedule starts from (never before today), and its first date on or after it. */
  startOn: string;
  nextDueOn: string;
  /** A rule that already covers the series (null also while the rules load). */
  existing: RecurringRule | null;
}

export interface RecurContext {
  timezone: string;
  /** Today in the household zone. */
  today: string;
  /** The loaded period's last day. */
  periodTo: string;
  myMemberId: number;
  categories: readonly Category[];
  accounts: readonly Account[];
  /** The household's active members. */
  members: readonly Pick<Member, 'id' | 'role'>[];
  /** The household's recurring rules, archived included; null while they load. */
  rules: readonly RecurringRule[] | null;
}

export const MAX_CANDIDATES = 50;
/** The shortest three whole calendar months (February to April of a common year). */
export const MIN_PERIOD_DAYS = 89;
/** A new rule's reminder, as the app's own rule form starts it. */
export const DEFAULT_REMIND_DAYS = 1;

const NOTE_LETTERS = 3;
const MONTH = { min: 3, spread: 7, recent: 45, startAfter: 15, strong: 6 } as const;
const WEEK = { min: 4, gapMin: 6, gapMax: 8, recent: 10, startAfter: 4, strong: 8 } as const;
const DAY_MS = 86_400_000;
const CYCLE = 30;

/** The period is too short to show three months of a series. */
export const isShortPeriod = (period: Period) => periodDays(period) < MIN_PERIOD_DAYS;

interface Occurrence {
  row: GridRow;
  /** Local day, its number (days since 1970-01-01) and its day of the month. */
  day: string;
  dayNo: number;
  dom: number;
  at: number;
  amount: bigint;
}

interface Fit {
  frequency: RecurFrequency;
  anchorDay: number | null;
  weekday: number | null;
  hits: number;
  span: number;
  strong: boolean;
}

const LETTER = /\p{L}/gu;
const positiveMod = (a: number, n: number) => ((a % n) + n) % n;
const dayNumber = (key: string) => {
  const p = parseDayKey(key)!;
  return Date.UTC(p.year, p.month - 1, p.day) / DAY_MS;
};
const isoWeekdayOf = (dayNo: number) => positiveMod(dayNo + 3, 7) + 1;
const byTime = (a: Occurrence, b: Occurrence) => a.at - b.at || (a.row.key < b.row.key ? -1 : a.row.key > b.row.key ? 1 : 0);
const minBig = (a: bigint, b: bigint) => (a < b ? a : b);
const maxBig = (a: bigint, b: bigint) => (a > b ? a : b);
/** `small` and `large` (small ≤ large) differ by at most `num/den` times. */
const within = (small: bigint, large: bigint, num: bigint, den: bigint) => large * den <= small * num;

function push<K, V>(map: Map<K, V[]>, key: K, value: V) {
  const list = map.get(key);
  if (list) list.push(value);
  else map.set(key, [value]);
}

function eligible(row: GridRow, category: (id: number) => Category | undefined): boolean {
  if (row.deleted || row.cascade) return false;
  const tx = row.tx;
  if (tx.type !== 'expense' && tx.type !== 'income') return false;
  if (isFeeRow(tx) || tx.amountMinor <= 0) return false;
  // Privacy: a rule is the household's — no secret expense, not even the user's own.
  if (tx.secret !== false) return false;
  if (tx.utilityServiceId !== null || tx.recurringRuleId !== null || tx.debtId !== null) return false;
  return tx.categoryId !== null && suggestable(category(tx.categoryId), tx.type);
}

// ── Cadence ─────────────────────────────────────────────────────────────────

/** Distance of two days of the month on a 30-day circle (the 31st is the 1st's neighbour). */
function circular(a: number, b: number): number {
  const d = Math.abs(positiveMod(a, CYCLE) - positiveMod(b, CYCLE));
  return Math.min(d, CYCLE - d);
}

/**
 * The day of the month (1–30) with the least total distance to the payments. Of tied days, the first
 * of their run around the circle: of the 30th and the 1st, the 30th — a reminder is better early.
 */
function anchorOf(list: readonly Occurrence[]): number {
  const sums: number[] = [];
  for (let p = 0; p < CYCLE; p++) sums.push(list.reduce((s, o) => s + circular(p, o.dom), 0));
  const best = Math.min(...sums);
  let pick = 1;
  for (let p = 0; p < CYCLE; p++) {
    if (sums[p] === best && sums[(p + CYCLE - 1) % CYCLE] !== best) {
      pick = p;
      break;
    }
  }
  return pick === 0 ? CYCLE : pick;
}

function monthly(list: readonly Occurrence[], refNo: number): Fit | null {
  if (list.length < MONTH.min) return null;
  const anchor = anchorOf(list);
  // Months around the anchor: shifting by (15 − anchor) days puts the anchor in a month's middle.
  const shift = 15 - anchor;
  const months = new Map<number, Occurrence[]>();
  for (const o of list) {
    const d = new Date((o.dayNo + shift) * DAY_MS);
    push(months, d.getUTCFullYear() * 12 + d.getUTCMonth(), o);
  }
  const hits = months.size;
  if (hits < MONTH.min) return null;
  let first = Infinity;
  let last = -Infinity;
  let doubles = 0;
  for (const [index, inMonth] of months) {
    first = Math.min(first, index);
    last = Math.max(last, index);
    if (inMonth.length >= 2) doubles++;
    const nearest = inMonth.reduce((m, o) => Math.min(m, circular(o.dom, anchor)), CYCLE);
    if (nearest > MONTH.spread) return null;
  }
  const span = last - first + 1;
  if (4 * hits < 3 * span) return null;
  if (doubles > Math.max(1, Math.floor(hits / 4))) return null;
  if (list[list.length - 1]!.dayNo < refNo - MONTH.recent) return null;
  return { frequency: 'monthly', anchorDay: anchor, weekday: null, hits, span, strong: hits >= MONTH.strong };
}

function weekly(list: readonly Occurrence[], refNo: number): Fit | null {
  if (list.length < WEEK.min) return null;
  let regular = 0;
  for (let i = 1; i < list.length; i++) {
    const gap = list[i]!.dayNo - list[i - 1]!.dayNo;
    if (gap >= WEEK.gapMin && gap <= WEEK.gapMax) regular++;
  }
  if (4 * regular < 3 * (list.length - 1)) return null;
  // The usual weekday; of tied ones, the latest payment's.
  const counts = new Map<number, { count: number; last: number }>();
  for (const o of list) {
    const w = isoWeekdayOf(o.dayNo);
    const c = counts.get(w);
    counts.set(w, { count: (c?.count ?? 0) + 1, last: o.dayNo });
  }
  let weekday = 1;
  let best: { count: number; last: number } | null = null;
  for (const [w, c] of counts) {
    if (!best || c.count > best.count || (c.count === best.count && c.last > best.last)) {
      best = c;
      weekday = w;
    }
  }
  // Weeks centred on that weekday: a payment a day early or late stays in its own week.
  const weeks = new Map<number, number>();
  for (const o of list) {
    const index = Math.floor((o.dayNo + 7 - weekday) / 7);
    weeks.set(index, (weeks.get(index) ?? 0) + 1);
  }
  let doubles = 0;
  for (const n of weeks.values()) if (n >= 2) doubles++;
  if (doubles > Math.max(1, Math.floor(list.length / 4))) return null;
  if (list[list.length - 1]!.dayNo < refNo - WEEK.recent) return null;
  const indices = [...weeks.keys()];
  const span = Math.max(...indices) - Math.min(...indices) + 1;
  return { frequency: 'weekly', anchorDay: null, weekday, hits: weeks.size, span, strong: list.length >= WEEK.strong };
}

const cadence = (list: readonly Occurrence[], refNo: number): Fit | null => monthly(list, refNo) ?? weekly(list, refNo);

// ── What a rule would say ───────────────────────────────────────────────────

/** The most frequent value; of tied ones, the one seen last (the list is in time order). */
function mostFrequent<T>(values: readonly T[]): T | null {
  const counts = new Map<T, { count: number; last: number }>();
  values.forEach((v, i) => counts.set(v, { count: (counts.get(v)?.count ?? 0) + 1, last: i }));
  let best: T | null = null;
  let top: { count: number; last: number } | null = null;
  for (const [v, c] of counts) {
    if (!top || c.count > top.count || (c.count === top.count && c.last > top.last)) {
      top = c;
      best = v;
    }
  }
  return best;
}

const cleanNote = (note: string) => note.replace(/\s+/g, ' ').trim();

function titleOf(list: readonly Occurrence[], category: Category | undefined): string {
  const latest = cleanNote(list[list.length - 1]!.row.tx.note);
  const title = latest || mostFrequent(list.map((o) => cleanNote(o.row.tx.note)).filter(Boolean)) || (category?.name ?? '');
  return title.length > TITLE_MAX ? title.slice(0, TITLE_MAX).trimEnd() : title;
}

function accountOf(list: readonly Occurrence[], currency: string, accounts: ReadonlyMap<number, Account>): number | null {
  const usable = (id: number | null) => {
    const a = id === null ? undefined : accounts.get(id);
    return !!a && !a.archived && a.currency === currency;
  };
  const latest = list[list.length - 1]!.row.tx.accountId;
  if (usable(latest)) return latest;
  return mostFrequent(list.map((o) => o.row.tx.accountId).filter(usable));
}

function memberOf(list: readonly Occurrence[], ctx: RecurContext): number {
  const payer = mostFrequent(list.map((o) => o.row.tx.memberId));
  const member = ctx.members.find((m) => m.id === payer);
  return member && member.role !== 'child' ? member.id : ctx.myMemberId;
}

export function scheduleOf(c: Pick<RecurCandidate, 'frequency' | 'dayOfMonth' | 'weekday'>): Schedule {
  return { frequency: c.frequency, weekday: c.weekday ?? 1, dayOfMonth: c.dayOfMonth ?? 1, month: 1 };
}

/**
 * Whether a rule's day is the series' day: monthly — within the series' own spread of its day of the
 * month (on the 30-day circle), weekly — the same weekday. Without it, two services of one category at
 * a similar price (gas on the 15th, internet on the 5th) would read as one.
 */
function sameDay(r: RecurringRule, c: Pick<RecurCandidate, 'frequency' | 'dayOfMonth' | 'weekday'>): boolean {
  if (c.frequency === 'weekly') return r.weekday !== null && r.weekday === c.weekday;
  return r.dayOfMonth !== null && c.dayOfMonth !== null && circular(r.dayOfMonth, c.dayOfMonth) <= MONTH.spread;
}

/** A rule that already stands for the series (the nearest amount first; an open amount after). */
export function existingRule(
  rules: readonly RecurringRule[],
  c: Pick<RecurCandidate, 'kind' | 'categoryId' | 'currency' | 'frequency' | 'dayOfMonth' | 'weekday' | 'amount'>,
): RecurringRule | null {
  const last = c.amount.last;
  const gap = (r: RecurringRule) => {
    if (r.amountMinor === null) return null;
    const a = BigInt(r.amountMinor);
    return a > last ? a - last : last - a;
  };
  const matches = rules.filter((r) => {
    if (r.archived || r.kind !== c.kind || r.categoryId !== c.categoryId || r.currency !== c.currency || r.frequency !== c.frequency) return false;
    if (!sameDay(r, c)) return false;
    if (r.amountMinor === null) return true;
    const a = BigInt(r.amountMinor);
    return a > 0n && within(minBig(a, last), maxBig(a, last), 3n, 2n);
  });
  matches.sort((a, b) => {
    const ga = gap(a);
    const gb = gap(b);
    if (ga !== null && gb !== null && ga !== gb) return ga < gb ? -1 : 1;
    if ((ga === null) !== (gb === null)) return ga === null ? 1 : -1;
    return a.id - b.id;
  });
  return matches[0] ?? null;
}

function candidateOf(basis: RecurBasis, group: string, list: readonly Occurrence[], fit: Fit, ctx: RecurContext, lookup: Lookup): RecurCandidate {
  const tx = list[0]!.row.tx;
  const kind = tx.type as RecurKind;
  const currency = tx.currency;
  const categoryId = tx.categoryId!;
  const keys = list.map((o) => o.row.key);
  const amounts = list.map((o) => o.amount);
  const sorted = [...amounts].sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
  const last = amounts[amounts.length - 1]!;
  const previous = amounts[amounts.length - 2];
  const amount: RecurAmounts = {
    min: sorted[0]!,
    max: sorted[sorted.length - 1]!,
    last,
    typical: sorted[(sorted.length - 1) >> 1]!,
    fixed: previous !== undefined && previous === last ? last : null,
  };
  const dayOfMonth = fit.anchorDay === null ? null : Math.min(fit.anchorDay, 28);
  const lastDay = list[list.length - 1]!.day;
  const after = shiftDay(lastDay, fit.frequency === 'monthly' ? MONTH.startAfter : WEEK.startAfter);
  const startOn = after > ctx.today ? after : ctx.today;
  const shape = { kind, categoryId, currency, frequency: fit.frequency, dayOfMonth, weekday: fit.weekday, amount };
  return {
    id: [basis, group, [...keys].sort().join(',')].join('|'),
    kind,
    currency,
    categoryId,
    basis,
    frequency: fit.frequency,
    anchorDay: fit.anchorDay,
    dayOfMonth,
    weekday: fit.weekday,
    keys,
    hits: fit.hits,
    span: fit.span,
    strong: fit.strong,
    amount,
    firstDay: list[0]!.day,
    lastDay,
    accountId: accountOf(list, currency, lookup.accounts),
    memberId: memberOf(list, ctx),
    title: titleOf(list, lookup.category(categoryId)),
    startOn,
    nextDueOn: firstDueOn(scheduleOf({ frequency: fit.frequency, dayOfMonth, weekday: fit.weekday }), startOn),
    existing: ctx.rules ? existingRule(ctx.rules, shape) : null,
  };
}

interface Lookup {
  accounts: ReadonlyMap<number, Account>;
  category: (id: number) => Category | undefined;
}

// ── The search ──────────────────────────────────────────────────────────────

/** The series found, strong first, then the longer, then the larger; at most MAX_CANDIDATES. */
export function findRecurring(rows: readonly GridRow[], ctx: RecurContext, dismissed: ReadonlySet<string> = new Set()): RecurCandidate[] {
  const categories = new Map(ctx.categories.map((c) => [c.id, c] as const));
  const lookup: Lookup = { accounts: new Map(ctx.accounts.map((a) => [a.id, a] as const)), category: (id) => categories.get(id) };
  const ref = ctx.periodTo < ctx.today ? ctx.periodTo : ctx.today;
  const refNo = dayNumber(ref);

  const occurrences: Occurrence[] = [];
  for (const row of rows) {
    if (!eligible(row, lookup.category)) continue;
    const day = dayKey(row.tx.occurredAt, ctx.timezone);
    const dayNo = dayNumber(day);
    occurrences.push({ row, day, dayNo, dom: parseDayKey(day)!.day, at: Date.parse(row.tx.occurredAt), amount: BigInt(row.tx.amountMinor) });
  }
  occurrences.sort(byTime);
  const baseKey = (o: Occurrence) => `${o.row.tx.type}|${o.row.tx.currency}|${o.row.tx.categoryId}`;

  const found: RecurCandidate[] = [];
  const used = new Set<Occurrence>();

  // 1. By note (lists stay in time order: the occurrences are sorted).
  const byNote = new Map<string, Occurrence[]>();
  for (const o of occurrences) {
    const key = noteKey(o.row.tx.note);
    if ((key.match(LETTER)?.length ?? 0) >= NOTE_LETTERS) push(byNote, `${baseKey(o)}|${key}`, o);
  }
  for (const [group, list] of byNote) {
    const fit = cadence(list, refNo);
    if (!fit) continue;
    found.push(candidateOf('note', group, list, fit, ctx, lookup));
    for (const o of list) used.add(o);
  }

  // 2. By amount, over what the first pass left.
  const byBase = new Map<string, Occurrence[]>();
  for (const o of occurrences) if (!used.has(o)) push(byBase, baseKey(o), o);
  for (const [group, list] of byBase) {
    if (list.length < MONTH.min) continue;
    const byAmount = [...list].sort((a, b) => (a.amount < b.amount ? -1 : a.amount > b.amount ? 1 : byTime(a, b)));
    let start = 0;
    for (let i = 1; i <= byAmount.length; i++) {
      if (i < byAmount.length && within(byAmount[i - 1]!.amount, byAmount[i]!.amount, 115n, 100n)) continue;
      const run = byAmount.slice(start, i);
      start = i;
      if (run.length < MONTH.min || !within(run[0]!.amount, run[run.length - 1]!.amount, 3n, 2n)) continue;
      run.sort(byTime);
      const fit = cadence(run, refNo);
      if (fit) found.push(candidateOf('amount', group, run, fit, ctx, lookup));
    }
  }

  return found
    .filter((c) => !dismissed.has(c.id))
    .sort(
      (a, b) =>
        Number(b.strong) - Number(a.strong) ||
        b.keys.length - a.keys.length ||
        (a.amount.typical > b.amount.typical ? -1 : a.amount.typical < b.amount.typical ? 1 : 0) ||
        (a.id < b.id ? -1 : a.id > b.id ? 1 : 0),
    )
    .slice(0, MAX_CANDIDATES);
}

// ── The rule form ───────────────────────────────────────────────────────────

/** The form a candidate opens with: its title, amount, schedule, account and member. */
export function ruleFormFor(c: RecurCandidate): RuleFormState {
  return {
    title: c.title,
    kind: c.kind,
    fixed: c.amount.fixed !== null,
    amount: minorToInput(c.amount.fixed ?? c.amount.last, c.currency),
    accountId: c.accountId,
    categoryId: c.categoryId,
    memberId: c.memberId,
    schedule: scheduleOf(c),
    remindDaysBefore: DEFAULT_REMIND_DAYS,
    utilityServiceId: null,
  };
}

/**
 * The context the utilities' validation and request body are built with: "today" is the candidate's
 * start, so the rule's first due date is the one shown (a period paid early is skipped) — never one
 * before today, the start never is.
 */
export function ruleContextFor(c: Pick<RecurCandidate, 'startOn'>, base: Omit<RuleContext, 'today'>): RuleContext {
  return { ...base, today: c.startOn };
}

/** Accounts a rule of the candidate may name: active, in its currency. */
export function ruleAccounts(c: Pick<RecurCandidate, 'currency'>, accounts: readonly Account[]): Account[] {
  return accounts.filter((a) => !a.archived && a.currency === c.currency);
}

/**
 * Whether the rule may leave the account to each payment: the server takes a rule's currency from its
 * account, else the household's base currency — so a series in another currency must name one.
 */
export const mayAskAccount = (c: Pick<RecurCandidate, 'currency'>, baseCurrency: string) => c.currency === baseCurrency;
