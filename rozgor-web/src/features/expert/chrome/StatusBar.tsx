/**
 * The bottom line: how many rows are shown and selected, and — for the selected rows, or all shown
 * ones — per currency: how many, how much was spent and earned. Currencies are never added together,
 * and spending is never netted against earning: transfers, balances and debt movements are neither,
 * so they are only counted. An average appears only when it means something (one kind, one currency).
 */
import { formatMoney } from '../../../lib/money';
import type { Stats } from '../model/arrange';
import type { ExpertT } from '../i18n';

const MINUS = String.fromCharCode(0x2212);

export function StatusBar({
  t,
  shown,
  total,
  selected,
  stats,
  withDraft,
  progress,
}: {
  t: ExpertT;
  shown: number;
  total: number;
  selected: number;
  stats: Stats;
  withDraft: boolean;
  progress: string | null;
}) {
  const scope = t(selected > 0 ? 'expert.stats.scopeSelected' : 'expert.stats.scopeShown');
  return (
    <footer className="flex h-8 shrink-0 items-center gap-4 overflow-hidden border-t border-line bg-surface px-3 text-xs text-ink-muted">
      <span className="whitespace-nowrap tabular">{t('expert.stats.rows', { shown, total })}</span>
      {selected > 0 ? <span className="font-medium whitespace-nowrap text-accent tabular">{t('expert.stats.selected', { count: selected })}</span> : null}
      <span className="h-3.5 w-px bg-line" aria-hidden="true" />
      <span className="flex min-w-0 items-center gap-3 overflow-hidden whitespace-nowrap" aria-label={scope}>
        <span className="font-medium text-ink">{scope}</span>
        {stats.byCurrency.map((s, i) => (
          <span key={s.currency} className="flex items-center gap-2.5 tabular">
            {i > 0 ? <span className="h-3 w-px bg-line" aria-hidden="true" /> : null}
            <span>
              <span className="font-medium text-ink">{s.currency}</span> · {t('expert.stats.countOf', { count: s.count })}
            </span>
            {s.expenseCount > 0 ? (
              <span>
                {t('tx.type.expense')} <span className="text-ink">{`${MINUS}${formatMoney(s.expense, s.currency)}`}</span>
              </span>
            ) : null}
            {s.incomeCount > 0 ? (
              <span>
                {t('tx.type.income')} <span className="text-positive">{`+${formatMoney(s.income, s.currency)}`}</span>
              </span>
            ) : null}
            {s.other > 0 ? <span title={t('expert.stats.otherHint')}>{t('expert.stats.other', { count: s.other })}</span> : null}
          </span>
        ))}
        {stats.average ? (
          <span className="tabular">
            {t('expert.stats.average')}{' '}
            <span className="text-ink">{`${stats.average.kind === 'expense' ? MINUS : '+'}${formatMoney(stats.average.value, stats.average.currency)}`}</span>
          </span>
        ) : null}
        {withDraft ? <span className="text-changed">· {t('expert.stats.withDraft')}</span> : null}
      </span>
      <span className="ml-auto whitespace-nowrap">{progress}</span>
    </footer>
  );
}
