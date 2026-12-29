import { Link, useSearchParams } from 'react-router';
import { CalendarRange, ChevronLeft, ChevronRight } from 'lucide-react';
import type { YearCurrency, YearSummary } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import { formatDay, formatMonth, monthName } from '../../lib/dateLabels';
import { dayKey, monthOf, type YearMonth } from '../../lib/dates';
import { formatDirected, formatMoney } from '../../lib/money';
import { Avatar } from '../../ui/Avatar';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Section } from '../../ui/Section';
import { ApproxLine } from '../home/ApproxLine';
import { useCurrentHousehold } from '../households/current';
import { useLookups, type Lookups } from '../transactions/lookups';
import { useYearSummary } from './api';
import { usePt, type PT } from './i18n';
import { CategoryChip, ProgressBar } from './parts';
import {
  busiestMonth,
  categoryRows,
  changeOf,
  changeTone,
  comparedLine,
  memberRows,
  monthBars,
  orderCurrencies,
  parseYearParam,
  periodLabel,
  savingsOf,
  throughDateOf,
  yearOf,
  yearSteps,
  type Change,
  type ChangeTone,
  type Savings,
} from './yearModel';

const shortMonth = (t: PT, month: number) => t(`plan.month.${month}` as 'plan.month.1');

/**
 * «Yil yakuni»: one calendar year of the household (its time zone) — up to today for the current year —
 * against the same days of the year before (when that year was recorded: `prevRecorded`). Totals and what was saved, the twelve months, the largest
 * categories and expenses, and who spent and earned what; every block per currency (the base currency
 * first), never added across currencies. All figures are the server's (`getYearSummary`); the screen
 * only arranges them (yearModel.ts). URL: ?year=YYYY (missing or invalid — the current year).
 */
export function YearScreen() {
  const { t } = usePt();
  const { household, timezone } = useCurrentHousehold();
  const [params, setParams] = useSearchParams();
  const today = dayKey(new Date(), timezone);
  const current = yearOf(today);
  const year = parseYearParam(params.get('year'), current);
  const query = useYearSummary(household.id, year);
  const lookups = useLookups();

  const summary = query.data;
  // Another year on its way: the last one stays, dimmed, so the page neither collapses nor jumps.
  const stale = query.isPlaceholderData;
  const through = summary && !stale ? summary.throughDate : throughDateOf(year, today);
  const ongoing = through !== `${year}-12-31`;
  const { prev, next } = yearSteps(year, current);
  const go = (to: number) => setParams({ year: String(to) }, { replace: true });

  return (
    <>
      <ScreenHeader title={t('year.title')} back />

      <div className="mb-5">
        <div className="flex items-center justify-between gap-2 rounded-2xl bg-surface px-2 py-2">
          <button type="button" className={`${iconButton} disabled:opacity-30`} onClick={() => prev !== null && go(prev)} disabled={prev === null} aria-label={t('year.prev')}>
            <ChevronLeft size={22} aria-hidden="true" />
          </button>
          <div className="min-w-0 text-center" aria-live="polite">
            <h2 className="text-[22px] leading-tight font-semibold tracking-tight tabular">{year}</h2>
            <p className="text-[13px] text-ink-muted">
              {periodLabel(t, { year, throughDate: through })}
              {ongoing ? ` · ${t('year.toDate')}` : ''}
            </p>
          </div>
          <button type="button" className={`${iconButton} disabled:opacity-30`} onClick={() => next !== null && go(next)} disabled={next === null} aria-label={t('year.next')}>
            <ChevronRight size={22} aria-hidden="true" />
          </button>
        </div>
        {ongoing ? <p className="mt-2 px-4 text-[13px] text-ink-muted">{t('year.ongoing')}</p> : null}
      </div>

      {query.isError ? (
        <ErrorState error={query.error} onRetry={() => void query.refetch()} />
      ) : !summary || lookups.isPending ? (
        <LoadingState />
      ) : (
        <div aria-busy={stale} className={`transition-opacity ${stale ? 'opacity-50' : ''}`}>
          <YearBody summary={summary} lookups={lookups} />
        </div>
      )}
    </>
  );
}

