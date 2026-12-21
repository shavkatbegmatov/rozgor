import { Link } from 'react-router';
import { ChevronRight, PiggyBank, TrendingUp } from 'lucide-react';
import { useBudgets, useSpendingForecast } from '../../api/planning';
import type { Budget, ForecastCurrency } from '../../api/types';
import { useT } from '../../i18n/context';
import { formatMonth } from '../../lib/dateLabels';
import { monthKey, monthOf } from '../../lib/dates';
import { formatMoney, toMinor } from '../../lib/money';
import { MASKED_AMOUNT, useAmountsHidden } from '../../lib/privacy';
import { useCurrentHousehold } from '../households/current';
import { barWidth, budgetState, safeToSpendBudgets } from '../planning/budgetModel';
import { approxMinor, forecastIn, forecastVerdict, percentOf } from '../planning/forecastModel';

/**
 * Home: "Bugun yana … sarflash mumkin" for each overall monthly limit, with the month's progress and
 * where the month is heading (the forecast's line, and its projection as a pale extension of the bar).
 * Without any limit, everyone who reads the ledger gets the forecast as one row, and managers below
 * it the invitation to set a limit. Nothing extra while the forecast loads or when it fails.
 */
export function BudgetCard() {
  const { t } = useT();
  const [hidden] = useAmountsHidden();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const now = monthOf(new Date(), timezone);
  const budgets = useBudgets(household.id, monthKey(now));
  const forecast = useSpendingForecast(household.id, current.can('ledger.read'));
  if (!budgets.data) return null;
  const overall = safeToSpendBudgets(budgets.data);
  if (overall.length === 0) {
    const invite = current.can('plan.manage') && !budgets.data.some((b) => !b.archived);
    const ahead = forecast.data?.currencies ?? [];
    if (ahead.length === 0) return invite ? <SetUpLink className="mb-4 rounded-2xl bg-surface" /> : null;
    return (
      <section aria-label={t('home.forecast.label')} className="mb-4 overflow-hidden rounded-2xl bg-surface">
        <Link to="/budgets" className="flex min-h-14 items-center gap-3 px-4 py-3 hover:bg-surface-muted">
          <span className="inline-flex size-9 shrink-0 items-center justify-center rounded-full bg-accent-soft text-accent">
            <TrendingUp size={18} aria-hidden="true" />
          </span>
          <span className="flex min-w-0 flex-1 flex-col gap-0.5">
            <span className="font-medium tabular">
              {t('home.forecast.total', {
                amounts: ahead
                  .map((c) => t('home.forecast.approx', { amount: hidden ? MASKED_AMOUNT : formatMoney(approxMinor(c.projectedMinor, c.currency), c.currency) }))
                  .join(' · '),
              })}
            </span>
            <span className="text-[13px] text-ink-muted">{t('home.forecast.basis')}</span>
          </span>
          <ChevronRight size={18} className="shrink-0 text-ink-muted" aria-hidden="true" />
        </Link>
        {invite ? <SetUpLink className="border-t border-line" /> : null}
      </section>
    );
  }
  return (
    <section aria-label={t('home.safe.label')} className="mb-4 overflow-hidden rounded-2xl bg-surface">
      {overall.map((b) => (
        <SafeToSpend key={b.id} budget={b} month={formatMonth(t, now, now)} forecast={forecastIn(forecast.data, b.currency)} />
      ))}
      <Link to="/budgets" className="flex min-h-12 items-center gap-3 border-t border-line px-4 py-2.5 text-link hover:bg-surface-muted">
        <PiggyBank size={20} aria-hidden="true" />
        <span className="flex-1">{t('home.safe.open')}</span>
        <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
      </Link>
    </section>
  );
}

function SetUpLink({ className }: { className: string }) {
  const { t } = useT();
  return (
    <Link to="/budgets?new=overall" className={`flex min-h-12 items-center gap-3 px-4 py-2.5 text-link hover:bg-surface-muted ${className}`}>
      <PiggyBank size={20} aria-hidden="true" />
      <span className="flex-1">{t('home.safe.setUp')}</span>
      <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
    </Link>
  );
}

