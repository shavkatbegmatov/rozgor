import { useMemo } from 'react';
import { Link, useSearchParams } from 'react-router';
import { ChevronRight, Download, RotateCw, Scale, Sparkles } from 'lucide-react';
import type { AccountType, BreakdownBy } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { formatDay, formatMonth, monthName } from '../../lib/dateLabels';
import { dayKey, monthBounds, monthKey, monthOf, parseMonthKey, type YearMonth } from '../../lib/dates';
import { formatDirected, formatMoney, roundToWhole } from '../../lib/money';
import { Button } from '../../ui/Button';
import { Segmented } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { ACCOUNT_TYPE_LABEL } from '../accounts/grouping';
import { ApproxLine } from '../home/ApproxLine';
import { useCurrentHousehold } from '../households/current';
import { useLookups, type Lookups } from '../transactions/lookups';
import { useBreakdown, useMonthlyAnalytics, useUnusualSpending } from './api';
import {
  analyticsView,
  WINDOWS,
  calendarMonths,
  categoryShares,
  isMonthInRange,
  monthRange,
  monthTotals,
  monthlySeries,
  plainShares,
  unusualBasis,
  unusualBlocks,
  type CalendarMonth,
  type MonthSeries,
  type ShareBlock,
  type UnusualBasis,
  type UnusualBlock,
} from './analyticsModel';
import { usePt, type PT } from './i18n';
import { CategoryChip, ProgressBar } from './parts';
import { yearCardYear } from './yearWindow';

const shortMonth = (t: PT, month: number) => t(`plan.month.${month}` as 'plan.month.1');

const CUTS: readonly BreakdownBy[] = ['category', 'member', 'accountType', 'day'];
const CUT_KEY = { category: 'an.cut.category', member: 'an.cut.member', accountType: 'an.cut.accountType', day: 'an.cut.day' } as const;

/**
 * Analytics: expense and income per month (6 or 12 months, CSS bars), then one month in detail —
 * totals, the categories spent more than usual, and a cut by category, member, account type or day.
 * Everything per currency; numbers open the matching History where such a filter exists (category,
 * member, day). URL: ?range=6|12|24&month=YYYY-MM&by=… (24 only when a requested month needs it)
 * A row at the top opens «Yil yakuni» (YearScreen) — the current year, or the one just finished in January.
 */
