/**
 * The draft as a list: every touched row with what changes (old → new), conflicts first. A row can be
 * opened in the grid or reverted from here. A draft larger than one batch is saved in parts by "Saqlash"
 * itself; to save only some of it, "Keyingi qism" selects what fits one batch and "Tanlanganini saqlash"
 * sends the selected rows.
 */
import { ArrowRight, CircleAlert, CircleCheck, ListChecks, Plus, Save, Send, Trash2, TriangleAlert, Undo2 } from 'lucide-react';
import { dayKey } from '../../../lib/dates';
import { formatDay } from '../../../lib/dateLabels';
import { transactionTitle, type Lookups } from '../../transactions/lookups';
import type { GridRow } from '../model/draft';
import { PATCH_FIELDS, type PatchField, type RowKey } from '../model/types';
import type { RowError } from '../model/saveErrors';
import { cellText, statedBalanceText, type FormatContext } from '../table/format';
import type { ExpertT } from '../i18n';
import { Btn, EmptyState, IconButton } from '../ui/primitives';
import { cx } from '../ui/cx';

const LIMIT = 200;

const COLUMN_OF: Record<PatchField, 'date' | 'amount' | 'toAmount' | 'category' | 'account' | 'toAccount' | 'member' | 'note' | 'balance'> = {
  occurredAt: 'date',
  amountMinor: 'amount',
  toAmountMinor: 'toAmount',
  categoryId: 'category',
  accountId: 'account',
  toAccountId: 'toAccount',
  memberId: 'member',
  note: 'note',
  statedBalanceMinor: 'balance',
};

