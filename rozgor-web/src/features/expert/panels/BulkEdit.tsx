/**
 * Several rows at once: set a category, account or member, move dates, rewrite notes, delete or
 * restore, or drop their changes. A row that cannot take a value is left out and counted by reason
 * (an expense category never lands on income, an account only within its currency). Every action is
 * one undo step, and the screen's toast after it offers Undo.
 *
 * Before anything is applied, each row of the panel says how many rows its value would change
 * ("233 ta qatorga qoʻllanadi") — computed by `onPreview`, which builds the step without applying it.
 * A picked value is cleared once applied: the next Apply needs a fresh, visible pick.
 */
import { useId, useState } from 'react';
import { Merge, RotateCcw, Trash2, Undo2, X } from 'lucide-react';
import type { Built, NoteMode, SkipReason } from '../model/draft';
import { formatDayInput, parseDateInput } from '../model/parse';
import type { ExpertT } from '../i18n';
import { Combobox, type ChoiceItem } from '../ui/Combobox';
import { Btn, Choice, IconButton, inputClass, labelClass } from '../ui/primitives';
import { cx } from '../ui/cx';

export type BulkAction =
  | { kind: 'category' | 'account' | 'member'; value: number }
  | { kind: 'date'; day: string }
  | { kind: 'shift'; days: number }
  | { kind: 'note'; mode: NoteMode; text: string; find: string }
  | { kind: 'delete' }
  | { kind: 'revert' };

type Result = { applied: number; skipped: Built['skipped'] } | null;

export function BulkEdit({
  t,
  count,
  today,
  categories,
  accounts,
  members,
  allDeleted,
  anyChanged,
  locked,
  onRun,
  onPreview,
  onClear,
  mergeBlock,
  onMerge,
}: {
  t: ExpertT;
  count: number;
  today: string;
  categories: readonly ChoiceItem[];
  accounts: readonly ChoiceItem[];
  members: readonly ChoiceItem[];
  allDeleted: boolean;
  anyChanged: boolean;
  locked: boolean;
  onRun: (action: BulkAction) => Built;
  /** The same step, built but not applied: what Apply would do now. */
  onPreview: (action: BulkAction) => Built;
  onClear: () => void;
  /** "Birlashtirish…": the reason it cannot run (null: it can). */
  mergeBlock: string | null;
  onMerge: () => void;
}) {
  const [result, setResult] = useState<Result>(null);
  const run = (action: BulkAction) => {
    const built = onRun(action);
    setResult({ applied: built.proposal ? built.applied : 0, skipped: built.skipped });
  };
  return (
    <div className="space-y-5 p-4">
      <div className="flex items-center gap-2">
        <p className="min-w-0 flex-1 text-base font-semibold">{t('expert.bulk.title', { count })}</p>
        <IconButton label={t('expert.bulk.clear')} onClick={onClear}>
          <X className="size-4" aria-hidden="true" />
        </IconButton>
      </div>

      {result ? <ResultNote t={t} result={result} onDismiss={() => setResult(null)} /> : null}

      {(
        [
          ['category', categories, t('expert.bulk.categoryHint')],
          ['account', accounts, t('expert.bulk.accountHint')],
          ['member', members, undefined],
        ] as const
      ).map(([kind, items, hint]) => (
        <PickRow
          key={kind}
          t={t}
          label={t(`expert.bulk.${kind}`)}
          hint={hint}
          items={items}
          locked={locked}
          preview={(value) => onPreview({ kind, value })}
          onApply={(value) => run({ kind, value })}
        />
      ))}
      <DateRow t={t} today={today} locked={locked} onRun={run} onPreview={onPreview} />
      <NoteRow t={t} locked={locked} onRun={run} onPreview={onPreview} />

      <div className="flex flex-wrap gap-2 border-t border-line pt-4">
        <Btn
          variant={allDeleted ? 'secondary' : 'danger'}
          icon={allDeleted ? <RotateCcw className="size-4" aria-hidden="true" /> : <Trash2 className="size-4" aria-hidden="true" />}
          disabled={locked}
          onClick={() => run({ kind: 'delete' })}
        >
          {allDeleted ? t('expert.bulk.restore') : t('expert.bulk.delete')}
        </Btn>
        {anyChanged ? (
          <Btn icon={<Undo2 className="size-4" aria-hidden="true" />} disabled={locked} onClick={() => run({ kind: 'revert' })}>
            {t('expert.bulk.revert')}
          </Btn>
        ) : null}
        <Btn icon={<Merge className="size-4" aria-hidden="true" />} disabled={locked || mergeBlock !== null} title={mergeBlock ?? undefined} onClick={onMerge}>
          {t('expert.tools.merge.open')}
        </Btn>
        {mergeBlock ? <p className="w-full text-xs text-ink-muted">{mergeBlock}</p> : null}
      </div>
    </div>
  );
}

