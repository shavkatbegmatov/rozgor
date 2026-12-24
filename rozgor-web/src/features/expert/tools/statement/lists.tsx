/** What the review's lists share: a page of rows at a time, and a statement row as they show it. */
import { cx } from '../../ui/cx';
import { Btn } from '../../ui/primitives';
import { lineOf, type StatementDoc } from './doc';
import type { LiveRow } from './rows';
import { momentText, PAGE, signedMoney, type StatementHost } from './view';

export function More({ t, total, limit, onMore }: { t: StatementHost['t']; total: number; limit: number; onMore: () => void }) {
  if (total <= limit) return null;
  return (
    <Btn size="sm" variant="ghost" onClick={onMore}>
      {t('expert.stmt.more', { count: Math.min(PAGE, total - limit) })}
    </Btn>
  );
}

/** A statement row as the lists show it, named by its own number in the file. */
export function StmtCell({ host, doc, row, currency }: { host: StatementHost; doc: StatementDoc; row: LiveRow; currency: string }) {
  return (
    <span className="flex min-w-0 flex-wrap items-baseline gap-x-2">
      <span className="text-xs text-ink-muted tabular">{host.t('expert.stmt.rowNo', { n: lineOf(doc, row.source) })}</span>
      <span className="text-ink-muted tabular">{momentText(row.at, host.timezone, row.time !== null)}</span>
      <span className={cx('font-medium tabular', row.delta < 0n ? 'text-ink' : 'text-positive')}>{signedMoney(row.delta, currency)}</span>
      {row.note ? <span className="min-w-0 truncate">{row.note}</span> : null}
    </span>
  );
}
