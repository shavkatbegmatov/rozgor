/**
 * The period on the toolbar: ‹ previous · the period's name (opens the picker) · next ›. Whole days
 * in the household's zone, at most MAX_DAYS. The screen owns `open` (Alt+P opens it too). The picker
 * closes on a choice, Escape, a press outside or the focus leaving it, and the focus comes back here.
 * Next never goes past the unit that holds today; it stays focusable when it stops (`aria-disabled`).
 */
import { useState } from 'react';
import { Calendar, ChevronDown, ChevronLeft, ChevronRight } from 'lucide-react';
import type { ExpertT } from '../i18n';
import { canStepForward, matchPreset, periodDays, stepPeriod, type Period, type PresetId } from '../model/period';
import { periodTitle } from '../model/periodLabel';
import { Floating } from '../ui/Floating';
import { IconButton } from '../ui/primitives';
import { cx } from '../ui/cx';
import { PeriodPicker } from './PeriodPicker';

export function PeriodControl({
  t,
  period,
  today,
  onChange,
  open,
  onOpenChange,
  compact,
  alt,
}: {
  t: ExpertT;
  period: Period;
  today: string;
  /** `preset`: chosen by that name in the picker (remembered for the next visit); null otherwise. */
  onChange: (p: Period, preset: PresetId | null) => void;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** The compact tier: the preset's name is left out. */
  compact: boolean;
  /** "Alt" or "⌥", for the hints. */
  alt: string;
}) {
  const [anchor, setAnchor] = useState<HTMLButtonElement | null>(null);
  const preset = matchPreset(period, today);
  const presetName = preset ? t(`expert.period.${preset}`) : null;
  const title = periodTitle(t, period);
  const days = t('expert.period.days', { count: periodDays(period) });
  const forward = canStepForward(period, today);
  const close = () => onOpenChange(false);
  return (
    <div className="flex h-8 shrink-0 items-center rounded-lg border border-line bg-surface">
      <IconButton label={`${t('expert.period.prev')} (${alt}+PgUp)`} className="size-7.5 rounded-r-none" onClick={() => onChange(stepPeriod(period, -1), null)}>
        <ChevronLeft className="size-4" aria-hidden="true" />
      </IconButton>
      <button
        ref={setAnchor}
        type="button"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={`${t('expert.period.label')}: ${[presetName, title, days].filter(Boolean).join(', ')}`}
        title={`${days} · ${t('expert.period.open')} (${alt}+P)`}
        onClick={() => onOpenChange(!open)}
        className={cx('flex h-full items-center gap-2 border-x border-line px-2.5 text-sm hover:bg-hover', open && 'bg-hover')}
      >
        <Calendar className="size-4 text-ink-muted" aria-hidden="true" />
        {!compact && presetName ? <span className="font-medium whitespace-nowrap">{presetName}</span> : null}
        <span className={cx('whitespace-nowrap tabular', !compact && presetName && 'text-ink-muted')}>{title}</span>
        <ChevronDown className="size-3.5 text-ink-muted" aria-hidden="true" />
      </button>
      <IconButton
        label={`${t('expert.period.next')} (${alt}+PgDn)`}
        className="size-7.5 rounded-l-none"
        aria-disabled={!forward || undefined}
        onClick={() => forward && onChange(stepPeriod(period, 1), null)}
      >
        <ChevronRight className="size-4" aria-hidden="true" />
      </IconButton>
      <Floating anchor={anchor} open={open} onClose={close} label={t('expert.period.label')}>
        <PeriodPicker
          t={t}
          period={period}
          today={today}
          onPick={(p, picked) => {
            close();
            onChange(p, picked ?? null);
            anchor?.focus();
          }}
          onFocusOut={(to) => to !== anchor && close()}
        />
      </Floating>
    </div>
  );
}
