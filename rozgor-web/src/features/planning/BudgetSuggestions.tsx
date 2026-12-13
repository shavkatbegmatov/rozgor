import { useId, useRef, useState } from 'react';
import { CircleCheck, Pencil, PiggyBank } from 'lucide-react';
import { iconButton } from '../../app/navigation';
import { formatMonth, monthName } from '../../lib/dateLabels';
import type { YearMonth } from '../../lib/dates';
import { formatMoney, roundToWhole } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { CategoryIcon } from '../../ui/CategoryIcon';
import { Section } from '../../ui/Section';
import { useCurrentHousehold } from '../households/current';
import { useBudgetWriter } from './api';
import { budgetBodies, createInTurn, dealtWith, miniBars, selectedRows, stillOffered, type BulkResult, type SuggestionRow } from './budgetSuggest';
import { planErrorKey } from './errors';
import { usePt, type PT } from './i18n';

type Run = { phase: 'idle' } | { phase: 'running'; done: number; total: number } | { phase: 'finished'; result: BulkResult };

/**
 * «Tarixdan taklif» on the Budgets screen (current month, managers only): one row per offered
 * suggestion, all ticked at first, and «Tanlanganlarni qoʻyish (N)», which sets the ticked ones one by
 * one with createBudget. What to offer and how comes from budgetSuggest.ts.
 *
 * The screen keeps this mounted at one place whether or not budgets exist yet, so a run and its result
 * survive the switch from the empty state to the lists; with nothing offered and nothing to report it
 * renders nothing. A run neither invalidates per budget nor waits for the lists: it refreshes them once
 * at the end.
 */
export function BudgetSuggestions({
  offered,
  basis,
  now,
  onAdjust,
}: {
  offered: readonly SuggestionRow[];
  /** The three months the suggestions come from (null: unreadable — the months are not named). */
  basis: readonly [YearMonth, YearMonth, YearMonth] | null;
  now: YearMonth;
  onAdjust: (row: SuggestionRow) => void;
}) {
  const { t } = usePt();
  const { haptic } = useShell();
  const { household } = useCurrentHousehold();
  const writer = useBudgetWriter(household.id);
  // Unticked keys, not ticked ones: a row offered later starts ticked, a row gone needs no cleanup.
  const [unticked, setUnticked] = useState<ReadonlySet<string>>(() => new Set());
  const [run, setRun] = useState<Run>({ phase: 'idle' });
  // A second tap while a run is on its way must not start another one.
  const busy = useRef(false);
  // Rows a run has dealt with leave at once, not when the lists are back: a quick second tap must not
  // send them again. Forgotten as soon as the server stops offering them (stillOffered).
  const [dealt, setDealt] = useState<ReadonlySet<string>>(() => new Set());
  const [seen, setSeen] = useState(offered);
  if (seen !== offered) {
    setSeen(offered);
    setDealt((prev) => stillOffered(prev, offered));
  }

  const rows = dealt.size === 0 ? offered : offered.filter((r) => !dealt.has(r.key));
  const selected = selectedRows(rows, unticked);
  const running = run.phase === 'running';
  if (rows.length === 0 && run.phase === 'idle') return null;

  const toggle = (key: string, ticked: boolean) => {
    setUnticked((prev) => {
      const next = new Set(prev);
      if (ticked) next.delete(key);
      else next.add(key);
      return next;
    });
    if (run.phase === 'finished') setRun({ phase: 'idle' });
  };

  const apply = async () => {
    if (busy.current || selected.length === 0) return;
    busy.current = true;
    const sending = selected;
    setRun({ phase: 'running', done: 0, total: sending.length });
    try {
      const result = await createInTurn(budgetBodies(sending), writer.create, (done) => setRun({ phase: 'running', done, total: sending.length }));
      const done = dealtWith(sending, result);
      setDealt((prev) => new Set([...prev, ...done]));
      setRun({ phase: 'finished', result });
      haptic(result.stopped ? 'error' : 'success');
    } finally {
      busy.current = false;
      // Once, at the end: what was created (or found set already) joins the lists.
      void writer.refresh();
    }
  };

  const multiCurrency = new Set(rows.map((r) => r.currency)).size > 1;
  const basisText = basis
    ? t('budget.suggest.basis', { from: monthName(t, basis[0].month), to: monthName(t, basis[2].month) })
    : t('budget.suggest.basisPlain');
  const result = run.phase === 'finished' ? run.result : null;

  return (
    <Section title={t('budget.suggest.title')}>
      {rows.length > 0 ? (
        <>
          <p className="px-4 pt-3 pb-2.5 text-[13px] text-ink-muted">{basisText}</p>
          <ul className="border-t border-line">
            {rows.map((row) => (
              <SuggestionItem
                key={row.key}
                row={row}
                name={rowName(t, row, multiCurrency)}
                basis={basis}
                now={now}
                ticked={!unticked.has(row.key)}
                disabled={running}
                onToggle={(ticked) => toggle(row.key, ticked)}
                onAdjust={() => onAdjust(row)}
              />
            ))}
          </ul>
          <div className="border-t border-line p-3">
            <Button block loading={running} disabled={selected.length === 0} onClick={() => void apply()}>
              {t('budget.suggest.apply', { count: selected.length })}
            </Button>
          </div>
        </>
      ) : null}
      <div className={running || result ? `flex flex-col gap-1 px-4 pb-3 text-[14px] ${rows.length > 0 ? '' : 'pt-3'}` : ''}>
        {/* One live region for the progress and the outcome: it stays in place, so each change is announced. */}
        <div role="status" className="flex flex-col gap-1">
          {running ? <p className="text-ink-muted tabular">{t('budget.suggest.progress', { done: run.done, total: run.total })}</p> : null}
          {result && result.created > 0 ? (
            <p className="flex items-start gap-2 text-ink">
              <CircleCheck size={18} className="mt-px shrink-0 text-positive" aria-hidden="true" />
              {t('budget.suggest.created', { count: result.created })}
            </p>
          ) : null}
          {result && result.skipped > 0 ? <p className="text-ink-muted">{t('budget.suggest.skipped', { count: result.skipped })}</p> : null}
        </div>
        {result?.stopped ? (
          <p role="alert" className="text-danger">
            {t(planErrorKey(result.stopped.error, 'budget'))}
          </p>
        ) : null}
      </div>
    </Section>
  );
}

