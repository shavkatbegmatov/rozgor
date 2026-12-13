import { ChevronLeft, ChevronRight } from 'lucide-react';
import { iconButton } from '../../app/navigation';
import { formatMonth } from '../../lib/dateLabels';
import { compareMonth, type YearMonth } from '../../lib/dates';
import { CategoryIcon } from '../../ui/CategoryIcon';
import type { PT } from './i18n';

/** A category's icon in a round chip, as in every category list of the analytics screens. */
export function CategoryChip({ icon }: { icon: string | null | undefined }) {
  return (
    <span className="inline-flex size-9 shrink-0 items-center justify-center rounded-full bg-surface-muted text-ink-muted">
      <CategoryIcon icon={icon} size={18} />
    </span>
  );
}

/** "‹ Noyabr ›" between `oldest` and `newest` (both inclusive); the arrows disable at the ends. */
export function MonthSwitcher({
  t,
  month,
  now,
  oldest,
  onChange,
}: {
  t: PT;
  month: YearMonth;
  now: YearMonth;
  oldest: YearMonth;
  onChange: (delta: number) => void;
}) {
  return (
    <div className="mb-5 flex items-center justify-between rounded-2xl bg-surface px-2 py-1">
      <button type="button" className={`${iconButton} disabled:opacity-30`} onClick={() => onChange(-1)} disabled={compareMonth(month, oldest) <= 0} aria-label={t('plan.prevMonth')}>
        <ChevronLeft size={22} aria-hidden="true" />
      </button>
      <h2 className="text-[17px] font-semibold" aria-live="polite">
        {formatMonth(t, month, now)}
      </h2>
      <button type="button" className={`${iconButton} disabled:opacity-30`} onClick={() => onChange(1)} disabled={compareMonth(month, now) >= 0} aria-label={t('plan.nextMonth')}>
        <ChevronRight size={22} aria-hidden="true" />
      </button>
    </div>
  );
}

export type Tone = 'ok' | 'warn' | 'over' | 'muted';

const TONE: Record<Tone, string> = { ok: 'bg-accent', warn: 'bg-ink-muted', over: 'bg-danger', muted: 'bg-ink-muted/60' };

/**
 * A thin progress bar. Decorative (aria-hidden): the numbers and the state are always written next to
 * it, so colour is never the only cue. `marker` draws a tick at a percentage (the alert level).
 */
export function ProgressBar({ width, tone, marker, thick }: { width: number; tone: Tone; marker?: number; thick?: boolean }) {
  return (
    <div className={`relative w-full rounded-full bg-surface-muted ${thick ? 'h-2.5' : 'h-1.5'}`} aria-hidden="true">
      <div className={`h-full rounded-full ${TONE[tone]}`} style={{ width: `${Math.max(0, Math.min(100, width))}%` }} />
      {marker !== undefined ? <div className="absolute -top-0.5 -bottom-0.5 w-0.5 rounded bg-ink/50" style={{ left: `${marker}%` }} /> : null}
    </div>
  );
}