export function AnalyticsScreen() {
  const { t } = usePt();
  const { household, timezone } = useCurrentHousehold();
  const [params, setParams] = useSearchParams();
  const now = monthOf(new Date(), timezone);
  // A month asked for from elsewhere (e.g. an old summary month) widens the window instead of being dropped.
  const { range, month, tooOld } = analyticsView(now, params.get('range'), parseMonthKey(params.get('month')));
  const months = useMemo(() => monthRange(now, range), [now.year, now.month, range]); // eslint-disable-line react-hooks/exhaustive-deps
  const rawBy = params.get('by');
  const by: BreakdownBy = (CUTS as readonly string[]).includes(rawBy ?? '') ? (rawBy as BreakdownBy) : 'category';
  const monthly = useMonthlyAnalytics(household.id, monthKey(months[0]!), monthKey(now));
  const series = useMemo(() => monthlySeries(monthly.data ?? [], months), [monthly.data, months]);

  const update = (patch: Record<string, string | null>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(patch)) {
      if (v === null) next.delete(k);
      else next.set(k, v);
    }
    setParams(next, { replace: true });
  };
  // A narrower window that no longer holds the selected month falls back to the current month.
  const pickRange = (v: string) => update({ range: v, ...(isMonthInRange(month, monthRange(now, Number(v))) ? {} : { month: null }) });
  const rangeOptions = WINDOWS.filter((w) => w !== 24 || range === 24).map((w) => ({ value: String(w), label: t(`an.range.${w}`) }));

  const totals = monthTotals(series, monthKey(month));
  // In January the year worth looking back on is the one just finished.
  const summaryYear = yearCardYear(dayKey(new Date(), timezone)) ?? now.year;

  return (
    <>
      <ScreenHeader title={t('an.title')} back />

      <div className="mb-4 overflow-hidden rounded-2xl bg-surface">
        <Link to={`/analytics/year?year=${summaryYear}`} className="flex min-h-14 items-center gap-3 px-4 py-2.5 hover:bg-surface-muted">
          <span className="inline-flex size-9 shrink-0 items-center justify-center rounded-full bg-accent-soft text-accent">
            <Sparkles size={18} aria-hidden="true" />
          </span>
          <span className="flex min-w-0 flex-1 flex-col">
            <span className="font-medium">{t('year.open', { year: summaryYear })}</span>
            <span className="truncate text-[13px] text-ink-muted">{t('year.openHint')}</span>
          </span>
          <ChevronRight size={18} className="shrink-0 text-ink-muted" aria-hidden="true" />
        </Link>
        <Link to="/analytics/net-worth" className="flex min-h-14 items-center gap-3 border-t border-line px-4 py-2.5 hover:bg-surface-muted">
          <span className="inline-flex size-9 shrink-0 items-center justify-center rounded-full bg-accent-soft text-accent">
            <Scale size={18} aria-hidden="true" />
          </span>
          <span className="flex min-w-0 flex-1 flex-col">
            <span className="font-medium">{t('nw.open')}</span>
            <span className="truncate text-[13px] text-ink-muted">{t('nw.openHint')}</span>
          </span>
          <ChevronRight size={18} className="shrink-0 text-ink-muted" aria-hidden="true" />
        </Link>
      </div>

      <Segmented
        label={t('an.range')}
        value={String(range)}
        onChange={pickRange}
        options={rangeOptions}
      />

      {tooOld ? (
        <p role="status" className="mt-3 rounded-xl bg-surface-muted px-4 py-3 text-[14px] text-ink-muted">
          {t('an.tooOld', { month: formatMonth(t, tooOld, now) })}
        </p>
      ) : null}

      <div className="mt-4">
        {monthly.isPending ? <LoadingState /> : null}
        {monthly.isError ? <ErrorState error={monthly.error} onRetry={() => void monthly.refetch()} /> : null}
        {monthly.isSuccess && series.length === 0 ? (
          <Section title={t('an.byMonth')}>
            <p className="px-4 py-4 text-ink-muted">{t('an.noData')}</p>
          </Section>
        ) : null}
        {series.map((s) => (
          <MonthChart key={s.currency} series={s} selected={monthKey(month)} now={now} onSelect={(key) => update({ month: key })} />
        ))}
      </div>

      <h2 className="mt-2 mb-3 px-1 text-[18px] font-semibold">{t('an.period', { month: formatMonth(t, month, now) })}</h2>

      {totals.length > 0 ? (
        <Section title={t('an.totals')}>
          {totals.map((x) => (
            <div key={x.currency} className="grid grid-cols-2 gap-3 border-line px-4 py-3 [&+&]:border-t">
              <div>
                <p className="text-[13px] text-ink-muted">{t('an.expense')}</p>
                <p className="font-semibold tabular">{formatDirected(x.expense, x.currency, 'out')}</p>
              </div>
              <div>
                <p className="text-[13px] text-ink-muted">{t('an.income')}</p>
                <p className="font-semibold text-accent tabular">{formatDirected(x.income, x.currency, 'in')}</p>
              </div>
            </div>
          ))}
          <ApproxLine amounts={new Map(totals.map((x) => [x.currency, x.expense]))} prefix={t('an.expense')} className="border-t border-line px-4 py-2" />
        </Section>
      ) : null}

      <Unusual month={month} />

      <div className="mb-4">
        <Segmented label={t('an.cut')} value={by} onChange={(v) => update({ by: v })} options={CUTS.map((c) => ({ value: c, label: t(CUT_KEY[c]) }))} />
      </div>

      <Breakdown by={by} month={month} />

      <Link to="/export" className="mt-2 flex min-h-12 items-center gap-3 rounded-2xl bg-surface px-4 py-2.5 text-link hover:bg-surface-muted">
        <Download size={20} aria-hidden="true" />
        <span className="flex-1">{t('an.export')}</span>
        <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
      </Link>
    </>
  );
}

