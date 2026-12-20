import type { AccountType, NetWorth, NetWorthMonth, NetWorthPosition } from '../../api/types';
import { approxInSoum, APPROX_TARGET } from '../../lib/approx';
import { parseMonthKey, type YearMonth } from '../../lib/dates';
import { currencyInfo, toMinor } from '../../lib/money';
import { ACCOUNT_TYPES } from '../accounts/grouping';
import type { PT } from './i18n';

/**
 * «Oila boyligi» (`getNetWorth`): everything the screen does beyond showing the server's figures — the
 * view chosen in the URL, the changes, the breakdown, "≈ soʻm" and the chart's scale. Pure and React-free;
 * money is BigInt minor units throughout (a chart position is the only float, and it is not money).
 */

const minor = (v: number | bigint) => toMinor(v) ?? 0n;
const abs = (v: bigint) => (v < 0n ? -v : v);

// ── The view (URL) ─────────────────────────────────────────────────────────

/** The windows the screen offers (the contract allows 1–24 months). */
export const NET_WORTH_WINDOWS = [6, 12, 24] as const;
export type NetWorthWindow = (typeof NET_WORTH_WINDOWS)[number];
export const DEFAULT_WINDOW: NetWorthWindow = 12;

/** `?months=` → one of the offered windows; anything else is the default. */
export function parseWindowParam(param: string | null): NetWorthWindow {
  return NET_WORTH_WINDOWS.find((w) => String(w) === param) ?? DEFAULT_WINDOW;
}

/** The point of today (the last one); null only for an answer without points. */
export const currentPoint = (nw: Pick<NetWorth, 'months'>): NetWorthMonth | null => nw.months.at(-1) ?? null;

/** `?month=YYYY-MM` → its point if the window has it, else today's. */
export function pickMonth(nw: Pick<NetWorth, 'months'>, param: string | null): NetWorthMonth | null {
  return nw.months.find((m) => m.month === param) ?? currentPoint(nw);
}

/** `?currency=` → that currency if the answer has it, else the first one (the server puts soʻm first); null without any. */
export function pickCurrency(nw: Pick<NetWorth, 'currencies'>, param: string | null): string | null {
  return nw.currencies.find((c) => c === param) ?? nw.currencies[0] ?? null;
}

export const positionOf = (point: Pick<NetWorthMonth, 'positions'>, currency: string): NetWorthPosition | undefined =>
  point.positions.find((p) => p.currency === currency);

export const netOf = (point: Pick<NetWorthMonth, 'positions'>, currency: string): bigint => minor(positionOf(point, currency)?.netMinor ?? 0);

/** The calendar month of a point. */
export const monthOfPoint = (point: Pick<NetWorthMonth, 'month'>): YearMonth => parseMonthKey(point.month) ?? { year: 0, month: 1 };

// ── Changes ────────────────────────────────────────────────────────────────

/**
 * Today against an earlier month-end, in one currency: `up` / `down` by `amount` (its magnitude) or
 * `same`; `percent` — the whole percent of the change against that month-end (truncated), only when it
 * was above zero (a change "from a debt" has no meaningful percent), and only from 1 %.
 */
export type NetChange = { kind: 'up' | 'down'; amount: bigint; percent: number | null; since: NetWorthMonth } | { kind: 'same'; since: NetWorthMonth };

export function changeBetween(now: bigint, before: bigint, since: NetWorthMonth): NetChange {
  const diff = now - before;
  if (diff === 0n) return { kind: 'same', since };
  const percent = before > 0n ? Number((abs(diff) * 100n) / before) : null;
  return { kind: diff > 0n ? 'up' : 'down', amount: abs(diff), percent: percent !== null && percent >= 1 ? percent : null, since };
}

/**
 * Today against the end of last month and against the window's first month-end. `first` is null when it
 * would be last month again (a window of two) and both are null for a window of one.
 */
