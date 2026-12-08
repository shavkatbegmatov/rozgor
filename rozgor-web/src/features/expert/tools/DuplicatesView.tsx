/**
 * "Dublikatlar": the groups the scan found, strong ones first, each explained in words. Opening a group
 * narrows the grid to its rows and shows them side by side, the fields that differ highlighted, with
 * the suggested row to keep. "Bittasini qoldirish" stages the others for deletion (one undo); "Dublikat
 * emas" hides the group until the app is closed; the strong groups can be staged at once after a
 * confirmation that says how many rows.
 */
import { useState } from 'react';
import { ChevronLeft, ChevronRight, Lock } from 'lucide-react';
import { dayKey } from '../../../lib/dates';
import { formatDay } from '../../../lib/dateLabels';
import type { GridRow } from '../model/draft';
import type { RowKey } from '../model/types';
import { cellText, type FormatContext } from '../table/format';
import type { ExpertT } from '../i18n';
import { Dialog } from '../ui/Dialog';
import { Btn, Checkbox, Choice } from '../ui/primitives';
import { cx } from '../ui/cx';
import { keepOnly, type DupField, type DupGroup, type DupOptions, type DupReason } from './duplicates';

export function DuplicatesView({
  t,
  fmt,
  today,
  groups,
  rowByKey,
  options,
  selected,
  locked,
  onOptions,
  onSelect,
  onKeepOne,
  onDismiss,
  onApplyStrong,
  onJump,
  onBack,
}: {
  t: ExpertT;
  fmt: FormatContext;
  today: string;
  groups: readonly DupGroup[];
  rowByKey: ReadonlyMap<RowKey, GridRow>;
  options: DupOptions;
  selected: string | null;
  locked: boolean;
  onOptions: (options: DupOptions) => void;
  onSelect: (group: DupGroup | null) => void;
  onKeepOne: (group: DupGroup, keeper: RowKey) => void;
  onDismiss: (group: DupGroup) => void;
  onApplyStrong: (groups: readonly DupGroup[]) => void;
  onJump: (key: RowKey) => void;
  onBack: () => void;
}) {
  const [confirming, setConfirming] = useState(false);
  const strong = groups.filter((g) => g.strong && g.removable.length > 0);
  const strongRows = strong.reduce((n, g) => n + g.removable.length, 0);
  return (
    <div className="flex min-h-full flex-col">
      <Back t={t} onBack={onBack} title={t('expert.tools.dup.title')} />
      <div className="space-y-2.5 border-b border-line p-4">
        <Choice
          label={t('expert.dup.dayLabel')}
          value={options.window === 1 ? 'window' : 'day'}
          options={[
            { value: 'day', label: t('expert.dup.sameDay') },
            { value: 'window', label: t('expert.dup.window') },
          ]}
          onChange={(v) => onOptions({ ...options, window: v === 'window' ? 1 : 0 })}
        />
        <label className="flex items-center gap-2 text-[0.8125rem]">
          <Checkbox checked={options.sameCategory} onChange={(e) => onOptions({ ...options, sameCategory: e.target.checked })} />
          {t('expert.dup.sameCategory')}
        </label>
        <label className="flex items-center gap-2 text-[0.8125rem]">
          <Checkbox checked={options.ignoreAccount} onChange={(e) => onOptions({ ...options, ignoreAccount: e.target.checked })} />
          {t('expert.dup.ignoreAccount')}
        </label>
      </div>

      {groups.length === 0 ? (
        <div className="p-4 text-sm">
          <p className="font-medium">{t('expert.dup.none')}</p>
          <p className="mt-1 text-[0.8125rem] text-ink-muted">{t('expert.dup.noneHint')}</p>
        </div>
      ) : (
        <>
          <div className="flex flex-wrap items-center gap-2 px-4 pt-3 pb-1">
            <p className="flex-1 text-[0.8125rem] text-ink-muted" role="status">
              {t('expert.dup.summary', { count: groups.length, strong: groups.filter((g) => g.strong).length })}
            </p>
            {strong.length > 0 ? (
              <Btn size="sm" onClick={() => setConfirming(true)} disabled={locked}>
                {t('expert.dup.applyStrong', { count: strong.length })}
              </Btn>
            ) : null}
          </div>
          <ul className="space-y-2 p-3">
            {groups.map((group) => (
              <li key={group.id}>
                <GroupCard
                  t={t}
                  fmt={fmt}
                  today={today}
                  group={group}
                  rowByKey={rowByKey}
                  open={group.id === selected}
                  locked={locked}
                  onToggle={() => onSelect(group.id === selected ? null : group)}
                  onKeepOne={(keeper) => onKeepOne(group, keeper)}
                  onDismiss={() => onDismiss(group)}
                  onJump={onJump}
                />
              </li>
            ))}
          </ul>
        </>
      )}

      <Dialog
        open={confirming}
        title={t('expert.dup.confirm.title')}
        onClose={() => setConfirming(false)}
        closeLabel={t('expert.dismiss')}
        footer={
          <>
            <Btn onClick={() => setConfirming(false)}>{t('common.cancel')}</Btn>
            <Btn
              variant="danger"
              data-autofocus
              onClick={() => {
                setConfirming(false);
                onApplyStrong(strong);
              }}
            >
              {t('expert.dup.confirm.ok')}
            </Btn>
          </>
        }
      >
        <p>{t('expert.dup.confirm.body', { groups: strong.length, rows: strongRows })}</p>
      </Dialog>
    </div>
  );
}