function MonthChart({ series, selected, now, onSelect }: { series: MonthSeries; selected: string; now: YearMonth; onSelect: (key: string) => void }) {
  const { t } = usePt();
  return (
    <Section title={`${t('an.byMonth')} · ${series.currency}`} footer={t('an.byMonthHint')}>
      <div className="px-3 pt-3 pb-2">
        <div className="flex h-36 items-end gap-1" role="group" aria-label={`${t('an.byMonth')} · ${series.currency}`}>
          {series.points.map((p) => {
            const active = p.key === selected;
            return (
              <button
                key={p.key}
                type="button"
                aria-pressed={active}
                aria-label={t('an.monthBar', {
                  month: formatMonth(t, p.month, now),
                  expense: formatMoney(p.expense, series.currency),
                  income: formatMoney(p.income, series.currency),
                })}
                onClick={() => onSelect(p.key)}
                className={`flex h-full min-w-0 flex-1 flex-col items-center justify-end gap-1 rounded-lg pt-1 ${active ? 'bg-accent-soft' : 'hover:bg-surface-muted'}`}
              >
                <span className="flex h-full w-full items-end justify-center gap-0.5 px-0.5">
                  <span className="w-1/2 max-w-3 rounded-t bg-ink-muted" style={{ height: `${p.expenseHeight}%` }} />
                  <span className="w-1/2 max-w-3 rounded-t bg-accent" style={{ height: `${p.incomeHeight}%` }} />
                </span>
                <span className={`text-[11px] ${active ? 'font-semibold text-ink' : 'text-ink-muted'}`}>{shortMonth(t, p.month.month)}</span>
              </button>
            );
          })}
        </div>
        <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 px-1 text-[12px] text-ink-muted">
          <span className="inline-flex items-center gap-1.5">
            <span className="inline-block size-2.5 rounded-sm bg-ink-muted" aria-hidden="true" />
            {t('an.legend.expense')} <span className="tabular">{formatMoney(series.totalExpense, series.currency)}</span>
          </span>
          <span className="inline-flex items-center gap-1.5">
            <span className="inline-block size-2.5 rounded-sm bg-accent" aria-hidden="true" />
            {t('an.legend.income')} <span className="tabular">{formatMoney(series.totalIncome, series.currency)}</span>
          </span>
        </div>
      </div>
    </Section>
  );
}

function Breakdown({ by, month }: { by: BreakdownBy; month: YearMonth }) {
  const { t } = usePt();
  const { household, timezone } = useCurrentHousehold();
  const bounds = monthBounds(month, timezone);
  const query = useBreakdown(household.id, by, bounds.from, bounds.to);
  const lookups = useLookups();
  if (query.isPending || (by === 'category' && lookups.isPending)) return <LoadingState />;
  if (query.isError) return <ErrorState error={query.error} onRetry={() => void query.refetch()} />;
  const rows = query.data;
  if (by === 'day') {
    const calendars = calendarMonths(rows, month);
    if (calendars.length === 0) return <Empty t={t} />;
    return calendars.map((c) => <Calendar key={c.currency} calendar={c} />);
  }
  const blocks = by === 'category' ? categoryShares(rows, lookups.categories) : plainShares(rows);
  if (blocks.length === 0) return <Empty t={t} />;
  return blocks.map((b) => <ShareList key={`${b.kind}:${b.currency}`} block={b} by={by} month={monthKey(month)} lookups={lookups} />);
}

function Empty({ t }: { t: PT }) {
  return (
    <Section>
      <p className="px-4 py-4 text-ink-muted">{t('an.none')}</p>
    </Section>
  );
}

/**
 * "Odatdagidan koʻp": categories of the month spent clearly more than in the three months before (the
 * server decides which). Shown only when there are some — no section is the "nothing unusual" state —
 * and not while it loads; a failure is one quiet line with a retry, not the screen's big error block.
 * Independent of the cut below, so it stays when the cut changes.
 */
function Unusual({ month }: { month: YearMonth }) {
  const { t } = usePt();
  const { household } = useCurrentHousehold();
  const key = monthKey(month);
  const query = useUnusualSpending(household.id, key);
  const lookups = useLookups();
  const blocks = useMemo(() => unusualBlocks(query.data?.items ?? []), [query.data]);
  if (query.isError) {
    return (
      <Section title={t('an.unusual.title')}>
        <Row>
          <span className="flex-1 text-[14px] text-ink-muted">{t('an.unusual.error')}</span>
          <Button variant="ghost" icon={<RotateCw size={16} aria-hidden="true" />} onClick={() => void query.refetch()}>
            {t('common.retry')}
          </Button>
        </Row>
      </Section>
    );
  }
  if (query.isPending || lookups.isPending || blocks.length === 0) return null;
  const basis = unusualBasis(query.data);
  return blocks.map((block, i) => (
    <UnusualList key={block.currency} block={block} month={key} lookups={lookups} footer={i === blocks.length - 1 && basis ? basisText(t, basis) : undefined} />
  ));
}

