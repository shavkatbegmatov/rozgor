/**
 * The period picker (the toolbar's popover): what is shown and its length, the grain switch (zoom),
 * the presets in three columns (current unit · previous unit · recent days and months) over a custom
 * range, and the calendar beside them. Arrows move within each part, Tab between parts; focus starts
 * on the current choice. Focus moving elsewhere in the page closes it.
 */
import { useEffect, useRef, useState } from 'react';
import type { ExpertT } from '../i18n';
import {
  GRAINS,
  MAX_DAYS,
  PRESET_GROUPS,
  checkPeriod,
  grainOf,
  matchPreset,
  periodDays,
  presetPeriod,
  zoomPeriod,
  type Period,
  type PeriodError,
  type PresetId,
} from '../model/period';
import { periodTitle, presetDates } from '../model/periodLabel';
import { Btn, inputClass, labelClass } from '../ui/primitives';
import { cx } from '../ui/cx';
import { useRove } from '../ui/useRove';
import { PeriodCalendar } from './PeriodCalendar';

type Pick = (p: Period, preset?: PresetId) => void;

const PRESET_LENGTHS = PRESET_GROUPS.map((g) => g.presets.length);
const GRAIN_LENGTHS = GRAINS.map(() => 1);
const always = () => true;

export function PeriodPicker({
  t,
  period,
  today,
  onPick,
  onFocusOut,
}: {
  t: ExpertT;
  period: Period;
  today: string;
  onPick: Pick;
  /** Focus went outside the picker, to `to` (null: out of the page). */
  onFocusOut: (to: Element | null) => void;
}) {
  const root = useRef<HTMLDivElement>(null);
  const preset = matchPreset(period, today);
  const grain = grainOf(period);
  const calendarFirst = !preset && (grain === 'month' || grain === 'quarter' || grain === 'year');

  useEffect(() => {
    const el = root.current;
    (el?.querySelector<HTMLElement>('[data-initial]') ?? el?.querySelector<HTMLElement>('[data-presets] [tabindex="0"]'))?.focus();
  }, []);

  return (
    <div
      ref={root}
      tabIndex={-1}
      className="outline-none"
      onBlur={(e) => {
        const to = e.relatedTarget;
        // A press on the picker's own background focuses the root; a window switch leaves it open.
        if (!e.currentTarget.contains(to) && (to !== null || document.hasFocus())) onFocusOut(to);
      }}
    >
      <div className="flex items-center gap-4 border-b border-line py-2 pr-2 pl-4">
        <p className="min-w-0 flex-1 truncate text-sm">
          <span className="font-semibold">{periodTitle(t, period)}</span>
          <span className="ml-2 text-xs text-ink-muted tabular">{t('expert.period.days', { count: periodDays(period) })}</span>
        </p>
        <GrainSwitch t={t} period={period} today={today} onPick={onPick} />
      </div>
      <div className="flex">
        <div className="flex flex-col">
          <Presets t={t} today={today} current={preset} onPick={onPick} />
          <CustomRange t={t} period={period} onPick={onPick} />
        </div>
        <div className="w-[20rem] shrink-0 border-l border-line px-3 pt-2 pb-3">
          <PeriodCalendar t={t} period={period} today={today} onPick={onPick} autoFocus={calendarFirst} />
        </div>
      </div>
    </div>
  );
}

