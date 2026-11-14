/**
 * Due dates and grouping of debts: the small part Home needs (kept apart from the debt screens'
 * model so the initial bundle stays small).
 */
import type { Debt } from '../../api/types';
import { shiftDay } from '../../lib/dates';
import { sumByCurrency } from '../../lib/money';

/** The bot reminds three days before the due date; the list marks the same window. */
export const DUE_SOON_DAYS = 3;

export type DueStatus = 'overdue' | 'soon' | null;

/** Only an open debt with something still owed can be overdue or due soon. */
export function dueStatus(debt: Pick<Debt, 'dueOn' | 'balanceMinor' | 'closed'>, todayKey: string): DueStatus {
  if (!debt.dueOn || debt.closed || debt.balanceMinor === 0) return null;
  if (debt.dueOn < todayKey) return 'overdue';
  if (debt.dueOn <= shiftDay(todayKey, DUE_SOON_DAYS)) return 'soon';
  return null;
}

// ── Grouping ───────────────────────────────────────────────────────────────

export interface DebtGroups {
  owedToUs: Debt[];
  weOwe: Debt[];
  internal: Debt[];
  /** Per currency, BigInt minor units; currencies are never added together. */
  owedToUsTotals: Map<string, bigint>;
  weOweTotals: Map<string, bigint>;
}

/** Overdue first, then due soon, then by due date (none last), then the larger balance. */
function compareDebts(todayKey: string) {
  const rank = (d: Debt) => {
    const status = dueStatus(d, todayKey);
    return status === 'overdue' ? 0 : status === 'soon' ? 1 : 2;
  };
  return (a: Debt, b: Debt) =>
    rank(a) - rank(b) ||
    (a.dueOn ?? '9999').localeCompare(b.dueOn ?? '9999') ||
    Math.abs(b.balanceMinor) - Math.abs(a.balanceMinor) ||
    a.id - b.id;
}

/** Open debts split into the three groups of the Debts screen, with per-currency totals. */
export function groupDebts(debts: readonly Debt[], todayKey: string): DebtGroups {
  const open = debts.filter((d) => !d.closed);
  const order = compareDebts(todayKey);
  const owedToUs = open.filter((d) => d.kind === 'external' && d.direction === 'lent').sort(order);
  const weOwe = open.filter((d) => d.kind === 'external' && d.direction === 'borrowed').sort(order);
  // Pairs with something owed first; settled pairs (the server returns them too) after.
  const internal = open
    .filter((d) => d.kind === 'internal')
    .sort((a, b) => Number(a.balanceMinor === 0) - Number(b.balanceMinor === 0) || Math.abs(b.balanceMinor) - Math.abs(a.balanceMinor) || a.id - b.id);
  const totals = (list: Debt[]) => sumByCurrency(list, (d) => d.currency, (d) => d.balanceMinor);
  return { owedToUs, weOwe, internal, owedToUsTotals: totals(owedToUs), weOweTotals: totals(weOwe) };
}

/** Home card: what is owed to the household and what it owes, per currency (external only). */
export function householdDebtTotals(debts: readonly Debt[]) {
  const groups = groupDebts(debts, '0000-00-00');
  const nonZero = (m: Map<string, bigint>) => new Map([...m].filter(([, v]) => v !== 0n));
  return { owedToUs: nonZero(groups.owedToUsTotals), weOwe: nonZero(groups.weOweTotals) };
}
