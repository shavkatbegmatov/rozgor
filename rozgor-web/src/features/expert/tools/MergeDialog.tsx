/**
 * "Birlashtirish": several plain rows of one type and account into one. The kept row is fixed by rule
 * (the earliest saved, or among draft rows the first added) and named here; the user picks the date
 * (earliest, latest or another day), category, member and the joined, editable note. The total is the
 * sum, so the account's balance does not change.
 */
import { useState } from 'react';
import { dayKey, occurredAtForDay } from '../../../lib/dates';
import { formatDay } from '../../../lib/dateLabels';
import { formatMoney } from '../../../lib/money';
import type { GridRow } from '../model/draft';
import { MAX_NOTE, type RulesContext } from '../model/rules';
import { cellText, type FormatContext } from '../table/format';
import type { ExpertT } from '../i18n';
import { Combobox, type ChoiceItem } from '../ui/Combobox';
import { Dialog } from '../ui/Dialog';
import { Btn, Choice, inputClass, labelClass } from '../ui/primitives';
import { cx } from '../ui/cx';
import { checkMerge, joinNotes, mergeTotal, type MergePlan } from './splitMerge';

type DateChoice = 'earliest' | 'latest' | 'pick';

export function MergeDialog({
  t,
  fmt,
  today,
  rows,
  keeper,
  categories,
  members,
  ctx,
  onApply,
  onClose,
}: {
  t: ExpertT;
  fmt: FormatContext;
  today: string;
  rows: readonly GridRow[];
  keeper: GridRow;
  categories: readonly ChoiceItem[];
  members: readonly ChoiceItem[];
  ctx: Pick<RulesContext, 'category' | 'member' | 'now'>;
  onApply: (plan: MergePlan) => void;
  onClose: () => void;
}) {
  const kind = keeper.tx.type as 'expense' | 'income';
  const currency = keeper.tx.currency;
  const times = rows.map((r) => r.tx.occurredAt).sort((a, b) => Date.parse(a) - Date.parse(b));
  const [dateChoice, setDateChoice] = useState<DateChoice>('earliest');
  const [day, setDay] = useState(() => dayKey(times[0]!, fmt.timezone));
  const [categoryId, setCategoryId] = useState<number | null>(keeper.tx.categoryId);
  const [memberId, setMemberId] = useState<number>(keeper.tx.memberId ?? 0);
  const [note, setNote] = useState(() => joinNotes(rows, keeper));

  const occurredAt = dateChoice === 'earliest' ? times[0]! : dateChoice === 'latest' ? times[times.length - 1]! : day ? occurredAtForDay(day, fmt.timezone, ctx.now()) : '';
  const plan: MergePlan = { occurredAt, categoryId: categoryId ?? 0, memberId, note };
  const error = !occurredAt ? 'future' : checkMerge(kind, plan, ctx);
  const errorText =
    error === 'category' ? t('expert.merge.err.category') : error === 'member' ? t('expert.merge.err.member') : error === 'note' ? t('expert.err.too_long', { max: MAX_NOTE }) : error === 'future' ? t('expert.err.future') : null;
  const keeperLabel = `${formatDay(t, dayKey(keeper.tx.occurredAt, fmt.timezone), today)} ${cellText('time', keeper.tx, fmt)}, ${cellText('amount', keeper.tx, fmt)}`;

  return (
    <Dialog
      open
      size="lg"
      title={t('expert.merge.title', { count: rows.length })}
      onClose={onClose}
      closeLabel={t('expert.dismiss')}
      footer={
        <>
          <Btn onClick={onClose}>{t('common.cancel')}</Btn>
          <Btn variant="primary" data-autofocus disabled={error !== null} onClick={() => onApply(plan)}>
            {t('expert.merge.ok')}
          </Btn>
        </>
      }
    >
      <div className="space-y-4">
        <div>
          <p className="text-base font-semibold tabular">{t('expert.split.total', { amount: formatMoney(mergeTotal(rows), currency) })}</p>
          <p className="mt-1 rounded-lg bg-surface-muted px-3 py-2 text-[0.8125rem] text-ink-muted">{t('expert.merge.balanceNote')}</p>
          <p className="mt-2 text-[0.8125rem] text-ink-muted">
            <span className="font-medium text-ink tabular">{keeperLabel}</span>
            {' — '}
            {t('expert.merge.keeperHint')}
          </p>
        </div>

        <div>
          <span className={labelClass}>{t('expert.merge.date')}</span>
          <div className="flex flex-wrap items-center gap-2">
            <Choice
              label={t('expert.merge.date')}
              value={dateChoice}
              options={[
                { value: 'earliest', label: `${t('expert.merge.earliest')} · ${formatDay(t, dayKey(times[0]!, fmt.timezone), today)}` },
                { value: 'latest', label: `${t('expert.merge.latest')} · ${formatDay(t, dayKey(times[times.length - 1]!, fmt.timezone), today)}` },
                { value: 'pick', label: t('expert.merge.pick') },
              ]}
              onChange={setDateChoice}
            />
            {dateChoice === 'pick' ? <input type="date" aria-label={t('expert.merge.pick')} className={cx(inputClass, 'w-auto')} value={day} onChange={(e) => setDay(e.target.value)} /> : null}
          </div>
        </div>

        <div className="grid grid-cols-2 gap-3">
          <div>
            <span className={labelClass}>{t('expert.col.category')}</span>
            <Combobox label={t('expert.col.category')} items={categories} value={categoryId} onPick={setCategoryId} noMatches={t('expert.grid.noMatches')} pickOne={t('expert.combo.pickOne')} invalid={error === 'category'} />
          </div>
          <div>
            <span className={labelClass}>{t('expert.col.member')}</span>
            <Combobox label={t('expert.col.member')} items={members} value={memberId} onPick={setMemberId} noMatches={t('expert.grid.noMatches')} pickOne={t('expert.combo.pickOne')} invalid={error === 'member'} />
          </div>
        </div>

        <div>
          <label className={labelClass} htmlFor="merge-note">
            {t('expert.col.note')}
          </label>
          <textarea
            id="merge-note"
            rows={3}
            className={cx(inputClass, 'h-auto py-1.5', error === 'note' && 'border-danger')}
            value={note}
            onChange={(e) => setNote(e.target.value)}
          />
          <p className="mt-1 flex justify-between text-xs text-ink-muted">
            <span>{t('expert.merge.noteHint')}</span>
            <span className={cx('tabular', note.length > MAX_NOTE && 'text-danger')}>{`${note.length} / ${MAX_NOTE}`}</span>
          </p>
        </div>

        {errorText ? (
          <p className="text-[0.8125rem] text-danger" role="alert">
            {errorText}
          </p>
        ) : null}
      </div>
    </Dialog>
  );
}