function ResultNote({ t, result, onDismiss }: { t: ExpertT; result: NonNullable<Result>; onDismiss: () => void }) {
  const skipped = Object.entries(result.skipped) as [SkipReason, number][];
  return (
    <div role="status" className={cx('relative rounded-xl border p-3 pr-9 text-[0.8125rem]', skipped.length > 0 ? 'border-warning/40 bg-warning-soft' : 'border-line bg-surface-muted')}>
      <p className="font-medium">{result.applied > 0 ? t('expert.bulk.applied', { count: result.applied }) : t('expert.bulk.nothing')}</p>
      {skipped.length > 0 ? (
        <>
          <p className="mt-1 text-ink-muted">{t('expert.bulk.skipped', { count: skipped.reduce((n, [, c]) => n + c, 0) })}</p>
          <ul className="mt-1 list-disc space-y-0.5 pl-5">
            {skipped.map(([reason, n]) => (
              <li key={reason}>{t('expert.bulk.skipLine', { reason: t(`expert.err.${reason}`, { max: 500 }), count: n })}</li>
            ))}
          </ul>
        </>
      ) : null}
      <IconButton label={t('expert.dismiss')} className="absolute top-1.5 right-1.5 size-6" onClick={onDismiss}>
        <X className="size-3.5" aria-hidden="true" />
      </IconButton>
    </div>
  );
}

/** What Apply would do now: "N ta qatorga qoʻllanadi", and how many rows it leaves out. */
function WillApply({ t, id, built }: { t: ExpertT; id: string; built: Built | null }) {
  if (!built) return null;
  const applied = built.proposal ? built.applied : 0;
  const skipped = Object.values(built.skipped).reduce((n, c) => n + (c ?? 0), 0);
  return (
    <p id={id} className={cx('mt-1 text-xs font-medium', applied > 0 ? 'text-ink' : 'text-warning')}>
      {applied > 0 ? t('expert.bulk.willApply', { count: applied }) : t('expert.bulk.willNothing')}
      {skipped > 0 ? ` ${t('expert.bulk.willSkip', { count: skipped })}` : null}
    </p>
  );
}

const changes = (built: Built | null) => (built?.proposal ? built.applied : 0);

function PickRow({
  t,
  label,
  hint,
  items,
  locked,
  preview,
  onApply,
}: {
  t: ExpertT;
  label: string;
  hint?: string;
  items: readonly ChoiceItem[];
  locked: boolean;
  preview: (value: number) => Built;
  onApply: (value: number) => void;
}) {
  const [value, setValue] = useState<number | null>(null);
  const id = useId();
  const built = value !== null && !locked ? preview(value) : null;
  return (
    <div>
      <span className={labelClass}>{label}</span>
      <div className="flex gap-2">
        <Combobox label={label} items={items} value={value} onPick={setValue} placeholder={t('expert.bulk.choose')} noMatches={t('expert.grid.noMatches')} pickOne={t('expert.combo.pickOne')} className="min-w-0 flex-1" disabled={locked} />
        <Btn
          disabled={changes(built) === 0}
          aria-describedby={built ? id : undefined}
          onClick={() => {
            if (value === null) return;
            onApply(value);
            setValue(null);
          }}
        >
          {t('expert.bulk.apply')}
        </Btn>
      </div>
      <WillApply t={t} id={id} built={built} />
      {hint ? <p className="mt-1 text-xs text-ink-muted">{hint}</p> : null}
    </div>
  );
}