export function changesOf(nw: Pick<NetWorth, 'months'>, currency: string): { prev: NetChange | null; first: NetChange | null } {
  const { months } = nw;
  const now = months.at(-1);
  if (!now || months.length < 2) return { prev: null, first: null };
  const today = netOf(now, currency);
  const prev = months.at(-2)!;
  const first = months[0]!;
  return {
    prev: changeBetween(today, netOf(prev, currency), prev),
    first: months.length > 2 ? changeBetween(today, netOf(first, currency), first) : null,
  };
}

// ── Breakdown ──────────────────────────────────────────────────────────────

export interface Breakdown {
  /** Account types holding a non-zero balance, in the accounts screen's order. */
  types: { type: AccountType; amount: bigint }[];
  accounts: bigint;
  /** What others owe us (adds); what we owe (taken away) — as the server gives them. */
  receivable: bigint;
  payable: bigint;
  net: bigint;
}

export function breakdownOf(position: NetWorthPosition): Breakdown {
  return {
    types: ACCOUNT_TYPES.map((type) => ({ type, amount: minor(position.byType[type]) })).filter((x) => x.amount !== 0n),
    accounts: minor(position.accountsMinor),
    receivable: minor(position.receivableMinor),
    payable: minor(position.payableMinor),
    net: minor(position.netMinor),
  };
}

// ── ≈ soʻm ─────────────────────────────────────────────────────────────────

/**
 * The point's net in every currency, approximately in soʻm at the rates of that point (`ratesDate`).
 * null unless a currency other than soʻm is in it and every such currency has a rate: a partial total
 * would mislead, and soʻm alone speaks for itself. Currencies at zero add nothing and are left out
 * (the server sends rates only for the non-zero ones).
 */
export function approxOf(point: Pick<NetWorthMonth, 'positions' | 'rates' | 'ratesDate'>): { amount: bigint; date: string } | null {
  if (!point.ratesDate) return null;
  const amounts = new Map(point.positions.map((p) => [p.currency, minor(p.netMinor)] as const).filter(([, v]) => v !== 0n));
  if (![...amounts.keys()].some((c) => c !== APPROX_TARGET)) return null;
  const amount = approxInSoum(amounts, point.rates);
  return amount === null ? null : { amount, date: point.ratesDate };
}

// ── Chart ──────────────────────────────────────────────────────────────────

export interface NetWorthBar {
  /** YYYY-MM */
  key: string;
  month: YearMonth;
  value: bigint;
  complete: boolean;
}

/** One bar per point (oldest first): the net of `currency` at that month-end (today for the current month). */
export function barsOf(nw: Pick<NetWorth, 'months'>, currency: string): NetWorthBar[] {
  return nw.months.map((m) => ({ key: m.month, month: monthOfPoint(m), value: netOf(m, currency), complete: m.complete }));
}

/**
 * The value axis: from `min` (≤ 0) to `max` (≥ 0) in steps of `step`, zero always one of the `ticks`.
 * All zero: a single tick at zero and `step` 0 (the bars have no height).
 */
export interface ChartScale {
  min: bigint;
  max: bigint;
  step: bigint;
  ticks: bigint[];
}

/** 1, 2, 5 × 10^k: the smallest such step that is at least `raw`. */
function niceStep(raw: bigint): bigint {
  if (raw <= 1n) return 1n;
  const magnitude = 10n ** BigInt(raw.toString().length - 1);
  for (const m of [1n, 2n, 5n, 10n]) if (m * magnitude >= raw) return m * magnitude;
  return 10n * magnitude;
}

/** The next nice step after `step` (… 2 → 5 → 10 → 20 …). */
function nextStep(step: bigint): bigint {
  const lead = step.toString()[0];
  return lead === '2' ? (step * 5n) / 2n : step * 2n;
}

const floorTo = (v: bigint, step: bigint) => (v >= 0n ? (v / step) * step : -((-v + step - 1n) / step) * step);
const ceilTo = (v: bigint, step: bigint) => -floorTo(-v, step);