function YearBody({ summary, lookups }: { summary: YearSummary; lookups: Lookups }) {
  const { t } = usePt();
  const { household, timezone } = useCurrentHousehold();
  if (summary.currencies.length === 0) return <EmptyYear t={t} />;
  const currencies = orderCurrencies(summary.currencies, household.baseCurrency);
  const multi = currencies.length > 1;
  // One currency speaks for itself; with several, every block names its own.
  const titled = (title: string, currency: string) => (multi ? `${title} · ${currency}` : title);
  const now = monthOf(new Date(), timezone);
  return (
    <>
      <p className="mb-4 text-center text-[14px] text-ink-muted tabular">{t('year.facts', { days: summary.entryDays, count: summary.transactionCount })}</p>

      {currencies.map((c) => (
        <Totals key={c.currency} currency={c} compared={summary.prevRecorded} title={titled(t('year.totals'), c.currency)} />
      ))}
      <div className="-mt-4 mb-6 flex flex-col gap-1 px-4">
        {multi ? (
          <>
            <ApproxLine amounts={new Map(currencies.map((c) => [c.currency, c.incomeMinor]))} prefix={t('year.income')} />
            <ApproxLine amounts={new Map(currencies.map((c) => [c.currency, c.expenseMinor]))} prefix={t('year.expense')} />
          </>
        ) : null}
        <p className="text-[13px] text-ink-muted">{comparedLine(t, summary)}</p>
      </div>

      {currencies.map((c) => (
        <MonthsChart key={c.currency} currency={c} summary={summary} now={now} title={titled(t('an.byMonth'), c.currency)} />
      ))}
      {currencies.map((c) =>
        c.categories.length > 0 ? <TopCategories key={c.currency} currency={c} compared={summary.prevRecorded} lookups={lookups} title={titled(t('year.categories'), c.currency)} /> : null,
      )}
      {currencies.map((c) => (c.biggest.length > 0 ? <Biggest key={c.currency} currency={c} lookups={lookups} title={titled(t('year.biggest'), c.currency)} /> : null))}
      {currencies.map((c) => (c.members.length > 0 ? <Members key={c.currency} currency={c} lookups={lookups} title={titled(t('year.members'), c.currency)} /> : null))}
    </>
  );
}

function EmptyYear({ t }: { t: PT }) {
  return (
    <Section>
      <div className="flex flex-col items-center gap-2 px-6 py-10 text-center">
        <span className="mb-1 inline-flex size-12 items-center justify-center rounded-full bg-surface-muted text-ink-muted">
          <CalendarRange size={24} aria-hidden="true" />
        </span>
        <p className="font-medium">{t('year.empty')}</p>
        <p className="max-w-xs text-[14px] text-ink-muted">{t('year.emptyHint')}</p>
      </div>
    </Section>
  );
}

// ── Totals ─────────────────────────────────────────────────────────────────

/** Income, expense (each against last year, when it was recorded) and what the year left. */
function Totals({ currency: c, compared, title }: { currency: YearCurrency; compared: boolean; title: string }) {
  const { t } = usePt();
  const savings = savingsOf(c);
  return (
    <Section title={title}>
      <div className="grid gap-4 px-4 py-4 sm:grid-cols-2">
        <Stat
          label={t('year.income')}
          value={signed(c.incomeMinor, c.currency, 'in')}
          valueClass={c.incomeMinor > 0 ? 'text-accent' : 'text-ink-muted'}
          change={compared ? changeOf(c.incomeMinor, c.prevIncomeMinor) : null}
          metric="income"
        />
        <Stat
          label={t('year.expense')}
          value={signed(c.expenseMinor, c.currency, 'out')}
          valueClass={c.expenseMinor > 0 ? '' : 'text-ink-muted'}
          change={compared ? changeOf(c.expenseMinor, c.prevExpenseMinor) : null}
          metric="expense"
        />
      </div>
      {savings.kind === 'none' ? null : (
        <div className="border-t border-line px-4 py-4">
          <Saved savings={savings} currency={c.currency} />
        </div>
      )}
    </Section>
  );
}

