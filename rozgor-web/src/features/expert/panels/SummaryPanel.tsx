/**
 * "Xulosa": the period's totals as the server counts them (from the saved postings, the same numbers
 * as the rest of the app) — spending and income per currency, by category and by member. A category
 * click filters the grid to it.
 */
import { ChartColumnBig } from 'lucide-react';
import { useSummary } from '../../../api/ledger';
import { formatMoney } from '../../../lib/money';
import { ErrorState } from '../../../ui/ErrorState';
import { Spinner } from '../../../ui/Spinner';
import { categoryLabel } from '../model/arrange';
import type { QueryContext } from '../model/filter';
import type { ExpertT } from '../i18n';
import { EmptyState } from '../ui/primitives';
import { cx } from '../ui/cx';

export function SummaryPanel({
  t,
  hid,
  bounds,
  ctx,
  hasDraft,
  onFilterCategory,
}: {
  t: ExpertT;
  hid: number;
  bounds: { from: string; to: string };
  ctx: QueryContext;
  hasDraft: boolean;
  onFilterCategory: (id: number) => void;
}) {
  const summary = useSummary(hid, bounds.from, bounds.to);
  if (summary.isPending) {
    return (
      <div className="flex justify-center py-12">
        <Spinner size={22} label={t('common.loading')} />
      </div>
    );
  }
  if (summary.isError) return <ErrorState error={summary.error} onRetry={() => void summary.refetch()} />;
  const data = summary.data;
  const totals = data.totals.filter((x) => x.expenseMinor !== 0 || x.incomeMinor !== 0);
  if (totals.length === 0) return <EmptyState icon={<ChartColumnBig className="size-6" aria-hidden="true" />} title={t('expert.summary.empty')} />;

  return (
    <div className="space-y-5 p-4">
      {hasDraft ? <p className="rounded-xl bg-changed-soft px-3 py-2 text-[0.8125rem]">{t('expert.summary.draftNote')}</p> : null}
      {/* One card per currency, figures right-aligned: millions in a narrow panel never get cut. */}
      <div className="space-y-2">
        {totals.map((x) => (
          <dl key={x.currency} className="grid grid-cols-[1fr_auto] items-baseline gap-x-3 gap-y-1 rounded-xl bg-surface-muted px-3 py-2.5">
            <dt className="text-xs text-ink-muted">{t('expert.summary.expense')}</dt>
            <dd className="text-right text-[0.9375rem] font-semibold tabular">−{formatMoney(x.expenseMinor, x.currency)}</dd>
            <dt className="text-xs text-ink-muted">{t('expert.summary.income')}</dt>
            <dd className="text-right text-[0.9375rem] font-semibold text-positive tabular">+{formatMoney(x.incomeMinor, x.currency)}</dd>
          </dl>
        ))}
      </div>

      {(['expense', 'income'] as const).map((kind) => {
        const items = data.byCategory.filter((c) => c.kind === kind);
        if (items.length === 0) return null;
        const max = new Map<string, number>();
        for (const c of items) max.set(c.currency, Math.max(max.get(c.currency) ?? 0, c.amountMinor));
        return (
          <section key={kind}>
            <h3 className="mb-2 text-xs font-semibold text-ink-muted">
              {t('expert.summary.byCategory')} · {t(kind === 'expense' ? 'expert.summary.expense' : 'expert.summary.income')}
            </h3>
            <ul className="space-y-1">
              {items.map((c) => {
                const name = categoryLabel(c.categoryId, ctx) || '…';
                const share = (c.amountMinor / (max.get(c.currency) || 1)) * 100;
                return (
                  <li key={`${c.categoryId}-${c.currency}`}>
                    <button
                      type="button"
                      onClick={() => onFilterCategory(c.categoryId)}
                      aria-label={t('expert.summary.filterBy', { name })}
                      className="group w-full rounded-lg px-2 py-1.5 text-left hover:bg-hover"
                    >
                      <span className="flex items-baseline gap-2 text-[0.8125rem]">
                        <span className="min-w-0 flex-1 truncate">{name}</span>
                        <span className="text-xs text-ink-muted tabular">{c.count}</span>
                        <span className={cx('font-medium tabular', kind === 'income' && 'text-positive')}>{formatMoney(c.amountMinor, c.currency)}</span>
                      </span>
                      <span className="mt-1 block h-1 overflow-hidden rounded-full bg-surface-muted">
                        <span className={cx('block h-full rounded-full', kind === 'income' ? 'bg-positive/70' : 'bg-accent/70')} style={{ width: `${Math.max(2, share)}%` }} />
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          </section>
        );
      })}
      <p className="text-xs text-ink-muted">{t('expert.summary.filterHint')}</p>

      {data.byMember.length > 0 ? (
        <section>
          <h3 className="mb-2 text-xs font-semibold text-ink-muted">{t('expert.summary.byMember')}</h3>
          <table className="w-full text-[0.8125rem]">
            <tbody>
              {data.byMember.map((m) => (
                <tr key={`${m.memberId}-${m.currency}`} className="border-t border-line/70">
                  <th scope="row" className="py-1.5 pr-2 text-left font-normal">
                    {ctx.member(m.memberId)?.displayName ?? '…'}
                  </th>
                  <td className="py-1.5 pr-2 text-right tabular">{m.expenseMinor ? `−${formatMoney(m.expenseMinor, m.currency)}` : ''}</td>
                  <td className="py-1.5 text-right text-positive tabular">{m.incomeMinor ? `+${formatMoney(m.incomeMinor, m.currency)}` : ''}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      ) : null}
    </div>
  );
}