function basisText(t: PT, basis: UnusualBasis): string {
  if (basis.kind === 'months') return t('an.unusual.months', { from: monthName(t, basis.from.month), to: monthName(t, basis.to.month) });
  return basis.throughDay <= 1 ? t('an.unusual.firstDay') : t('an.unusual.days', { day: basis.throughDay });
}

function UnusualList({ block, month, lookups, footer }: { block: UnusualBlock; month: string; lookups: Lookups; footer?: string }) {
  const { t } = usePt();
  const money = (v: bigint) => formatMoney(v, block.currency);
  // The usual amount is a three-month average: shown in whole units (its tiyin are noise).
  const usual = (v: bigint) => money(roundToWhole(v, block.currency));
  return (
    <Section title={`${t('an.unusual.title')} · ${block.currency}`} footer={footer}>
      <ol>
        {block.rows.map((row) => {
          const category = lookups.category(row.categoryId);
          const name = category?.name ?? '…';
          return (
            <li key={row.categoryId} className="border-line [&+&]:border-t">
              <Link
                to={`/history?category=${row.categoryId}&month=${month}`}
                aria-label={t('an.unusual.label', { name, amount: money(row.amount), usual: usual(row.usual), percent: row.percent })}
                className="flex min-h-14 items-center gap-3 px-4 py-2.5 hover:bg-surface-muted"
              >
                <CategoryChip icon={category?.icon} />
                <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <span className="flex items-baseline gap-2">
                    <span className="min-w-0 flex-1 truncate">{name}</span>
                    <span className="font-medium tabular whitespace-nowrap">{formatDirected(row.amount, block.currency, 'out')}</span>
                  </span>
                  <span className="text-[13px] text-ink-muted tabular">
                    {t('an.unusual.usual', { amount: usual(row.usual) })}
                    <span aria-hidden="true"> · </span>
                    <span className="font-medium whitespace-nowrap text-warning">{t('an.unusual.more', { percent: row.percent })}</span>
                  </span>
                </span>
                <ChevronRight size={18} className="shrink-0 text-ink-muted" aria-hidden="true" />
              </Link>
            </li>
          );
        })}
      </ol>
    </Section>
  );
}

function shareLabel(t: PT, by: BreakdownBy, key: string, lookups: Lookups): string {
  if (by === 'category') return lookups.category(Number(key))?.name ?? '…';
  if (by === 'member') return lookups.member(Number(key))?.displayName ?? '…';
  if (key === 'none') return t('an.accountType.none');
  return key in ACCOUNT_TYPE_LABEL ? t(ACCOUNT_TYPE_LABEL[key as AccountType]) : key;
}

/** History link for a row, where History has a matching filter (none for account types). */
function shareLink(by: BreakdownBy, key: string, month: string): string | null {
  if (by === 'category') return `/history?category=${key}&month=${month}`;
  if (by === 'member') return `/history?member=${key}&month=${month}`;
  return null;
}

function ShareList({ block, by, month, lookups }: { block: ShareBlock; by: BreakdownBy; month: string; lookups: Lookups }) {
  const { t } = usePt();
  const direction = block.kind === 'expense' ? 'out' : 'in';
  return (
    <Section title={`${t(block.kind === 'expense' ? 'an.expense' : 'an.income')} · ${block.currency}`} footer={t('summary.total', { amount: formatMoney(block.total, block.currency) })}>
      <ol>
        {block.rows.map((row) => {
          const label = shareLabel(t, by, row.key, lookups);
          const to = shareLink(by, row.key, month);
          const content = (
            <>
              {by === 'category' ? <CategoryChip icon={lookups.category(Number(row.key))?.icon} /> : null}
              <span className="flex min-w-0 flex-1 flex-col gap-1.5">
                <span className="flex items-baseline gap-2">
                  <span className="min-w-0 flex-1 truncate">{label}</span>
                  <span className="font-medium tabular whitespace-nowrap">{formatDirected(row.amount, block.currency, direction)}</span>
                </span>
                <span className="flex items-center gap-2">
                  <ProgressBar width={row.width} tone={block.kind === 'income' ? 'ok' : 'warn'} />
                  <span className="w-10 shrink-0 text-right text-[13px] text-ink-muted tabular">{row.percent === 0 ? t('an.shareSmall') : t('an.share', { percent: row.percent })}</span>
                </span>
                <span className="text-[12px] text-ink-muted tabular">{t('an.count', { count: row.count })}</span>
              </span>
              {to ? <ChevronRight size={18} className="shrink-0 text-ink-muted" aria-hidden="true" /> : null}
            </>
          );
          return (
            <li key={row.key} className="border-line [&+&]:border-t">
              {to ? (
                <Link to={to} className="flex min-h-14 items-center gap-3 px-4 py-2.5 hover:bg-surface-muted">
                  {content}
                </Link>
              ) : (
                <div className="flex min-h-14 items-center gap-3 px-4 py-2.5">{content}</div>
              )}
            </li>
          );
        })}
      </ol>
    </Section>
  );
}