export function ChangesPanel({
  t,
  rows,
  counts,
  errors,
  fmt,
  lookups,
  today,
  locked,
  maxOps,
  selectedTouched,
  confirmNotice,
  onJump,
  onRevert,
  onNextPart,
  onSavePart,
}: {
  t: ExpertT;
  /** Touched rows (draft entries), in the grid's order. */
  rows: readonly GridRow[];
  counts: { changed: number; deleted: number; created: number; conflicts: number };
  errors: ReadonlyMap<RowKey, RowError>;
  fmt: FormatContext;
  lookups: Lookups;
  today: string;
  locked: boolean;
  /** One batch's limit: a larger draft is saved in parts. */
  maxOps: number;
  /** Selected rows that are in the draft. */
  selectedTouched: number;
  /** "N ta oʻtkazma tasdiqlash uchun yuboriladi: …" (null: none). */
  confirmNotice: string | null;
  onJump: (key: RowKey) => void;
  onRevert: (key: RowKey) => void;
  onNextPart: () => void;
  onSavePart: () => void;
}) {
  if (rows.length === 0) {
    return <EmptyState icon={<CircleCheck className="size-6" aria-hidden="true" />} title={t('expert.changes.empty')} body={t('expert.changes.emptyHint')} />;
  }
  const ordered = [...rows].sort((a, b) => Number(b.conflict) - Number(a.conflict) || Number(errors.has(b.key)) - Number(errors.has(a.key)));
  const shown = ordered.slice(0, LIMIT);
  return (
    <div className="p-3">
      {rows.length > maxOps ? (
        <div className="mb-3 rounded-xl border border-accent/30 bg-accent-soft p-2.5 text-[0.8125rem]">
          <p className="flex gap-2">
            <ListChecks className="mt-0.5 size-3.5 shrink-0 text-accent" aria-hidden="true" />
            {t('expert.part.over', { count: rows.length, max: maxOps })}
          </p>
          <div className="mt-2 flex flex-wrap gap-1.5 pl-5.5">
            <Btn size="sm" disabled={locked} onClick={onNextPart} title={t('expert.part.nextHint', { max: maxOps })}>
              <ListChecks className="size-3.5" aria-hidden="true" />
              {t('expert.part.next')}
            </Btn>
          </div>
        </div>
      ) : null}
      {confirmNotice ? (
        <div className="mb-3 rounded-xl border border-accent/30 bg-accent-soft p-2.5 text-[0.8125rem]">
          <p className="flex gap-2">
            <Send className="mt-0.5 size-3.5 shrink-0 text-accent" aria-hidden="true" />
            <span>
              {confirmNotice}
              <span className="mt-0.5 block text-ink-muted">{t('expert.confirm.hint')}</span>
            </span>
          </p>
        </div>
      ) : null}
      {selectedTouched > 0 && selectedTouched < rows.length ? (
        <div className="mb-3 flex justify-end">
          <Btn size="sm" variant="primary" disabled={locked} onClick={onSavePart}>
            <Save className="size-3.5" aria-hidden="true" />
            {t('expert.part.saveCount', { count: selectedTouched })}
          </Btn>
        </div>
      ) : null}
      <div className="mb-3 flex flex-wrap gap-1.5 px-1 text-xs">
        {counts.conflicts > 0 ? <Chip tone="warning">{t('expert.changes.conflicts', { count: counts.conflicts })}</Chip> : null}
        {counts.changed > 0 ? <Chip tone="changed">{t('expert.changes.changed', { count: counts.changed })}</Chip> : null}
        {counts.deleted > 0 ? <Chip tone="danger">{t('expert.changes.deleted', { count: counts.deleted })}</Chip> : null}
        {counts.created > 0 ? <Chip tone="accent">{t('expert.changes.created', { count: counts.created })}</Chip> : null}
      </div>
      <ul className="space-y-1.5">
        {shown.map((row) => {
          const title = transactionTitle(row.tx, lookups, (key, params) => t(key, params));
          const name = `${formatDay(t, dayKey(row.tx.occurredAt, fmt.timezone), today)} · ${title}`;
          const error = errors.get(row.key);
          const fields = row.saved ? PATCH_FIELDS.filter((f) => row.changed.has(f)) : [];
          return (
            <li
              key={row.key}
              className={cx(
                'group rounded-xl border p-2.5 text-[0.8125rem]',
                row.conflict ? 'border-warning/40 bg-warning-soft' : error ? 'border-danger/30 bg-danger-soft' : 'border-line bg-surface',
              )}
            >
              <div className="flex items-start gap-2">
                <span className="mt-0.5 shrink-0">
                  {row.conflict ? (
                    <TriangleAlert className="size-3.5 text-warning" aria-hidden="true" />
                  ) : error ? (
                    <CircleAlert className="size-3.5 text-danger" aria-hidden="true" />
                  ) : row.deleted || row.cascade ? (
                    <Trash2 className="size-3.5 text-danger" aria-hidden="true" />
                  ) : row.isNew ? (
                    <Plus className="size-3.5 text-accent" aria-hidden="true" />
                  ) : (
                    <span className="mt-1 block size-2 rounded-full bg-changed" aria-hidden="true" />
                  )}
                </span>
                <button type="button" onClick={() => onJump(row.key)} className="min-w-0 flex-1 text-left" aria-label={t('expert.changes.jump', { name })}>
                  <span className="block truncate font-medium">{name}</span>
                  <span className="block text-ink-muted tabular">{cellText('amount', row.saved ?? row.tx, fmt)}</span>
                </button>
                <IconButton label={t('expert.changes.revertLabel', { name })} className="-mt-1 -mr-1 size-7 opacity-60 group-hover:opacity-100" disabled={locked} onClick={() => onRevert(row.key)}>
                  <Undo2 className="size-3.5" aria-hidden="true" />
                </IconButton>
              </div>
              {row.deleted ? <p className="mt-1 pl-5.5 text-danger">{t('expert.changes.deleteRow')}</p> : null}
              {row.cascade ? <p className="mt-1 pl-5.5 text-danger">{t('expert.status.cascade')}</p> : null}
              {!row.deleted && fields.length > 0 ? (
                <dl className="mt-1 space-y-0.5 pl-5.5">
                  {fields.map((f) => {
                    const col = COLUMN_OF[f];
                    const before = (f === 'statedBalanceMinor' ? statedBalanceText(row.saved!) : cellText(col, row.saved!, fmt)) || t('expert.empty');
                    const after = (f === 'statedBalanceMinor' ? statedBalanceText(row.tx) : cellText(col, row.tx, fmt)) || t('expert.empty');
                    const time = f === 'occurredAt' ? ` ${cellText('time', row.saved!, fmt)}` : '';
                    const timeAfter = f === 'occurredAt' ? ` ${cellText('time', row.tx, fmt)}` : '';
                    return (
                      <div key={f} className="flex min-w-0 items-baseline gap-1.5">
                        <dt className="shrink-0 text-ink-muted">{t(`expert.col.${col}`)}</dt>
                        <dd className="flex min-w-0 items-baseline gap-1 tabular">
                          <span className="truncate text-ink-muted line-through">{before + time}</span>
                          <ArrowRight className="size-3 shrink-0 self-center text-ink-muted" aria-hidden="true" />
                          <span className="truncate font-medium">{after + timeAfter}</span>
                        </dd>
                      </div>
                    );
                  })}
                </dl>
              ) : null}
              {error ? <p className="mt-1 pl-5.5 text-danger">{t(error.message)}</p> : null}
            </li>
          );
        })}
      </ul>
      {ordered.length > LIMIT ? <p className="mt-2 px-1 text-xs text-ink-muted">{t('expert.changes.more', { count: ordered.length - LIMIT })}</p> : null}
    </div>
  );
}

function Chip({ tone, children }: { tone: 'warning' | 'changed' | 'danger' | 'accent'; children: string }) {
  return (
    <span
      className={cx(
        'rounded-full px-2 py-0.5 font-medium tabular',
        tone === 'warning' && 'bg-warning-soft text-warning',
        tone === 'changed' && 'bg-changed-soft text-changed',
        tone === 'danger' && 'bg-danger-soft text-danger',
        tone === 'accent' && 'bg-accent-soft text-accent',
      )}
    >
      {children}
    </span>
  );
}