function SafeToSpend({ budget, month, forecast }: { budget: Budget; month: string; forecast: ForecastCurrency | undefined }) {
  const { t } = useT();
  const [hidden] = useAmountsHidden();
  const state = budgetState(budget);
  const safe = toMinor(budget.safeToSpendTodayMinor ?? 0) ?? 0n;
  const remaining = toMinor(budget.remainingMinor) ?? 0n;
  const money = (v: number | bigint) => (hidden ? MASKED_AMOUNT : formatMoney(v, budget.currency));
  const exceeded = state === 'over' || state === 'full';
  const filled = barWidth(budget.percent);
  // Against the limit shown here (the forecast's own budgetMinor is the same limit).
  const verdict = forecast ? forecastVerdict(forecast.projectedMinor, budget.amountMinor, budget.currency) : null;
  const projected = forecast ? percentOf(forecast.projectedMinor, budget.amountMinor) : 0;
  return (
    <div className="px-4 py-4 [&+&]:border-t [&+&]:border-line">
      {state === 'over' ? (
        <p className="text-[20px] leading-tight font-semibold text-danger tabular">{t('home.safe.over', { amount: money(-remaining) })}</p>
      ) : state === 'full' ? (
        <p className="text-[20px] leading-tight font-semibold text-warning tabular">{t('home.safe.full')}</p>
      ) : safe > 0n ? (
        <>
          <p className="text-[14px] text-ink-muted">{t('home.safe.today')}</p>
          <p className="text-[28px] leading-tight font-semibold tracking-tight tabular">{money(safe)}</p>
        </>
      ) : (
        <p className="text-[20px] leading-tight font-semibold tabular">{t('home.safe.left', { amount: money(remaining) })}</p>
      )}
      <div className="relative mt-3 h-2 w-full overflow-hidden rounded-full bg-surface-muted" aria-hidden="true">
        {projected > filled ? (
          // Where the month is heading: a pale extension of the spent part, never past the limit's end.
          <div
            data-forecast-bar={verdict?.kind === 'over' ? 'over' : 'within'}
            className={`absolute inset-y-0 left-0 rounded-full ${verdict?.kind === 'over' ? 'bg-danger/30' : state === 'ok' ? 'bg-accent/30' : 'bg-ink-muted/30'}`}
            style={{ width: `${projected}%` }}
          />
        ) : null}
        <div
          className={`relative h-full rounded-full transition-all ${state === 'over' ? 'bg-danger' : state === 'ok' ? 'bg-accent' : 'bg-warning'}`}
          style={{ width: `${filled}%` }}
        />
      </div>
      <p className="mt-1.5 text-[13px] text-ink-muted tabular">
        {t('home.safe.used', { month, spent: money(budget.spentMinor), limit: money(budget.amountMinor), percent: budget.percent })}
      </p>
      {forecast && verdict ? (
        <p className="mt-0.5 text-[13px] text-ink-muted tabular">
          {t('home.forecast.line', { amount: money(approxMinor(forecast.projectedMinor, budget.currency)) })}
          <span aria-hidden="true"> · </span>
          {/* The verdict wraps as one piece: a narrow screen never splits it inside the amount. */}
          <span className={`whitespace-nowrap ${verdict.kind === 'over' ? 'font-medium text-danger' : ''}`}>
            {verdict.kind === 'over'
              ? t('home.forecast.over', { amount: money(verdict.amountMinor) })
              : verdict.kind === 'under'
                ? t('home.forecast.under', { amount: money(verdict.amountMinor) })
                : t('home.forecast.even')}
          </span>
        </p>
      ) : null}
      {exceeded ? <p className="mt-1 text-[13px] text-ink-muted">{t('home.safe.note')}</p> : null}
    </div>
  );
}
