import { useState } from 'react';
import { useSearchParams, Link } from 'react-router';
import { ChartColumn, ChevronDown, ChevronLeft, ChevronRight } from 'lucide-react';
import { useSummary } from '../../api/ledger';
import type { CategoryKind } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import { useT } from '../../i18n/context';
import { formatMonth } from '../../lib/dateLabels';
import { compareMonth, monthBounds, monthKey, monthOf, parseMonthKey, shiftMonth } from '../../lib/dates';
import { formatDirected, formatMoney, isExactMinor, toMinor } from '../../lib/money';
import { IconBadge } from '../../ui/CategoryIcon';
import { categoryStrokeColor } from '../../ui/categoryIcons';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Section } from '../../ui/Section';
import { useCurrentHousehold } from '../households/current';
import { useLookups, type Lookups } from '../transactions/lookups';
import { categoryBlocks, memberBlocks, type ShareRow } from './summaryModel';

/** Income minus expense; returns text and sign tone. */
function netSummary(income: number, expense: number, currency: string): { text: string; tone: 'pos' | 'neg' | 'zero' } {
  const diff = isExactMinor(income) && isExactMinor(expense) ? (toMinor(income) ?? 0n) - (toMinor(expense) ?? 0n) : income - expense;
  if (typeof diff === 'bigint') {
    if (diff > 0n) return { text: `+${formatMoney(diff, currency)}`, tone: 'pos' };
    if (diff < 0n) return { text: formatDirected(-diff, currency, 'out'), tone: 'neg' };
    return { text: formatMoney(0n, currency), tone: 'zero' };
  }
  if (diff > 0) return { text: `+${formatMoney(diff, currency)}`, tone: 'pos' };
  if (diff < 0) return { text: formatDirected(-diff, currency, 'out'), tone: 'neg' };
  return { text: formatMoney(0, currency), tone: 'zero' };
}

/** Pure-SVG category share ring (0 KB chart library). Decorative: full list sits right underneath. */
function CategoryDonut({
  rows,
  total,
  currency,
  lookups,
}: {
  rows: readonly ShareRow[];
  total: bigint;
  currency: string;
  lookups: Lookups;
}) {
  if (rows.length < 2 || total <= 0n) return null;
  const r = 42;
  const circ = 2 * Math.PI * r;
  const top = rows.slice(0, 5);
  const restAmount = rows.slice(5).reduce((sum, item) => sum + item.amount, 0n);
  const slices = [
    ...top.map((row) => ({
      key: row.key,
      label: lookups.category(row.categoryId)?.name ?? '…',
      pct: Number((row.amount * 1000n) / total) / 10,
      color: categoryStrokeColor(lookups.category(row.categoryId)?.icon),
    })),
    ...(restAmount > 0n
      ? [{ key: 'rest', label: '…', pct: Number((restAmount * 1000n) / total) / 10, color: 'var(--line)' }]
      : []),
  ];

  const arcs = slices.reduce<{ key: string; label: string; pct: number; color: string; dash: number; offset: number }[]>((acc, s) => {
    const prev = acc.length > 0 ? acc[acc.length - 1]! : null;
    const startPct = prev ? prev.offset + prev.pct : 0;
    const dash = Math.max(2, (s.pct / 100) * circ - 2);
    acc.push({ ...s, dash, offset: startPct });
    return acc;
  }, []);

  return (
    <div aria-hidden="true" className="flex flex-wrap items-center gap-5 border-b border-line px-4 py-4">
      <div className="relative size-26 shrink-0">
        <svg viewBox="0 0 100 100" className="size-full -rotate-90">
          <circle cx="50" cy="50" r={r} fill="none" stroke="var(--surface-muted)" strokeWidth="12" />
          {arcs.map((a) => (
            <circle
              key={a.key}
              cx="50"
              cy="50"
              r={r}
              fill="none"
              stroke={a.color}
              strokeWidth="12"
              strokeLinecap="butt"
              strokeDasharray={`${a.dash} ${circ}`}
              strokeDashoffset={-((a.offset / 100) * circ)}
            />
          ))}
        </svg>
        <div className="absolute inset-0 flex flex-col items-center justify-center px-2 text-center">
          <span className="max-w-full truncate text-[11px] font-semibold text-ink tabular">{formatMoney(total, currency)}</span>
        </div>
      </div>
      <div className="flex min-w-0 flex-1 flex-col gap-1.5">
        {slices.slice(0, 4).map((s) => (
          <div key={s.key} className="flex items-center gap-2 text-[13px]">
            <span className="size-2.5 shrink-0 rounded-full" style={{ background: s.color }} />
            <span className="min-w-0 flex-1 truncate text-ink">{s.label}</span>
            <span className="shrink-0 text-ink-muted tabular">{Math.round(s.pct)}%</span>
          </div>
        ))}
      </div>
    </div>
  );
}