function rowName(t: PT, row: SuggestionRow, withCurrency: boolean): string {
  const name = row.name ?? t('budget.overall');
  return withCurrency ? `${name} · ${row.currency}` : name;
}

/**
 * One suggestion: the whole row (but the pencil) ticks it; the three months as small bars with their
 * amounts in words for a screen reader, the usual (average) amount, and the suggested limit.
 */
function SuggestionItem({
  row,
  name,
  basis,
  now,
  ticked,
  disabled,
  onToggle,
  onAdjust,
}: {
  row: SuggestionRow;
  name: string;
  basis: readonly [YearMonth, YearMonth, YearMonth] | null;
  now: YearMonth;
  ticked: boolean;
  disabled: boolean;
  onToggle: (ticked: boolean) => void;
  onAdjust: () => void;
}) {
  const { t } = usePt();
  const detailsId = useId();
  const money = (v: bigint) => formatMoney(v, row.currency);
  const months = row.months.map((amount, i) => (basis ? t('budget.suggest.month', { month: formatMonth(t, basis[i]!, now), amount: money(amount) }) : money(amount)));
  const bars = miniBars(row.months);
  return (
    <li className="flex items-center border-line [&+&]:border-t" data-ticked={ticked}>
      <label className="flex min-h-14 min-w-0 flex-1 cursor-pointer items-center gap-3 py-2.5 pr-1 pl-4 hover:bg-surface-muted has-disabled:cursor-default">
        <input
          type="checkbox"
          checked={ticked}
          disabled={disabled}
          onChange={(e) => onToggle(e.target.checked)}
          aria-label={t('budget.suggest.item', { name, amount: money(row.suggested) })}
          // Two parts, so the months and the average are read as two sentences.
          aria-describedby={`${detailsId}m ${detailsId}u`}
          className="size-5 shrink-0 accent-[var(--accent)]"
        />
        <span className="inline-flex size-9 shrink-0 items-center justify-center rounded-full bg-surface-muted text-ink-muted">
          {row.category ? <CategoryIcon icon={row.category.icon} size={18} /> : <PiggyBank size={18} aria-hidden="true" />}
        </span>
        {/* Name, limit and the months on three lines: a phone has no room for a name and an amount side by side. */}
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className={`truncate font-medium ${ticked ? '' : 'text-ink-muted'}`}>{name}</span>
          <span className={`truncate text-[17px] font-semibold tabular ${ticked ? 'text-ink' : 'text-ink-muted line-through decoration-ink-muted/60'}`}>{money(row.suggested)}</span>
          <span className="flex min-w-0 items-center gap-2 text-[13px] text-ink-muted">
            <span aria-hidden="true" title={months.join('\n')} className="flex h-4 shrink-0 items-end gap-[3px]">
              {bars.map((height, i) => (
                <span key={i} className="relative h-full w-[5px] overflow-hidden rounded-[2px] bg-line">
                  <span className={`absolute inset-x-0 bottom-0 rounded-[2px] ${ticked ? 'bg-accent' : 'bg-ink-muted'}`} style={{ height: `${height}%` }} />
                </span>
              ))}
            </span>
            <span id={`${detailsId}m`} className="sr-only">{`${months.join(', ')}.`}</span>
            <span id={`${detailsId}u`} className="min-w-0 truncate tabular">
              {t('budget.suggest.usual', { amount: money(roundToWhole(row.usual, row.currency)) })}
            </span>
          </span>
        </span>
      </label>
      <button type="button" className={`${iconButton} mr-1 shrink-0 disabled:opacity-40`} aria-label={t('budget.suggest.adjust', { name })} disabled={disabled} onClick={onAdjust}>
        <Pencil size={18} aria-hidden="true" />
      </button>
    </li>
  );
}
