import type { CategoryKind, Transaction } from '../../api/types';
import { dayKey } from '../../lib/dates';
import { toMinor } from '../../lib/money';

export interface DayTotals {
  /** Per currency, BigInt minor units. Transfers, openings and adjustments are not spending. */
  expense: Map<string, bigint>;
  income: Map<string, bigint>;
}

export interface DayGroup {
  day: string;
  items: Transaction[];
  totals: DayTotals;
}

function add(map: Map<string, bigint>, currency: string, amount: number) {
  map.set(currency, (map.get(currency) ?? 0n) + (toMinor(amount) ?? 0n));
}

/**
 * Groups transactions (already sorted newest first by the server) by local day in the household
 * zone, keeping order. Day totals are summed per currency; currencies are never added together.
 * Debt movements are not spending, except `debt_charge`, which counts under its category's kind
 * (`kindOf` resolves it; without one it is left out).
 */
export function groupByDay(
  items: readonly Transaction[],
  timezone: string,
  kindOf: (categoryId: number | null) => CategoryKind | undefined = () => undefined,
): DayGroup[] {
  const groups: DayGroup[] = [];
  let current: DayGroup | null = null;
  for (const tx of items) {
    const key = dayKey(tx.occurredAt, timezone);
    if (!current || current.day !== key) {
      current = { day: key, items: [], totals: { expense: new Map(), income: new Map() } };
      groups.push(current);
    }
    current.items.push(tx);
    const kind = tx.type === 'expense' || tx.type === 'income' ? tx.type : tx.type === 'debt_charge' ? kindOf(tx.categoryId) : undefined;
    if (kind === 'expense') add(current.totals.expense, tx.currency, tx.amountMinor);
    else if (kind === 'income') add(current.totals.income, tx.currency, tx.amountMinor);
  }
  return groups;
}