/** Zoom: the day, week, month, quarter or year around the period (model/period, `zoomPeriod`). */
function GrainSwitch({ t, period, today, onPick }: { t: ExpertT; period: Period; today: string; onPick: Pick }) {
  const current = grainOf(period);
  const chosen = current ? { col: GRAINS.indexOf(current), row: 0 } : null;
  const cell = useRove(GRAIN_LENGTHS, always, chosen);
  return (
    <div role="group" aria-label={t('expert.period.grain')} className="inline-flex shrink-0 gap-0.5 rounded-lg border border-line bg-surface-muted p-0.5">
      {GRAINS.map((g, col) => {
        const target = zoomPeriod(period, g, today);
        return (
          <button
            key={g}
            type="button"
            {...cell({ col, row: 0 })}
            aria-pressed={current === g}
            title={periodTitle(t, target)}
            onClick={() => onPick(target)}
            className={cx(
              'h-7 rounded-md px-2.5 text-[0.8125rem] whitespace-nowrap transition-colors',
              current === g ? 'bg-surface font-medium text-ink shadow-sm' : 'text-ink-muted hover:text-ink',
            )}
          >
            {t(`expert.period.grain.${g}`)}
          </button>
        );
      })}
    </div>
  );
}

/** Three columns; the first two line up row by row (today beside yesterday, this week beside last…). */
function Presets({ t, today, current, onPick }: { t: ExpertT; today: string; current: PresetId | null; onPick: Pick }) {
  const at = (id: PresetId | null) => {
    const col = PRESET_GROUPS.findIndex((g) => id !== null && g.presets.includes(id));
    return col < 0 ? null : { col, row: PRESET_GROUPS[col]!.presets.indexOf(id!) };
  };
  const cell = useRove(PRESET_LENGTHS, always, at(current));
  return (
    <div data-presets="" className="flex gap-1 p-2">
      {PRESET_GROUPS.map((group, col) => (
        <div key={group.id} role="group" aria-label={t(`expert.period.group.${group.id}`)} className="flex flex-col gap-0.5">
          {group.presets.map((id, row) => {
            const p = presetPeriod(id, today);
            const chosen = id === current;
            return (
              <button
                key={id}
                type="button"
                {...cell({ col, row })}
                aria-pressed={chosen}
                data-initial={chosen ? '' : undefined}
                onClick={() => onPick(p, id)}
                className={cx('flex flex-col items-start rounded-lg px-2.5 py-1 text-left whitespace-nowrap transition-colors', chosen ? 'bg-selected' : 'hover:bg-hover')}
              >
                <span className={cx('text-[0.8125rem] font-medium', chosen && 'text-accent')}>{t(`expert.period.${id}`)}</span>
                <span className="text-xs text-ink-muted tabular">{presetDates(t, p)}</span>
              </button>
            );
          })}
        </div>
      ))}
    </div>
  );
}

function CustomRange({ t, period, onPick }: { t: ExpertT; period: Period; onPick: Pick }) {
  const [from, setFrom] = useState(period.from);
  const [to, setTo] = useState(period.to);
  const [error, setError] = useState<PeriodError | null>(null);
  const checked = checkPeriod(from, to);
  const field = (label: string, value: string, set: (v: string) => void) => (
    <label className="min-w-0 flex-1">
      <span className={labelClass}>{label}</span>
      <input
        type="date"
        className={inputClass}
        value={value}
        onChange={(e) => {
          set(e.target.value);
          setError(null);
        }}
      />
    </label>
  );
  return (
    <form
      className="mx-2 mt-auto border-t border-line px-2 pt-3 pb-3"
      onSubmit={(e) => {
        e.preventDefault();
        if (!checked.ok) return setError(checked.error);
        onPick(checked.period);
      }}
    >
      <p className="mb-2 text-xs font-semibold text-ink-muted">{t('expert.period.custom')}</p>
      <div className="flex gap-2">
        {field(t('expert.period.from'), from, setFrom)}
        {field(t('expert.period.to'), to, setTo)}
      </div>
      <div className="mt-2.5 flex items-center gap-2">
        <p className={cx('min-w-0 flex-1 text-xs', error ? 'text-danger' : 'text-ink-muted')} role={error ? 'alert' : undefined}>
          {error ? t(`expert.period.err.${error}`, { max: MAX_DAYS }) : checked.ok ? t('expert.period.days', { count: periodDays(checked.period) }) : ''}
        </p>
        <Btn type="submit" variant="primary" size="sm">
          {t('expert.period.apply')}
        </Btn>
      </div>
    </form>
  );
}