export function Back({ t, title, onBack }: { t: ExpertT; title: string; onBack: () => void }) {
  return (
    <div className="flex items-center gap-1 border-b border-line px-2 py-1.5">
      <button
        type="button"
        onClick={onBack}
        className="inline-flex h-7 shrink-0 items-center gap-1 rounded-md px-1.5 text-[0.8125rem] whitespace-nowrap text-ink-muted hover:bg-hover hover:text-ink"
      >
        <ChevronLeft className="size-4" aria-hidden="true" />
        {t('expert.tools.back')}
      </button>
      <h3 className="ml-1 min-w-0 truncate text-sm font-semibold" title={title}>
        {title}
      </h3>
    </div>
  );
}

function reasonText(t: ExpertT, reason: DupReason): string {
  switch (reason.kind) {
    case 'same_note':
      return t('expert.dup.reason.same_note');
    case 'bot_and_app':
      return t('expert.dup.reason.bot_and_app', { minutes: reason.minutes });
    case 'basics':
      return t('expert.dup.reason.basics');
  }
}

function fieldText(field: DupField, row: GridRow, fmt: FormatContext): string {
  if (field === 'source') return fmt.t(`expert.source.${row.tx.source}`);
  return cellText(field, row.tx, fmt, row.isNew);
}

function GroupCard({
  t,
  fmt,
  today,
  group,
  rowByKey,
  open,
  locked,
  onToggle,
  onKeepOne,
  onDismiss,
  onJump,
}: {
  t: ExpertT;
  fmt: FormatContext;
  today: string;
  group: DupGroup;
  rowByKey: ReadonlyMap<RowKey, GridRow>;
  open: boolean;
  locked: boolean;
  onToggle: () => void;
  onKeepOne: (keeper: RowKey) => void;
  onDismiss: () => void;
  onJump: (key: RowKey) => void;
}) {
  const rows = group.keys.map((k) => rowByKey.get(k)).filter((r): r is GridRow => !!r);
  const [keeper, setKeeper] = useState<RowKey>(group.keeper);
  const first = rows[0];
  if (!first) return null;
  const amount = cellText('amount', first.tx, fmt);
  const date = formatDay(t, dayKey(first.tx.occurredAt, fmt.timezone), today);
  const fields: DupField[] = (['date', 'time', 'category', 'account', 'toAccount', 'member', 'note', 'source', 'createdBy'] as const).filter((f) =>
    f === 'category' ? first.tx.type !== 'transfer' : f === 'toAccount' ? first.tx.type === 'transfer' : true,
  );
  const removing = keepOnly(group, keeper).length;
  return (
    <div className={cx('rounded-xl border', open ? 'border-accent/50 bg-surface' : 'border-line bg-surface')}>
      <button type="button" onClick={onToggle} aria-expanded={open} className="flex w-full items-start gap-2 rounded-xl p-2.5 text-left hover:bg-hover" aria-label={t('expert.dup.open', { amount, date })}>
        <ChevronRight className={cx('mt-0.5 size-4 shrink-0 text-ink-muted transition-transform', open && 'rotate-90')} aria-hidden="true" />
        <span className="min-w-0 flex-1">
          <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span className="font-semibold tabular">{amount}</span>
            <span className="text-[0.8125rem] text-ink-muted">{date}</span>
            <span className={cx('rounded-md px-1.5 text-[0.6875rem] leading-5 font-semibold', group.strong ? 'bg-warning-soft text-warning' : 'bg-surface-muted text-ink-muted')}>
              {group.strong ? t('expert.dup.strong') : t('expert.dup.weak')}
            </span>
            <span className="text-xs text-ink-muted">{t('expert.dup.rows', { count: group.keys.length })}</span>
          </span>
          <span className="mt-0.5 block text-[0.8125rem] text-ink-muted">{group.reasons.map((r) => reasonText(t, r)).join(' ')}</span>
        </span>
      </button>
      {open ? (
        <div className="border-t border-line p-2.5">
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-[0.8125rem]">
              <thead>
                <tr>
                  <th scope="col" className="w-0" />
                  {rows.map((row, i) => {
                    const isLocked = group.locked.includes(row.key);
                    return (
                      <th key={row.key} scope="col" className="min-w-28 px-1.5 pb-1.5 text-left align-bottom font-normal">
                        <button type="button" className="text-xs font-semibold text-link hover:underline" onClick={() => onJump(row.key)}>
                          {`#${i + 1}`}
                        </button>
                        {row.key === group.keeper ? (
                          <span className="ml-1.5 rounded bg-accent-soft px-1 text-[0.6875rem] font-semibold text-accent" title={t('expert.dup.suggestedHint')}>
                            {t('expert.dup.suggested')}
                          </span>
                        ) : null}
                        {isLocked ? (
                          <span className="ml-1.5 inline-flex items-center gap-0.5 text-[0.6875rem] text-ink-muted" title={t('expert.dup.lockedHint')}>
                            <Lock className="size-3" aria-hidden="true" />
                            {t('expert.dup.locked')}
                          </span>
                        ) : null}
                        <label className="mt-1 flex items-center gap-1.5 text-xs">
                          <input type="radio" name={`keep-${group.id}`} checked={keeper === row.key} onChange={() => setKeeper(row.key)} className="accent-[var(--accent)]" />
                          {t('expert.dup.keep')}
                        </label>
                      </th>
                    );
                  })}
                </tr>
              </thead>
              <tbody>
                {fields.map((field) => {
                  const differs = group.differs.includes(field);
                  return (
                    <tr key={field} className="border-t border-line/70 align-top">
                      <th scope="row" className="py-1 pr-2 text-left font-medium whitespace-nowrap text-ink-muted">
                        {t(`expert.col.${field}`)}
                        {differs ? <span className="sr-only">{` (${t('expert.dup.differs')})`}</span> : null}
                      </th>
                      {rows.map((row) => (
                        <td key={row.key} className={cx('px-1.5 py-1 break-words', differs && 'bg-changed-soft font-medium')}>
                          {fieldText(field, row, fmt) || '—'}
                        </td>
                      ))}
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
          <div className="mt-2.5 flex flex-wrap gap-2">
            <Btn size="sm" variant="danger" onClick={() => onKeepOne(keeper)} disabled={locked || removing === 0}>
              {t('expert.dup.keepOne')}
            </Btn>
            <Btn size="sm" onClick={onDismiss}>
              {t('expert.dup.dismiss')}
            </Btn>
          </div>
        </div>
      ) : null}
    </div>
  );
}
