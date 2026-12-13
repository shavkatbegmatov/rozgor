import type { ForecastCurrency } from '../../api/types';
import { toMinor } from '../../lib/money';

/**
 * The Budgets screen's breakdown of «Oy oxiri prognozi» (lazy chunk; Home needs only
 * forecastModel.ts). Pure: the bar's proportions, the known payments as rows, the basis notes.
 */

const nonNegative = (v: number | bigint) => {
  const m = toMinor(v) ?? 0n;
  return m > 0n ? m : 0n;
};

/**
 * The month as one bar: what was spent, the pace for the days left and the known payments, end to
 * end, and where the general limit falls. Positions are percentages (two decimals) of the longer of
 * the projection and the limit, so a projection past the limit runs past the limit's tick.
 */
export interface ForecastBar {
  spent: number;
  pace: number;
  upcoming: number;
  /** The general limit's tick; null without one. */
  limit: number | null;
}

export function forecastBar(c: Pick<ForecastCurrency, 'spentMinor' | 'paceMinor' | 'upcomingMinor' | 'budgetMinor'>): ForecastBar {
  const spent = nonNegative(c.spentMinor);
  const pace = nonNegative(c.paceMinor);
  const upcoming = nonNegative(c.upcomingMinor);
  const limit = c.budgetMinor === null ? null : nonNegative(c.budgetMinor);
  const total = spent + pace + upcoming;
  const scale = limit !== null && limit > total ? limit : total;
  // Edges in hundredths of a percent, floored: the three widths always add up to the projection's edge.
  const edge = (v: bigint) => (scale === 0n ? 0n : (v * 10_000n) / scale);
  const [a, b, c3] = [edge(spent), edge(spent + pace), edge(total)];
  const pct = (v: bigint) => Number(v) / 100;
  return { spent: pct(a), pace: pct(b - a), upcoming: pct(c3 - b), limit: limit === null ? null : pct(edge(limit)) };
}

/** One known payment still due this month, as listed. */
export interface PaymentRow {
  key: string;
  kind: 'recurring' | 'utility';
  title: string;
  dueOn: string;
  /** null: the amount is not known (not in the forecast). */
  amountMinor: bigint | null;
  /** Its date has passed and it is not paid yet. */
  overdue: boolean;
  isToday: boolean;
  /** Where it is managed: the recurring payments list, or the utility service. */
  to: string;
}

export function paymentRows(c: Pick<ForecastCurrency, 'upcoming' | 'upcomingCount'>, today: string): { rows: PaymentRow[]; more: number } {
  const rows = c.upcoming.map(
    (p): PaymentRow => ({
      // A weekly rule can be due more than once in a month.
      key: `${p.kind}:${p.id}:${p.dueOn}`,
      kind: p.kind,
      title: p.title,
      dueOn: p.dueOn,
      amountMinor: p.amountMinor === null ? null : (toMinor(p.amountMinor) ?? 0n),
      overdue: p.dueOn < today,
      isToday: p.dueOn === today,
      to: p.kind === 'recurring' ? '/recurring' : `/utilities/services/${p.id}`,
    }),
  );
  return { rows, more: Math.max(0, c.upcomingCount - rows.length) };
}

/**
 * Which basis notes the screen needs: one when every currency's pace has the same basis, else one
 * per currency (named).
 */
export function basisNotes(currencies: readonly Pick<ForecastCurrency, 'currency' | 'basis'>[]): { currency: string | null; basis: ForecastCurrency['basis'] }[] {
  const bases = new Set(currencies.map((c) => c.basis));
  if (bases.size <= 1) return currencies.length === 0 ? [] : [{ currency: null, basis: currencies[0]!.basis }];
  return currencies.map((c) => ({ currency: c.currency, basis: c.basis }));
}
