/**
 * The period: ‹ previous · the range (opens presets and a custom range) · next ›. Whole days in the
 * household's zone, at most MAX_DAYS.
 */
import { useState } from 'react';
import { Calendar, Check, ChevronDown, ChevronLeft, ChevronRight } from 'lucide-react';
import { formatDay } from '../../../lib/dateLabels';
import { MAX_DAYS, PRESETS, checkPeriod, matchPreset, periodDays, presetPeriod, stepPeriod, type Period, type PeriodError } from '../model/period';
import type { ExpertT } from '../i18n';
import { Floating } from '../ui/Floating';
import { Btn, IconButton, inputClass, labelClass } from '../ui/primitives';
import { cx } from '../ui/cx';

export function PeriodControl({ t, period, today, onChange, compact }: { t: ExpertT; period: Period; today: string; onChange: (p: Period) => void; compact: boolean }) {
  const [anchor, setAnchor] = useState<HTMLButtonElement | null>(null);
  const [open, setOpen] = useState(false);
  const preset = matchPreset(period, today);
  const range = t('expert.range', { from: formatDay(t, period.from, today), to: formatDay(t, period.to, today) });
  return (
    <div className="flex h-8 shrink-0 items-center rounded-lg border border-line bg-surface">
      <IconButton label={t('expert.period.prev')} className="size-7.5 rounded-r-none" onClick={() => onChange(stepPeriod(period, -1))}>
        <ChevronLeft className="size-4" aria-hidden="true" />
      </IconButton>
      <button
        ref={setAnchor}
        type="button"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={`${t('expert.period.label')}: ${range}`}
        onClick={() => setOpen((o) => !o)}
        className="flex h-full items-center gap-2 border-x border-line px-2.5 text-sm hover:bg-hover"
      >
        <Calendar className="size-4 text-ink-muted" aria-hidden="true" />
        {!compact && preset ? <span className="font-medium">{t(`expert.period.${preset}`)}</span> : null}
        <span className={cx('whitespace-nowrap tabular', !compact && preset && 'text-ink-muted')}>{range}</span>
        <ChevronDown className="size-3.5 text-ink-muted" aria-hidden="true" />
      </button>
      <IconButton label={t('expert.period.next')} className="size-7.5 rounded-l-none" onClick={() => onChange(stepPeriod(period, 1))}>
        <ChevronRight className="size-4" aria-hidden="true" />
      </IconButton>
      <Floating anchor={anchor} open={open} onClose={() => setOpen(false)} label={t('expert.period.label')} className="w-80 p-2">
        <PeriodPicker
          t={t}
          period={period}
          today={today}
          onPick={(p) => {
            setOpen(false);
            onChange(p);
            anchor?.focus();
          }}
        />
      </Floating>
    </div>
  );
}

function PeriodPicker({ t, period, today, onPick }: { t: ExpertT; period: Period; today: string; onPick: (p: Period) => void }) {
  const current = matchPreset(period, today);
  const [from, setFrom] = useState(period.from);
  const [to, setTo] = useState(period.to);
  const [error, setError] = useState<PeriodError | null>(null);
  const checked = checkPeriod(from, to);
  return (
    <div>
      <ul className="mb-2">
        {PRESETS.map((id) => {
          const p = presetPeriod(id, today);
          return (
            <li key={id}>
              <button
                type="button"
                onClick={() => onPick(p)}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-sm hover:bg-hover"
                aria-current={current === id || undefined}
              >
                <span className="min-w-0 flex-1">{t(`expert.period.${id}`)}</span>
                <span className="text-xs text-ink-muted tabular">{t('expert.range', { from: formatDay(t, p.from, today), to: formatDay(t, p.to, today) })}</span>
                <Check className={cx('size-4 shrink-0 text-accent', current !== id && 'invisible')} aria-hidden="true" />
              </button>
            </li>
          );
        })}
      </ul>
      <form
        className="border-t border-line px-1 pt-3"
        onSubmit={(e) => {
          e.preventDefault();
          if (!checked.ok) return setError(checked.error);
          onPick(checked.period);
        }}
      >
        <p className="mb-2 text-xs font-semibold text-ink-muted">{t('expert.period.custom')}</p>
        <div className="flex gap-2">
          <label className="min-w-0 flex-1">
            <span className={labelClass}>{t('expert.period.from')}</span>
            <input
              type="date"
              className={inputClass}
              value={from}
              onChange={(e) => {
                setFrom(e.target.value);
                setError(null);
              }}
            />
          </label>
          <label className="min-w-0 flex-1">
            <span className={labelClass}>{t('expert.period.to')}</span>
            <input
              type="date"
              className={inputClass}
              value={to}
              onChange={(e) => {
                setTo(e.target.value);
                setError(null);
              }}
            />
          </label>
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
    </div>
  );
}