const WEEKDAYS = ['an.weekday.1', 'an.weekday.2', 'an.weekday.3', 'an.weekday.4', 'an.weekday.5', 'an.weekday.6', 'an.weekday.7'] as const;
const LEVEL_BG = ['', 'bg-accent/15', 'bg-accent/30', 'bg-accent/50', 'bg-accent/70'];

/** A month as a Monday-first grid: each day's shade and bar height show how heavy it was; tap → that day's history. */
function Calendar({ calendar }: { calendar: CalendarMonth }) {
  const { t } = usePt();
  const { timezone } = useCurrentHousehold();
  const today = dayKey(new Date(), timezone);
  const money = (v: bigint) => formatMoney(v, calendar.currency);
  return (
    <Section title={`${t('an.calendar')} · ${calendar.currency}`} footer={t('an.calendarHint')}>
      <div className="px-3 pt-3 pb-3">
        <div className="mb-1 grid grid-cols-7 gap-1 text-center text-[11px] text-ink-muted" aria-hidden="true">
          {WEEKDAYS.map((k) => (
            <span key={k}>{t(k)}</span>
          ))}
        </div>
        <div role="group" aria-label={`${t('an.calendar')} · ${calendar.currency}`} className="flex flex-col gap-1">
          {calendar.weeks.map((week, i) => (
            <div key={i} className="grid grid-cols-7 gap-1">
              {week.map((cell, j) =>
                cell ? (
                  <Link
                    key={cell.day}
                    to={`/history?day=${cell.day}`}
                    aria-label={cell.expense > 0n ? t('an.dayLabel', { date: formatDay(t, cell.day, today), amount: money(cell.expense) }) : t('an.dayEmpty', { date: formatDay(t, cell.day, today) })}
                    data-level={cell.level}
                    className={`relative flex aspect-square min-h-10 flex-col justify-between overflow-hidden rounded-lg border border-line p-1 hover:border-accent ${LEVEL_BG[cell.level]} ${cell.day === today ? 'ring-2 ring-accent' : ''}`}
                  >
                    <span className={`text-[12px] leading-none tabular ${cell.level >= 3 ? 'font-semibold' : 'text-ink-muted'}`}>{cell.date}</span>
                    <span className="flex h-1/2 items-end" aria-hidden="true">
                      <span className="w-1.5 rounded-sm bg-ink-muted" style={{ height: `${cell.height}%` }} />
                    </span>
                  </Link>
                ) : (
                  <span key={`pad-${j}`} aria-hidden="true" />
                ),
              )}
            </div>
          ))}
        </div>
      </div>
      {calendar.top.length > 0 ? (
        <div className="border-t border-line">
          <p className="px-4 pt-3 text-[13px] font-medium text-ink-muted">{t('an.topDays')}</p>
          <ol>
            {calendar.top.map((d) => (
              <li key={d.day}>
                <Link to={`/history?day=${d.day}`} className="flex min-h-11 items-center gap-2 px-4 hover:bg-surface-muted">
                  <span className="flex-1">{formatDay(t, d.day, today)}</span>
                  <span className="font-medium tabular">{formatDirected(d.expense, calendar.currency, 'out')}</span>
                  <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
                </Link>
              </li>
            ))}
          </ol>
        </div>
      ) : null}
    </Section>
  );
}