function Bar({ width, tone }: { width: number; tone: 'expense' | 'income' }) {
  return (
    <div className="h-1.5 w-full overflow-hidden rounded-full bg-surface-muted" aria-hidden="true">
      <div className={`h-full rounded-full ${tone === 'income' ? 'bg-accent' : 'bg-ink-muted'}`} style={{ width: `${width}%` }} />
    </div>
  );
}

export function SummaryScreen() {
  const { t } = useT();
  const { household, timezone } = useCurrentHousehold();
  const [params, setParams] = useSearchParams();
  const now = monthOf(new Date(), timezone);
  const requested = parseMonthKey(params.get('month'));
  const month = requested && compareMonth(requested, now) <= 0 ? requested : now;
  const bounds = monthBounds(month, timezone);
  const summary = useSummary(household.id, bounds.from, bounds.to);
  const lookups = useLookups();
  const go = (delta: number) => setParams({ month: monthKey(shiftMonth(month, delta)) }, { replace: true });
  const atCurrent = compareMonth(month, now) >= 0;

  const categoryList = (kind: CategoryKind) => {
    if (!summary.data) return null;
    // Rows are rolled up by parent category, which needs the category tree.
    if (lookups.isPending) return <LoadingState />;
    const blocks = categoryBlocks(summary.data, kind, lookups.categories);
    if (blocks.length === 0) {
      return (
        <Section title={t(kind === 'expense' ? 'summary.expenseByCategory' : 'summary.incomeByCategory')}>
          <p className="px-4 py-4 text-ink-muted">{t(kind === 'expense' ? 'summary.noExpense' : 'summary.noIncome')}</p>
        </Section>
      );
    }
    return blocks.map((block) => (
      <Section
        key={`${kind}:${block.currency}`}
        title={t(kind === 'expense' ? 'summary.expenseByCategory' : 'summary.incomeByCategory')}
        footer={t('summary.total', { amount: formatMoney(block.total, block.currency) })}
      >
        {kind === 'expense' ? <CategoryDonut rows={block.rows} total={block.total} currency={block.currency} lookups={lookups} /> : null}
        <ol>
          {block.rows.map((row) => (
            <CategoryShare key={row.key} row={row} kind={kind} currency={block.currency} month={monthKey(month)} lookups={lookups} />
          ))}
        </ol>
      </Section>
    ));
  };

  return (
    <>
      <ScreenHeader title={t('summary.title')} back />
      <div className="mb-5 flex items-center justify-between rounded-2xl bg-surface px-2 py-1">
        <button type="button" className={iconButton} onClick={() => go(-1)} aria-label={t('summary.prevMonth')}>
          <ChevronLeft size={22} aria-hidden="true" />
        </button>
        <h2 className="text-[17px] font-semibold" aria-live="polite">
          {formatMonth(t, month, now)}
        </h2>
        <button
          type="button"
          className={`${iconButton} disabled:opacity-30`}
          onClick={() => go(1)}
          disabled={atCurrent}
          aria-label={t('summary.nextMonth')}
        >
          <ChevronRight size={22} aria-hidden="true" />
        </button>
      </div>

      <Link to={`/analytics?month=${monthKey(month)}`} className="mb-5 flex min-h-12 items-center gap-3 rounded-2xl bg-surface px-4 py-2.5 text-link hover:bg-surface-muted">
        <ChartColumn size={20} aria-hidden="true" />
        <span className="flex-1">{t('summary.openAnalytics')}</span>
        <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
      </Link>

      {summary.isPending ? <LoadingState /> : null}
      {summary.isError ? <ErrorState error={summary.error} onRetry={() => void summary.refetch()} /> : null}

      {summary.data ? (
        <>
          <Section title={t('summary.totals')}>
            {summary.data.totals.length === 0 ? <p className="px-4 py-4 text-ink-muted">{t('home.monthEmpty')}</p> : null}
            {summary.data.totals.map((total) => {
              const net = netSummary(total.incomeMinor, total.expenseMinor, total.currency);
              return (
                <div key={total.currency} className="grid grid-cols-3 gap-2 border-line px-4 py-3 [&+&]:border-t">
                  <div>
                    <p className="text-[13px] text-ink-muted">{t('home.expense')}</p>
                    <p className="font-semibold tabular">{formatDirected(total.expenseMinor, total.currency, 'out')}</p>
                  </div>
                  <div>
                    <p className="text-[13px] text-ink-muted">{t('home.income')}</p>
                    <p className="font-semibold text-accent tabular">{formatDirected(total.incomeMinor, total.currency, 'in')}</p>
                  </div>
                  <div>
                    <p className="text-[13px] text-ink-muted">{t('summary.net')}</p>
                    <p className={`font-semibold tabular ${net.tone === 'pos' ? 'text-accent' : net.tone === 'neg' ? 'text-danger' : ''}`}>
                      {net.text}
                    </p>
                  </div>
                </div>
              );
            })}
          </Section>

          {categoryList('expense')}
          {categoryList('income')}

          {memberBlocks(summary.data).map((block) => (
            <Section key={`m:${block.currency}`} title={t('summary.byMember')}>
              <ol>
                {block.rows.map((row) => (
                  <li key={row.memberId} className="flex flex-col gap-1.5 border-line px-4 py-3 [&+&]:border-t">
                    <span className="flex items-baseline gap-2">
                      <span className="min-w-0 flex-1 truncate">{lookups.member(row.memberId)?.displayName ?? '…'}</span>
                      <span className="font-medium tabular whitespace-nowrap">{formatDirected(row.expense, block.currency, 'out')}</span>
                    </span>
                    <span className="flex items-center gap-2">
                      <Bar width={row.percent} tone="expense" />
                      <span className="w-10 shrink-0 text-right text-[13px] text-ink-muted tabular">{row.percent}%</span>
                    </span>
                    {row.income > 0n ? (
                      <span className="text-[13px] text-ink-muted tabular">
                        {t('summary.memberIncome', { amount: formatDirected(row.income, block.currency, 'in') })}
                      </span>
                    ) : null}
                  </li>
                ))}
              </ol>
            </Section>
          ))}
        </>
      ) : null}
    </>
  );
}

