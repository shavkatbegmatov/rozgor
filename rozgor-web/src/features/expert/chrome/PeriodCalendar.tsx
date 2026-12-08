/**
 * The picker's calendar: two consecutive years, earlier above, each with its four quarters, twelve
 * months and the whole year — so this year and the last are two clicks from the toolbar; ‹ › (or
 * PageUp/PageDown on the grid) move both by a year. It opens on the period's year and the one after
 * (never past this year). A row per quarter, the quarter first. Units wholly in the future cannot be
 * chosen; the one holding today is marked (`aria-current="date"`), the chosen one pressed, months and
 * quarters inside the period tinted.
 */
import { useState, type ButtonHTMLAttributes, type KeyboardEvent, type Ref } from 'react';
import { ChevronLeft, ChevronRight } from 'lucide-react';
import type { ExpertT } from '../i18n';
import { middleDay, monthStart, samePeriod, unitAt, withinPeriod, yearOf, type Period } from '../model/period';
import { monthLabel, periodTitle } from '../model/periodLabel';
import { samePos, type Pos } from '../model/rove';
import { IconButton } from '../ui/primitives';
import { cx } from '../ui/cx';
import { useRove } from '../ui/useRove';

/** Column 0: the quarters; columns 1–3: their months. Rows 0–3: the earlier year, 4–7: the later. */
const LENGTHS = [8, 8, 8, 8] as const;
const COLS = [0, 1, 2, 3] as const;
const ROWS = [0, 1, 2, 3, 4, 5, 6, 7] as const;
const POSITIONS: readonly Pos[] = ROWS.flatMap((row) => COLS.map((col) => ({ col, row })));

export function PeriodCalendar({
  t,
  period,
  today,
  onPick,
  autoFocus,
}: {
  t: ExpertT;
  period: Period;
  today: string;
  onPick: (p: Period) => void;
  /** The chosen unit is where focus goes when the picker opens. */
  autoFocus: boolean;
}) {
  const thisYear = yearOf(today);
  /** The later of the two years shown. */
  const [later, setLater] = useState(() => Math.min(yearOf(middleDay(period)) + 1, thisYear));
  const years = [later - 1, later] as const;
  const unitOf = ({ col, row }: Pos) => {
    const year = years[Math.floor(row / 4)]!;
    const quarter = row % 4;
    return col === 0 ? unitAt('quarter', monthStart(year, quarter * 3 + 1)) : unitAt('month', monthStart(year, quarter * 3 + col));
  };
  const open = (p: Pos) => unitOf(p).from <= today;
  const chosen = POSITIONS.find((p) => samePeriod(unitOf(p), period)) ?? null;
  const cell = useRove(LENGTHS, open, chosen);
  const shift = (by: number) => setLater((y) => Math.min(y + by, thisYear));
  const initial = (yes: boolean) => (autoFocus && yes ? '' : undefined);

  return (
    <section aria-label={t('expert.period.calendar')}>
      <div className="mb-1 flex items-center gap-1">
        <IconButton label={t('expert.period.prevYear')} className="size-7" onClick={() => shift(-1)}>
          <ChevronLeft className="size-4" aria-hidden="true" />
        </IconButton>
        <span className="min-w-24 text-center text-sm font-semibold tabular" aria-live="polite">
          {t('expert.range', { from: years[0], to: years[1] })}
        </span>
        <IconButton label={t('expert.period.nextYear')} className="size-7" aria-disabled={later >= thisYear || undefined} onClick={() => shift(1)}>
          <ChevronRight className="size-4" aria-hidden="true" />
        </IconButton>
      </div>
      {years.map((year, block) => {
        const whole = unitAt('year', monthStart(year, 1));
        return (
          // Keyed by place, not year: a year step keeps every cell (and the focus) where it is.
          <div key={block} role="group" aria-label={String(year)} className="mt-2">
            <div className="mb-0.5 flex items-center justify-between">
              <span className="pl-1.5 text-xs font-semibold text-ink-muted tabular" aria-hidden="true">
                {year}
              </span>
              <UnitButton
                unit={whole}
                period={period}
                today={today}
                onPick={onPick}
                label={t('expert.period.wholeYear')}
                year={year}
                title={periodTitle(t, whole)}
                data-initial={initial(samePeriod(whole, period))}
                className="px-2"
              />
            </div>
            <div className="grid grid-cols-[auto_repeat(3,1fr)] gap-0.5">
              {POSITIONS.slice(block * 16, block * 16 + 16).map((pos) => {
                const rove = cell(pos);
                const quarter = pos.row % 4;
                return (
                  <UnitButton
                    key={`${pos.col}:${pos.row}`}
                    {...rove}
                    onKeyDown={(e: KeyboardEvent) => {
                      if (e.key !== 'PageUp' && e.key !== 'PageDown') return rove.onKeyDown(e);
                      e.preventDefault();
                      shift(e.key === 'PageUp' ? -1 : 1);
                    }}
                    unit={unitOf(pos)}
                    period={period}
                    today={today}
                    onPick={onPick}
                    quarter={pos.col === 0}
                    label={pos.col === 0 ? t('expert.period.quarterShort', { quarter: quarter + 1 }) : monthLabel(t, quarter * 3 + pos.col)}
                    year={year}
                    data-initial={initial(chosen !== null && samePos(chosen, pos))}
                  />
                );
              })}
            </div>
          </div>
        );
      })}
    </section>
  );
}

type UnitButtonProps = Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'onClick' | 'children'> & {
  /** What the cell shows; its name adds the year ("Mart 2025"), which the block's heading shows. */
  label: string;
  year: number;
  unit: Period;
  period: Period;
  today: string;
  onPick: (p: Period) => void;
  /** A quarter's cell: quieter than the months beside it. */
  quarter?: boolean;
  ref?: Ref<HTMLButtonElement>;
  'data-initial'?: string;
};

function UnitButton({ label, year, unit, period, today, onPick, quarter, className, ...rest }: UnitButtonProps) {
  const future = unit.from > today;
  const chosen = samePeriod(unit, period);
  const inside = !chosen && withinPeriod(unit, period);
  const current = unit.from <= today && today <= unit.to;
  return (
    <button
      type="button"
      aria-label={`${label} ${year}`}
      aria-pressed={chosen}
      aria-current={current ? 'date' : undefined}
      aria-disabled={future || undefined}
      onClick={() => !future && onPick(unit)}
      className={cx(
        'h-7 rounded-md px-1.5 text-[0.8125rem] whitespace-nowrap tabular transition-colors',
        future
          ? 'cursor-default text-ink-muted opacity-40'
          : chosen
            ? 'bg-accent font-semibold text-accent-ink'
            : cx(inside ? 'bg-selected' : 'hover:bg-hover', current ? 'font-semibold text-accent' : quarter ? 'text-ink-muted' : 'text-ink'),
        className,
      )}
      {...rest}
    >
      {label}
    </button>
  );
}