/** A total with its direction sign; a zero carries none ("0 $", not "+0 $"). */
function signed(value: number, currency: string, direction: 'in' | 'out'): string {
  return value === 0 ? formatMoney(0, currency) : formatDirected(value, currency, direction);
}

function Stat({ label, value, valueClass = '', change, metric }: { label: string; value: string; valueClass?: string; change: Change | null; metric: 'expense' | 'income' }) {
  return (
    <div className="min-w-0">
      <p className="text-[13px] text-ink-muted">{label}</p>
      <p className={`mt-0.5 text-[24px] leading-tight font-semibold tracking-tight [overflow-wrap:anywhere] tabular ${valueClass}`}>{value}</p>
      {change ? <ChangeChip change={change} metric={metric} /> : null}
    </div>
  );
}

const CHIP_TONE: Record<ChangeTone, string> = {
  good: 'bg-kind-income-soft text-positive',
  warn: 'bg-warning-soft text-warning',
  neutral: 'bg-surface-muted text-ink-muted',
};

/** "▲ 12%" with its meaning spelled out for screen readers; the colour is never the only cue. */
function ChangeChip({ change, metric }: { change: Change; metric: 'expense' | 'income' }) {
  const { t } = usePt();
  const shown =
    change.kind === 'up'
      ? [t('year.change.up', { percent: change.percent }), t('year.change.upLabel', { percent: change.percent })]
      : change.kind === 'down'
        ? [t('year.change.down', { percent: change.percent }), t('year.change.downLabel', { percent: change.percent })]
        : [t(change.kind === 'same' ? 'year.change.same' : 'year.change.none'), null];
  const [visible, spoken] = shown;
  return (
    <span className={`mt-1.5 inline-flex items-center rounded-full px-2 py-0.5 text-[12px] font-medium tabular ${CHIP_TONE[changeTone(change, metric)]}`}>
      {spoken ? (
        <>
          <span aria-hidden="true">{visible}</span>
          <span className="sr-only">{spoken}</span>
        </>
      ) : (
        visible
      )}
    </span>
  );
}

function Saved({ savings, currency }: { savings: Savings; currency: string }) {
  const { t } = usePt();
  if (savings.kind === 'saved') {
    return (
      <>
        <p className="text-[13px] text-ink-muted">{t('year.saved')}</p>
        <p className="mt-0.5 text-[28px] leading-tight font-semibold tracking-tight [overflow-wrap:anywhere] text-accent tabular">{formatMoney(savings.amount, currency)}</p>
        {savings.percent !== null ? (
          <div className="mt-2 flex items-center gap-3">
            <ProgressBar width={savings.percent} tone="ok" thick />
            <span className="shrink-0 text-[13px] text-ink-muted tabular">
              {savings.percent === 0 ? t('year.savedSmall') : t('year.savedShare', { percent: savings.percent })}
            </span>
          </div>
        ) : null}
      </>
    );
  }
  return (
    <>
      <p className="text-[13px] text-ink-muted">{t('year.result')}</p>
      <p className={`mt-0.5 text-[18px] leading-snug font-semibold tabular ${savings.kind === 'overspent' ? 'text-warning' : ''}`}>
        {savings.kind === 'overspent' ? t('year.overspent', { amount: formatMoney(savings.amount, currency) }) : t('year.even')}
      </p>
    </>
  );
}

// ── Months ─────────────────────────────────────────────────────────────────

/**
 * Twelve months as CSS bars (expense and income side by side, scaled to the year's largest). The month
 * spent most is marked and named; months still ahead are dimmed; a month Analytics can show opens there.
 */
