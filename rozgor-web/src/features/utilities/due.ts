/**
 * "When is it due?" for utility services and recurring rules — shared by Home ("Yaqin toʻlovlar")
 * and the utilities screens. Kept small and free of UI: it ships in the initial bundle.
 *
 * All dates are day keys (YYYY-MM-DD) in the household's zone; `today` comes from
 * dayKey(new Date(), timezone), so "overdue" flips at local midnight, not at UTC midnight.
 */
import type { Property, RecurringRule, UtilityService } from '../../api/types';
import { parseDayKey } from '../../lib/dates';

const pad = (n: number) => String(n).padStart(2, '0');

/** Whole days from `from` to `to` (negative when `to` is earlier). */
export function daysBetween(from: string, to: string): number {
  const a = parseDayKey(from);
  const b = parseDayKey(to);
  if (!a || !b) return 0;
  return Math.round((Date.UTC(b.year, b.month - 1, b.day) - Date.UTC(a.year, a.month - 1, a.day)) / 864e5);
}

/** The day key of `day` in the month of `key`, shifted by `monthDelta` months (days are 1–28). */
export function dayInMonth(key: string, day: number, monthDelta = 0): string {
  const p = parseDayKey(key) ?? { year: 1970, month: 1, day: 1 };
  const index = p.year * 12 + (p.month - 1) + monthDelta;
  return `${String(Math.floor(index / 12)).padStart(4, '0')}-${pad((index % 12) + 1)}-${pad(day)}`;
}

/** How close a due date must be to count as "soon" (days). */
export const SOON_DAYS = 3;

export type PayState = 'paid' | 'overdue' | 'today' | 'soon' | 'upcoming' | 'none';

/**
 * A service's payment this month: paid (something is linked this month, or another household of a
 * family circle paid it and we confirmed), or by its billing day — overdue once the day has passed,
 * due today, soon within SOON_DAYS, otherwise upcoming. Without a billing day nothing is due ('none'
 * — e.g. a prepaid meter topped up when needed).
 */
export function servicePayState(service: Pick<UtilityService, 'billingDay' | 'status'>, today: string): { state: PayState; dueOn: string | null; days: number | null } {
  if (service.status.paidThisMonthMinor > 0 || service.status.sharedPaidThisMonthMinor > 0) {
    const dueOn = service.billingDay ? dayInMonth(today, service.billingDay, 1) : null;
    return { state: 'paid', dueOn, days: dueOn ? daysBetween(today, dueOn) : null };
  }
  if (!service.billingDay) return { state: 'none', dueOn: null, days: null };
  const dueOn = dayInMonth(today, service.billingDay);
  const days = daysBetween(today, dueOn);
  return { state: dueState(days), dueOn, days };
}

export function dueState(days: number): 'overdue' | 'today' | 'soon' | 'upcoming' {
  return days < 0 ? 'overdue' : days === 0 ? 'today' : days <= SOON_DAYS ? 'soon' : 'upcoming';
}

export type RuleDueState = 'overdue' | 'today' | 'soon' | 'upcoming' | 'paused';

/**
 * A rule's next due date against today. "Soon" is the rule's own reminder window (at least
 * SOON_DAYS), so what the bot reminds about also stands out here.
 */
export function ruleDue(rule: Pick<RecurringRule, 'nextDueOn' | 'paused' | 'remindDaysBefore'>, today: string): { state: RuleDueState; days: number } {
  const days = daysBetween(today, rule.nextDueOn);
  if (rule.paused) return { state: 'paused', days };
  if (days < 0) return { state: 'overdue', days };
  if (days === 0) return { state: 'today', days };
  return { state: days <= Math.max(rule.remindDaysBefore, SOON_DAYS) ? 'soon' : 'upcoming', days };
}

/** Active rules ordered by next due date (then title); paused ones after them. Archived are left out. */
export function sortRules(rules: readonly RecurringRule[]): RecurringRule[] {
  return rules
    .filter((r) => !r.archived)
    .sort((a, b) => Number(a.paused) - Number(b.paused) || (a.nextDueOn < b.nextDueOn ? -1 : a.nextDueOn > b.nextDueOn ? 1 : 0) || a.title.localeCompare(b.title) || a.id - b.id);
}

export interface DueItem {
  key: string;
  kind: 'service' | 'rule';
  id: number;
  title: string;
  /** Property name for a service. */
  subtitle: string | null;
  dueOn: string;
  days: number;
  /** Fixed amount (rule) or the expected cost of the last period (service, an estimate). */
  amountMinor: number | null;
  estimate: boolean;
  currency: string;
  income: boolean;
}

/** Services whose property is active, themselves not archived. */
export function activeServices(services: readonly UtilityService[], properties: readonly Property[]): UtilityService[] {
  const live = new Set(properties.filter((p) => !p.archived).map((p) => p.id));
  return services.filter((s) => !s.archived && live.has(s.propertyId));
}

/**
 * The next few things to pay (or receive) across services and rules: everything overdue, and what is
 * due within `horizonDays`, nearest first. Paid services and paused rules are left out.
 */
export function upcomingDue(
  services: readonly UtilityService[],
  properties: readonly Property[],
  rules: readonly RecurringRule[],
  today: string,
  { horizonDays = 14, max = 4 }: { horizonDays?: number; max?: number } = {},
): DueItem[] {
  const items: DueItem[] = [];
  const propertyName = new Map(properties.map((p) => [p.id, p.name]));
  // A rule tied to a service stands for that service's payment: list it once (as the rule).
  const coveredByRule = new Set(rules.filter((r) => !r.archived && !r.paused && r.utilityServiceId !== null).map((r) => r.utilityServiceId));
  for (const s of activeServices(services, properties)) {
    if (coveredByRule.has(s.id)) continue;
    const pay = servicePayState(s, today);
    if (pay.state === 'paid' || pay.state === 'none' || pay.dueOn === null || pay.days === null) continue;
    items.push({
      key: `s${s.id}`,
      kind: 'service',
      id: s.id,
      title: s.name,
      subtitle: propertyName.get(s.propertyId) ?? null,
      dueOn: pay.dueOn,
      days: pay.days,
      amountMinor: s.status.expectedCostMinor,
      estimate: true,
      currency: s.currency,
      income: false,
    });
  }
  for (const r of rules) {
    if (r.archived || r.paused) continue;
    items.push({
      key: `r${r.id}`,
      kind: 'rule',
      id: r.id,
      title: r.title,
      subtitle: null,
      dueOn: r.nextDueOn,
      days: daysBetween(today, r.nextDueOn),
      amountMinor: r.amountMinor,
      estimate: false,
      currency: r.currency,
      income: r.kind === 'income',
    });
  }
  return items
    .filter((i) => i.days <= horizonDays)
    .sort((a, b) => a.days - b.days || a.title.localeCompare(b.title))
    .slice(0, max);
}
