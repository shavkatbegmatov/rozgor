import type { Budget } from '../../api/types';
import { compareMonth, shiftMonth, type YearMonth } from '../../lib/dates';
import { toMinor } from '../../lib/money';

/**
 * Where a budget stands in a month. The server computes spent, remaining and the floored percent;
 * this only names the state. Budgets inform and warn — nothing here ever blocks a transaction.
 *
 *   ok    — below the alert level
 *   alert — at or past the alert level, not over the limit (exactly at the limit is "full")
 *   over  — spent more than the limit
 */
export type BudgetState = 'ok' | 'alert' | 'full' | 'over';

export function budgetState(b: Pick<Budget, 'remainingMinor' | 'percent' | 'alertPercent'>): BudgetState {
  const remaining = toMinor(b.remainingMinor) ?? 0n;
  if (remaining < 0n) return 'over';
  if (remaining === 0n) return 'full';
  return b.percent >= b.alertPercent ? 'alert' : 'ok';
}

/** Bar fill 0–100 (an overspent budget is a full bar; its state says the rest). */
export function barWidth(percent: number): number {
  return Math.max(0, Math.min(100, Math.trunc(percent)));
}

/** Months the budgets screen can show: from 11 months back up to the current month (household zone). */
export const BUDGET_MONTHS_BACK = 11;

export function clampBudgetMonth(requested: YearMonth | null, now: YearMonth): YearMonth {
  if (!requested || compareMonth(requested, now) > 0) return now;
  const oldest = shiftMonth(now, -BUDGET_MONTHS_BACK);
  return compareMonth(requested, oldest) < 0 ? oldest : requested;
}

/** Overall monthly limits (categoryId null) that carry today's "safe to spend" figure. */
export function safeToSpendBudgets(budgets: readonly Budget[]): Budget[] {
  return budgets.filter((b) => !b.archived && b.categoryId === null && b.safeToSpendTodayMinor !== null);
}