function MonthsChart({ currency: c, summary, now, title }: { currency: YearCurrency; summary: YearSummary; now: YearMonth; title: string }) {
  const { t } = usePt();
  const bars = monthBars(c, summary, now);
  const busiest = busiestMonth(bars);
  const money = (v: bigint) => formatMoney(v, c.currency);
  return (
    <Section title={title} footer={bars.some((b) => b.linkable) ? t('year.monthHint') : undefined}>
      <div className="px-3 pt-3 pb-2">
        {busiest ? (
          <p className="mb-3 flex items-start gap-2 px-1 text-[14px]">
            <span className="mt-1.5 inline-block size-2.5 shrink-0 rounded-sm bg-warning" aria-hidden="true" />
            <span className="tabular">{t('year.busiest', { month: monthName(t, busiest.month.month), amount: money(busiest.expense) })}</span>
          </p>
        ) : null}
        <ol className="flex h-36 items-end gap-1" aria-label={title}>
          {bars.map((bar) => {
            const marked = bar.key === busiest?.key;
            const month = formatMonth(t, bar.month, now);
            const label = bar.future
              ? t('year.monthFuture', { month })
              : t('an.monthBar', { month, expense: money(bar.expense), income: money(bar.income) });
            const look = `flex h-full w-full flex-col items-center justify-end gap-1 rounded-lg pt-1 ${bar.future ? 'opacity-40' : ''} ${marked ? 'bg-surface-muted' : ''}`;
            const body = (
              <>
                <span className="flex h-full w-full items-end justify-center gap-0.5 px-0.5" aria-hidden="true">
                  <span className={`w-1/2 max-w-3 rounded-t ${marked ? 'bg-warning' : 'bg-ink-muted'}`} style={{ height: `${bar.expenseHeight}%` }} />
                  <span className="w-1/2 max-w-3 rounded-t bg-accent" style={{ height: `${bar.incomeHeight}%` }} />
                </span>
                <span className={`text-[11px] ${marked ? 'font-semibold text-ink' : 'text-ink-muted'}`} aria-hidden="true">
                  {shortMonth(t, bar.month.month)}
                </span>
              </>
            );
            return (
              <li key={bar.key} className="flex h-full min-w-0 flex-1">
                {bar.linkable ? (
                  <Link to={`/analytics?month=${bar.key}`} aria-label={label} className={`${look} hover:bg-surface-muted`}>
                    {body}
                  </Link>
                ) : (
                  <span role="img" aria-label={label} className={look}>
                    {body}
                  </span>
                )}
              </li>
            );
          })}
        </ol>
        <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 px-1 text-[12px] text-ink-muted" aria-hidden="true">
          <span className="inline-flex items-center gap-1.5">
            <span className="inline-block size-2.5 rounded-sm bg-ink-muted" />
            {t('an.legend.expense')}
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="inline-block size-2.5 rounded-sm bg-accent" />
            {t('an.legend.income')}
          </span>
        </div>
      </div>
    </Section>
  );
}

// ── Categories, expenses, members ──────────────────────────────────────────

function TopCategories({ currency: c, compared, lookups, title }: { currency: YearCurrency; compared: boolean; lookups: Lookups; title: string }) {
  const { t } = usePt();
  return (
    <Section title={title} footer={t('year.categoriesHint')}>
      <ol>
        {categoryRows(c, compared).map((row) => {
          const category = lookups.category(row.categoryId);
          return (
            <li key={row.categoryId} className="flex min-h-14 items-center gap-3 border-line px-4 py-2.5 [&+&]:border-t">
              <CategoryChip icon={category?.icon} />
              <span className="flex min-w-0 flex-1 flex-col gap-1.5">
                <span className="flex items-baseline gap-2">
                  <span className="min-w-0 flex-1 truncate">{category?.name ?? '…'}</span>
                  <span className="font-medium tabular whitespace-nowrap">{formatDirected(row.amount, c.currency, 'out')}</span>
                </span>
                <span className="flex items-center gap-2">
                  <ProgressBar width={row.width} tone="warn" />
                  <span className="w-10 shrink-0 text-right text-[13px] text-ink-muted tabular">
                    {row.percent === 0 ? t('an.shareSmall') : t('an.share', { percent: row.percent })}
                  </span>
                </span>
                <span className="flex flex-wrap items-center gap-x-2 text-[12px] text-ink-muted tabular">
                  <span>{t('an.count', { count: row.count })}</span>
                  {row.change ? (
                    <>
                      <span aria-hidden="true">·</span>
                      <CategoryChange change={row.change} />
                    </>
                  ) : null}
                </span>
              </span>
            </li>
          );
        })}
      </ol>
    </Section>
  );
}

const TEXT_TONE: Record<ChangeTone, string> = { good: 'text-positive', warn: 'text-warning', neutral: 'text-ink-muted' };