/**
 * History for one category and month. No `type` filter: the summary counts every posting under its
 * category — expense / income and also debt_charge (nasiya purchase, write-off, surcharge) — while the
 * history's `type` matches exactly, so `type=expense` would hide those rows and the list would not add
 * up to the number tapped. A category already has one kind, so the category alone is the same set.
 */
const historyLink = (categoryId: number, month: string) => `/history?category=${categoryId}&month=${month}`;

/** A top-level category with its subcategories rolled in; the breakdown opens on demand. */
function CategoryShare({
  row,
  kind,
  currency,
  month,
  lookups,
}: {
  row: ShareRow;
  kind: CategoryKind;
  currency: string;
  month: string;
  lookups: Lookups;
}) {
  const { t } = useT();
  const [open, setOpen] = useState(false);
  const category = lookups.category(row.categoryId);
  const name = category?.name ?? '…';
  const direction = kind === 'expense' ? 'out' : 'in';
  const partsId = `parts-${currency}-${row.categoryId}`;
  return (
    <li className="border-line [&+&]:border-t">
      <div className="flex items-stretch">
        <Link to={historyLink(row.categoryId, month)} className="flex min-h-14 min-w-0 flex-1 items-center gap-3 py-2.5 pl-4 pr-2 hover:bg-surface-muted">
          <IconBadge icon={category?.icon} size={36} tone={kind === 'income' ? 'accent' : 'auto'} />
          <span className="flex min-w-0 flex-1 flex-col gap-1.5">
            <span className="flex items-baseline gap-2">
              <span className="min-w-0 flex-1 truncate">{name}</span>
              <span className="font-medium tabular whitespace-nowrap">{formatDirected(row.amount, currency, direction)}</span>
            </span>
            <span className="flex items-center gap-2">
              <Bar width={row.width} tone={kind} />
              <span className="w-10 shrink-0 text-right text-[13px] text-ink-muted tabular">
                {row.percent === 0 ? '<1%' : `${row.percent}%`}
              </span>
            </span>
          </span>
        </Link>
        {row.parts.length > 0 ? (
          <button
            type="button"
            className={`${iconButton} my-auto mr-1 shrink-0`}
            aria-expanded={open}
            aria-controls={partsId}
            aria-label={t('summary.breakdown', { name })}
            onClick={() => setOpen((v) => !v)}
          >
            <ChevronDown size={20} className={open ? 'rotate-180' : ''} aria-hidden="true" />
          </button>
        ) : (
          <span className="w-12 shrink-0" aria-hidden="true" />
        )}
      </div>
      {open ? (
        <ul id={partsId} aria-label={t('summary.breakdown', { name })} className="pb-2 pl-16">
          {row.parts.map((part) => {
            const label = part.own ? t('summary.ownPart', { name }) : (lookups.category(part.categoryId)?.name ?? '…');
            const amount = <span className="tabular whitespace-nowrap">{formatDirected(part.amount, currency, direction)}</span>;
            return (
              <li key={part.categoryId}>
                {part.own ? (
                  // History by the parent always includes its subcategories, so the own part is not a link.
                  <span className="flex min-h-11 items-center gap-2 pr-4 text-[14px] text-ink-muted">
                    <span className="min-w-0 flex-1 truncate">{label}</span>
                    {amount}
                  </span>
                ) : (
                  <Link to={historyLink(part.categoryId, month)} className="flex min-h-11 items-center gap-2 pr-4 text-[14px] hover:bg-surface-muted">
                    <span className="min-w-0 flex-1 truncate">{label}</span>
                    {amount}
                  </Link>
                )}
              </li>
            );
          })}
        </ul>
      ) : null}
    </li>
  );
}