/**
 * Rounded axis bounds and ticks for `values` (minor units): steps of 1, 2 or 5 × 10^k whole units of the
 * currency (`unit` minor units — never a fraction of a soʻm), at most `intervals` + 1 of them.
 */
export function niceScale(values: readonly bigint[], unit: bigint, intervals = 5): ChartScale {
  let lo = 0n;
  let hi = 0n;
  for (const v of values) {
    if (v < lo) lo = v;
    if (v > hi) hi = v;
  }
  if (lo === 0n && hi === 0n) return { min: 0n, max: 0n, step: 0n, ticks: [0n] };
  let step = niceStep((hi - lo + BigInt(intervals) - 1n) / BigInt(intervals));
  if (step < unit) step = unit;
  // Rounding both ends outwards can add an interval on each side: widen the step until it fits.
  while ((ceilTo(hi, step) - floorTo(lo, step)) / step > BigInt(intervals + 1)) step = nextStep(step);
  const min = floorTo(lo, step);
  const max = ceilTo(hi, step);
  const ticks: bigint[] = [];
  for (let v = min; v <= max; v += step) ticks.push(v);
  return { min, max, step, ticks };
}

/** Where `value` sits between the axis' top (0) and bottom (1). A display position — the only float here. */
export function fromTop(value: bigint, scale: Pick<ChartScale, 'min' | 'max'>): number {
  const span = scale.max - scale.min;
  if (span <= 0n) return 1;
  return Number(((scale.max - value) * 1_000_000n) / span) / 1_000_000;
}

const MINUS = String.fromCharCode(0x2212);
const NBSP = String.fromCharCode(0x00a0);

/** `n / 10^digits` with up to two decimals (trailing zeros dropped), comma as the separator. */
function decimal(n: bigint, divisor: bigint): string {
  const hundredths = (n * 100n) / divisor;
  const whole = hundredths / 100n;
  const fraction = (hundredths % 100n).toString().padStart(2, '0').replace(/0+$/, '');
  return fraction ? `${whole},${fraction}` : String(whole);
}

/**
 * An axis label without the currency: "2,5 mln", "500 ming", "1 200", "−3 mln" (whole units; the
 * chart names its currency). Ten thousand and above in thousands, a million and above in millions.
 */
export function compactAmount(t: PT, minorUnits: bigint, currency: string): string {
  const major = minorUnits / 10n ** BigInt(currencyInfo(currency).exponent);
  const size = abs(major);
  const sign = major < 0n ? MINUS : '';
  if (size >= 1_000_000_000n) return sign + t('nw.axis.billion', { n: decimal(size, 1_000_000_000n) });
  if (size >= 1_000_000n) return sign + t('nw.axis.million', { n: decimal(size, 1_000_000n) });
  if (size >= 10_000n) return sign + t('nw.axis.thousand', { n: decimal(size, 1_000n) });
  return sign + size.toString().replace(/\B(?=(\d{3})+(?!\d))/g, NBSP);
}

/**
 * Every how many bars a month is named so that names never crowd (`minWidth` px each): 1, 2, 3, 4, 6 or
 * 12 — counted back from the current month, which is always named.
 */
export function labelStep(count: number, plotWidth: number, minWidth = 30): number {
  if (count <= 0 || plotWidth <= 0) return 1;
  const needed = Math.ceil((minWidth * count) / plotWidth);
  return [1, 2, 3, 4, 6, 12].find((s) => s >= needed) ?? 12;
}

/**
 * Under each bar: its month's name (every `step`-th, counted back from the current month) and, under
 * the first named month and the first named one of every later year, the year.
 */
export function axisLabels(bars: readonly Pick<NetWorthBar, 'month'>[], step: number): { name: boolean; year: boolean }[] {
  let lastYear: number | null = null;
  return bars.map((bar, i) => {
    if ((bars.length - 1 - i) % step !== 0) return { name: false, year: false };
    const year = bar.month.year !== lastYear;
    lastYear = bar.month.year;
    return { name: true, year };
  });
}