/** "+15%", "−8%", "yangi" next to a category, against the same days of last year. */
function CategoryChange({ change }: { change: Change }) {
  const { t } = usePt();
  const [visible, spoken] =
    change.kind === 'up'
      ? [t('year.cat.up', { percent: change.percent }), t('year.change.upLabel', { percent: change.percent })]
      : change.kind === 'down'
        ? [t('year.cat.down', { percent: change.percent }), t('year.change.downLabel', { percent: change.percent })]
        : change.kind === 'new'
          ? [t('year.cat.new'), t('year.cat.newLabel')]
          : [t('year.change.same'), null];
  return (
    <span className={`font-medium ${TEXT_TONE[changeTone(change, 'expense')]}`}>
      {spoken ? (
        <>
          <span aria-hidden="true">{visible}</span>
          <span className="sr-only">{spoken}</span>
        </>
      ) : (
        visible
      )}
    </span>
  );
}

/** The year's largest expenses: what (the note, or the category), when and who; each opens its transaction. */
function Biggest({ currency: c, lookups, title }: { currency: YearCurrency; lookups: Lookups; title: string }) {
  const { t } = usePt();
  const { timezone } = useCurrentHousehold();
  return (
    <Section title={title}>
      <ol>
        {c.biggest.map((x) => {
          const category = lookups.category(x.categoryId);
          const categoryName = category?.name ?? '…';
          const note = x.note?.trim() || null;
          const day = dayKey(x.occurredAt, timezone);
          // The year is on the switcher: the date goes without it.
          const meta = [note ? categoryName : null, formatDay(t, day, day), lookups.member(x.memberId)?.displayName ?? '…'].filter(Boolean).join(' · ');
          return (
            <li key={x.transactionId} className="border-line [&+&]:border-t">
              <Link to={`/tx/${x.transactionId}`} className="flex min-h-14 items-center gap-3 px-4 py-2.5 hover:bg-surface-muted focus-visible:-outline-offset-2">
                <CategoryChip icon={category?.icon} />
                <span className="flex min-w-0 flex-1 flex-col">
                  <span className="truncate">{note ?? categoryName}</span>
                  <span className="truncate text-[13px] text-ink-muted">{meta}</span>
                </span>
                <span className="shrink-0 font-medium tabular whitespace-nowrap">{formatDirected(x.amountMinor, c.currency, 'out')}</span>
                <ChevronRight size={18} className="shrink-0 text-ink-muted" aria-hidden="true" />
              </Link>
            </li>
          );
        })}
      </ol>
    </Section>
  );
}

/** Who spent and earned what; the bar is the member's share of the household's expense. */
function Members({ currency: c, lookups, title }: { currency: YearCurrency; lookups: Lookups; title: string }) {
  const { t } = usePt();
  return (
    <Section title={title}>
      <ul>
        {memberRows(c).map((m) => {
          const member = lookups.member(m.memberId);
          const name = member?.displayName ?? '…';
          return (
            <li key={m.memberId} className="flex min-h-14 items-center gap-3 border-line px-4 py-2.5 [&+&]:border-t">
              <Avatar name={name} photoUrl={member?.photoUrl} size={36} />
              <span className="flex min-w-0 flex-1 flex-col gap-1.5">
                <span className="flex items-baseline gap-2">
                  <span className="min-w-0 flex-1 truncate">{name}</span>
                  {m.expense > 0n ? <span className="font-medium tabular whitespace-nowrap">{formatDirected(m.expense, c.currency, 'out')}</span> : null}
                </span>
                {m.expense > 0n ? (
                  <span className="flex items-center gap-2">
                    <ProgressBar width={m.share} tone="warn" />
                    <span className="w-10 shrink-0 text-right text-[13px] text-ink-muted tabular">
                      {m.share === 0 ? t('an.shareSmall') : t('an.share', { percent: m.share })}
                    </span>
                  </span>
                ) : null}
                {m.income > 0n ? (
                  <span className="text-[13px] text-ink-muted tabular">{t('year.member.income', { amount: formatDirected(m.income, c.currency, 'in') })}</span>
                ) : null}
              </span>
            </li>
          );
        })}
      </ul>
    </Section>
  );
}