function DateRow({ t, today, locked, onRun, onPreview }: { t: ExpertT; today: string; locked: boolean; onRun: (a: BulkAction) => void; onPreview: (a: BulkAction) => Built }) {
  const [mode, setMode] = useState<'set' | 'shift'>('set');
  const [text, setText] = useState('');
  const [days, setDays] = useState('1');
  const [error, setError] = useState<string | null>(null);
  const id = useId();
  const action = ((): BulkAction | null => {
    if (mode === 'set') {
      const day = parseDateInput(text, today);
      return day ? { kind: 'date', day } : null;
    }
    const n = Number(days);
    return Number.isInteger(n) && n !== 0 && Math.abs(n) <= 366 ? { kind: 'shift', days: n } : null;
  })();
  const built = action && !locked ? onPreview(action) : null;
  const apply = () => {
    // Enter in the field is the button too: nothing while a save is on its way.
    if (locked) return;
    if (!action) return setError(t(mode === 'set' ? 'expert.err.date' : 'expert.err.invalid'));
    if (changes(built) === 0) return;
    onRun(action);
  };
  return (
    <div>
      <span className={labelClass}>{t('expert.bulk.date')}</span>
      <Choice
        label={t('expert.bulk.date')}
        value={mode}
        onChange={(m) => {
          setMode(m);
          setError(null);
        }}
        options={[
          { value: 'set', label: t('expert.bulk.date.set') },
          { value: 'shift', label: t('expert.bulk.date.shift') },
        ]}
      />
      <div className="mt-2 flex items-center gap-2">
        {mode === 'set' ? (
          <input
            aria-label={t('expert.bulk.date.set')}
            placeholder={formatDayInput(today)}
            value={text}
            onChange={(e) => {
              setText(e.target.value);
              setError(null);
            }}
            onKeyDown={(e) => e.key === 'Enter' && apply()}
            className={cx(inputClass, 'tabular', error && 'border-danger')}
          />
        ) : (
          <label className="flex min-w-0 flex-1 items-center gap-2">
            <input
              aria-label={t('expert.bulk.date.shift')}
              type="number"
              step={1}
              value={days}
              onChange={(e) => {
                setDays(e.target.value);
                setError(null);
              }}
              onKeyDown={(e) => e.key === 'Enter' && apply()}
              className={cx(inputClass, 'w-24 text-right tabular', error && 'border-danger')}
            />
            <span className="text-sm text-ink-muted">{t('expert.bulk.days')}</span>
          </label>
        )}
        <Btn disabled={locked || (built !== null && changes(built) === 0)} aria-describedby={built ? id : undefined} onClick={apply}>
          {t('expert.bulk.apply')}
        </Btn>
      </div>
      {error ? (
        <p role="alert" className="mt-1 text-xs text-danger">
          {error}
        </p>
      ) : (
        <WillApply t={t} id={id} built={built} />
      )}
    </div>
  );
}

function NoteRow({ t, locked, onRun, onPreview }: { t: ExpertT; locked: boolean; onRun: (a: BulkAction) => void; onPreview: (a: BulkAction) => Built }) {
  const [mode, setMode] = useState<NoteMode>('append');
  const [text, setText] = useState('');
  const [find, setFind] = useState('');
  const id = useId();
  const action: BulkAction = { kind: 'note', mode, text: text.trim(), find };
  const ready = !locked && (mode === 'findReplace' ? !!find : mode === 'replace' || !!text.trim());
  const built = ready ? onPreview(action) : null;
  const disabled = !ready || changes(built) === 0;
  const apply = () => onRun(action);
  return (
    <div>
      <span className={labelClass}>{t('expert.bulk.note')}</span>
      <Choice
        label={t('expert.bulk.note')}
        value={mode}
        onChange={setMode}
        options={(['append', 'prepend', 'replace', 'findReplace'] as const).map((m) => ({ value: m, label: t(`expert.bulk.note.${m}`) }))}
      />
      <div className="mt-2 space-y-2">
        {mode === 'findReplace' ? (
          <input aria-label={t('expert.bulk.find')} placeholder={t('expert.bulk.find')} value={find} onChange={(e) => setFind(e.target.value)} className={inputClass} />
        ) : null}
        <div className="flex gap-2">
          <input
            aria-label={mode === 'findReplace' ? t('expert.bulk.replaceWith') : t('expert.bulk.text')}
            placeholder={mode === 'findReplace' ? t('expert.bulk.replaceWith') : t('expert.bulk.text')}
            value={text}
            maxLength={500}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && !disabled && apply()}
            className={inputClass}
          />
          <Btn disabled={disabled} aria-describedby={built ? id : undefined} onClick={apply}>
            {t('expert.bulk.apply')}
          </Btn>
        </div>
        <WillApply t={t} id={id} built={built} />
      </div>
    </div>
  );
}
