import { Link } from 'react-router';
import { ChevronRight, PiggyBank } from 'lucide-react';
import { useBudgets } from '../../api/planning';
import type { Budget } from '../../api/types';
import { useT } from '../../i18n/context';
import { formatMonth } from '../../lib/dateLabels';
import { monthKey, monthOf } from '../../lib/dates';
import { formatMoney, toMinor } from '../../lib/money';
import { useCurrentHousehold } from '../households/current';
import { barWidth, budgetState, safeToSpendBudgets } from '../planning/budgetModel';

/**
 * Home: "Bugun yana … sarflash mumkin" for each overall monthly limit, with the month's progress.
 * Without any limit, managers get one row inviting them to set one; others see nothing.
 */
export function BudgetCard() {
  const { t } = useT();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const now = monthOf(new Date(), timezone);
  const budgets = useBudgets(household.id, monthKey(now));
  if (!budgets.data) return null;
  const overall = safeToSpendBudgets(budgets.data);
  if (overall.length === 0) {
    if (!current.can('plan.manage') || budgets.data.some((b) => !b.archived)) return null;
    return (
      <Link to="/budgets?new=overall" className="mb-4 flex min-h-12 items-center gap-3 rounded-2xl bg-surface px-4 py-2.5 text-link hover:bg-surface-muted">
        <PiggyBank size={20} aria-hidden="true" />
        <span className="flex-1">{t('home.safe.setUp')}</span>
        <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
      </Link>
    );
  }
  return (
    <section aria-label={t('home.safe.label')} className="mb-4 overflow-hidden rounded-2xl bg-surface">
      {overall.map((b) => (
        <SafeToSpend key={b.id} budget={b} month={formatMonth(t, now, now)} />
      ))}
      <Link to="/budgets" className="flex min-h-12 items-center gap-3 border-t border-line px-4 py-2.5 text-link hover:bg-surface-muted">
        <PiggyBank size={20} aria-hidden="true" />
        <span className="flex-1">{t('home.safe.open')}</span>
        <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
      </Link>
    </section>
  );
}

function SafeToSpend({ budget, month }: { budget: Budget; month: string }) {
  const { t } = useT();
  const state = budgetState(budget);
  const safe = toMinor(budget.safeToSpendTodayMinor ?? 0) ?? 0n;
  const remaining = toMinor(budget.remainingMinor) ?? 0n;
  const money = (v: number | bigint) => formatMoney(v, budget.currency);
  const exceeded = state === 'over' || state === 'full';
  return (
    <div className="px-4 py-4 [&+&]:border-t [&+&]:border-line">
      {state === 'over' ? (
        <p className="text-[20px] leading-tight font-semibold text-danger tabular">{t('home.safe.over', { amount: money(-remaining) })}</p>
      ) : state === 'full' ? (
        <p className="text-[20px] leading-tight font-semibold tabular">{t('home.safe.full')}</p>
      ) : safe > 0n ? (
        <>
          <p className="text-[14px] text-ink-muted">{t('home.safe.today')}</p>
          <p className="text-[28px] leading-tight font-semibold tracking-tight tabular">{money(safe)}</p>
        </>
      ) : (
        <p className="text-[20px] leading-tight font-semibold tabular">{t('home.safe.left', { amount: money(remaining) })}</p>
      )}
      <div className="mt-3 h-2 w-full overflow-hidden rounded-full bg-surface-muted" aria-hidden="true">
        <div
          className={`h-full rounded-full ${state === 'over' ? 'bg-danger' : state === 'ok' ? 'bg-accent' : 'bg-ink-muted'}`}
          style={{ width: `${barWidth(budget.percent)}%` }}
        />
      </div>
      <p className="mt-1.5 text-[13px] text-ink-muted tabular">
        {t('home.safe.used', { month, spent: money(budget.spentMinor), limit: money(budget.amountMinor), percent: budget.percent })}
      </p>
      {exceeded ? <p className="mt-1 text-[13px] text-ink-muted">{t('home.safe.note')}</p> : null}
    </div>
  );
}
