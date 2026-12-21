import type { UpcomingCurrency, UpcomingPayment } from '../../api/types';
import { formatDay, weekdayName } from '../../lib/dateLabels';
import { shiftDay } from '../../lib/dates';
import { formatDirected, formatMoney, toMinor } from '../../lib/money';
import { daysBetween } from '../utilities/due';
import type { PT } from './i18n';
import { rowTotalMinor } from './upcomingRow';

/**
 * «Yaqin toʻlovlar» (`listUpcomingPayments`): everything the screen does beyond showing the server's
 * rows — the window chosen in the URL, the day sections, the per-currency summary and what each row
 * says. Pure and React-free; money is BigInt minor units. Which rows exist, their amounts and the
 * totals are the server's: nothing here adds a row or recomputes a sum the server gave.
 */

// ── The window (URL) ───────────────────────────────────────────────────────

/** The windows the screen offers (the contract allows 1–62 days). */
export const UPCOMING_WINDOWS = [7, 30, 60] as const;
export type UpcomingWindow = (typeof UPCOMING_WINDOWS)[number];
export const DEFAULT_UPCOMING_WINDOW: UpcomingWindow = 30;

/** `?days=` → one of the offered windows; anything else is the default. */
export function parseDaysParam(param: string | null): UpcomingWindow {
  return UPCOMING_WINDOWS.find((w) => String(w) === param) ?? DEFAULT_UPCOMING_WINDOW;
}

// ── Sections ───────────────────────────────────────────────────────────────

export type UpcomingSectionKind = 'overdue' | 'today' | 'tomorrow' | 'day';

export interface UpcomingSection {
  /** `overdue`, or the day (YYYY-MM-DD) of the others. */
  key: string;
  kind: UpcomingSectionKind;
  /** The day of a dated section; null for the overdue one (its rows have their own dates). */
  day: string | null;
  items: UpcomingPayment[];
}

/**
 * The rows in sections: «Muddati oʻtgan» (every overdue row), «Bugun», «Ertaga», then one per later
 * day. "Today" is the server's (`today` of the answer, the household's zone), never the device's — the
 * rows were computed against it. The server's order (date, kind, id, round) is kept within a section.
 */
export function sectionsOf(items: readonly UpcomingPayment[], today: string): UpcomingSection[] {
  const tomorrow = shiftDay(today, 1);
  const byKey = new Map<string, UpcomingSection>();
  for (const item of items) {
    const kind: UpcomingSectionKind = item.overdue ? 'overdue' : item.dueOn === today ? 'today' : item.dueOn === tomorrow ? 'tomorrow' : 'day';
    const key = kind === 'overdue' ? 'overdue' : item.dueOn;
    let section = byKey.get(key);
    if (!section) byKey.set(key, (section = { key, kind, day: kind === 'overdue' ? null : item.dueOn, items: [] }));
    section.items.push(item);
  }
  // Overdue first (whatever the input's order), then the days in date order.
  return [...byKey.values()].sort((a, b) => (a.day === null ? -1 : b.day === null ? 1 : a.day < b.day ? -1 : a.day > b.day ? 1 : 0));
}

/** A section's heading: «Muddati oʻtgan», «Bugun», «Ertaga», or "24-dekabr, payshanba". */
export function sectionTitle(t: PT, section: UpcomingSection, today: string): string {
  switch (section.kind) {
    case 'overdue':
      return t('up.section.overdue');
    case 'today':
      return t('date.today');
    case 'tomorrow':
      return t('due.tomorrow');
    case 'day':
      return t('up.section.day', { date: formatDay(t, section.day!, today), weekday: weekdayName(t, section.day!) });
  }
}

// ── Summary ────────────────────────────────────────────────────────────────

export type UpcomingFlow = 'out' | 'in' | 'transfer';

export interface CurrencySummary {
  currency: string;
  /** Only the directions with a known amount, in this order: out, in, transfer. */
  lines: { flow: UpcomingFlow; minor: bigint }[];
  /** Rows of this currency without a known amount (not in the lines). */
  unknownCount: number;
}

/** The server's per-currency totals (soʻm first), each direction only when it is not zero. */
export function summaryOf(currencies: readonly UpcomingCurrency[]): CurrencySummary[] {
  return currencies.map((c) => ({
    currency: c.currency,
    lines: (
      [
        ['out', c.outMinor],
        ['in', c.inMinor],
        ['transfer', c.transferMinor],
      ] as const
    )
      .map(([flow, v]) => ({ flow, minor: toMinor(v) ?? 0n }))
      .filter((l) => l.minor !== 0n),
    unknownCount: c.unknownCount,
  }));
}

/** "≈ 3 450 000 soʻm" for what goes out, "≈ +1 500 000 soʻm" for what comes in, pocket money exact. */
export function summaryAmount(line: CurrencySummary['lines'][number], currency: string): string {
  if (line.flow === 'transfer') return formatMoney(line.minor, currency);
  return `≈ ${line.flow === 'in' ? formatDirected(line.minor, currency, 'in') : formatMoney(line.minor, currency)}`;
}

// ── A row ──────────────────────────────────────────────────────────────────

/** «Muntazam toʻlov», «Qarzni toʻlash», «Gap: bizning navbat» … — the kind, from the side the money moves. */
export function kindLabel(t: PT, item: Pick<UpcomingPayment, 'kind' | 'direction'>): string {
  const inward = item.direction === 'in';
  switch (item.kind) {
    case 'recurring':
      return t(inward ? 'up.kind.recurringIn' : 'up.kind.recurringOut');
    case 'utility':
      return t('up.kind.utility');
    case 'debt':
      return t(inward ? 'up.kind.debtIn' : 'up.kind.debtOut');
    case 'pocket':
      return t('up.kind.pocket');
    case 'gap':
      return t(inward ? 'up.kind.gapIn' : 'up.kind.gapOut');
  }
}

/**
 * The line under the title: the kind, then what the server says about it (the property, the debt's
 * name, the gap round's recipient), the gap's round, and how many dues an overdue row stands for.
 */
export function rowDetail(t: PT, item: UpcomingPayment): string {
  return [
    kindLabel(t, item),
    item.detail,
    item.kind === 'gap' && item.round !== null ? t('up.round', { round: item.round }) : null,
    item.count > 1 ? t('up.count', { count: item.count }) : null,
  ]
    .filter((part): part is string => !!part)
    .join(' · ');
}

/** For an overdue row: "18-dekabr · 3 kun oʻtdi" (its oldest due date, against the server's today). */
export function overdueLine(t: PT, item: Pick<UpcomingPayment, 'dueOn'>, today: string): string {
  return `${formatDay(t, item.dueOn, today)} · ${t('up.daysAgo', { days: daysBetween(item.dueOn, today) })}`;
}

/**
 * The row's amount: what it comes to (one due × the dues it stands for); incoming money with a plus,
 * outgoing and pocket money plain. Null: unknown (the screen says so in words).
 */
export function rowAmount(item: UpcomingPayment): string | null {
  const total = rowTotalMinor(item);
  if (total === null) return null;
  return item.direction === 'in' ? formatDirected(total, item.currency, 'in') : formatMoney(total, item.currency);
}

/** "3 × 50 000 soʻm" under the amount of a row that stands for several dues; null for one. */
export function rowEach(t: PT, item: UpcomingPayment): string | null {
  return item.count > 1 && item.amountMinor !== null ? t('up.each', { count: item.count, amount: formatMoney(item.amountMinor, item.currency) }) : null;
}
