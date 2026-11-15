import { createElement, useId, type ReactNode } from 'react';
import { BatteryLow, CalendarClock, CircleAlert, Gauge, TrendingUp } from 'lucide-react';
import type { UtilityKind } from '../../api/types';
import { filterQuantityInput } from './tariff';
import { isUrgent, type Attention } from './status';
import { kindIcon } from './kinds';
import type { UT } from './i18n';

/** Round tinted badge with the kind's icon. */
export function KindBadge({ kind, size = 40, tone = 'accent' }: { kind: UtilityKind; size?: number; tone?: 'accent' | 'muted' | 'danger' }) {
  const toneClass = tone === 'accent' ? 'bg-accent-soft text-accent' : tone === 'danger' ? 'bg-danger/10 text-danger' : 'bg-surface-muted text-ink-muted';
  return (
    <span className={`inline-flex shrink-0 items-center justify-center rounded-full ${toneClass}`} style={{ width: size, height: size }}>
      {createElement(kindIcon(kind), { size: Math.round(size * 0.5), 'aria-hidden': true })}
    </span>
  );
}

const ATTENTION_ICON: Record<Attention, typeof CircleAlert> = {
  pay_overdue: CircleAlert,
  pay_today: CalendarClock,
  pay_soon: CalendarClock,
  balance_low: BatteryLow,
  reading_due: Gauge,
  anomaly: TrendingUp,
};

export function AttentionLine({ attention, children }: { attention: Attention; children: ReactNode }) {
  const urgent = isUrgent(attention);
  return (
    <span className={`flex items-center gap-1.5 text-[13px] font-medium ${urgent ? 'text-danger' : 'text-link'}`}>
      {createElement(ATTENTION_ICON[attention], { size: 14, 'aria-hidden': true, className: 'shrink-0' })}
      <span>{children}</span>
    </span>
  );
}

/** Decimal quantity field (meter value, a tier's "up to") with its unit beside it. */
export function QuantityInput({
  label,
  value,
  onChange,
  unit,
  error,
  hint,
  autoFocus,
  large,
}: {
  label: string;
  value: string;
  onChange: (text: string) => void;
  unit: string;
  error?: string | null;
  hint?: ReactNode;
  autoFocus?: boolean;
  large?: boolean;
}) {
  const id = useId();
  const describedBy = error ? `${id}-error` : hint ? `${id}-hint` : undefined;
  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={id} className="text-[14px] font-medium text-ink">
        {label}
      </label>
      <div className={`flex items-baseline gap-2 rounded-xl border bg-surface px-3.5 focus-within:border-accent ${error ? 'border-danger' : 'border-line'} ${large ? 'py-2.5' : 'min-h-12 py-2'}`}>
        <input
          id={id}
          type="text"
          inputMode="decimal"
          autoComplete="off"
          enterKeyHint="done"
          autoFocus={autoFocus}
          placeholder="0"
          aria-invalid={error ? true : undefined}
          aria-describedby={describedBy}
          value={value}
          onChange={(e) => {
            const next = filterQuantityInput(e.target.value);
            if (next !== null) onChange(next);
          }}
          className={`w-full min-w-0 bg-transparent font-semibold text-ink tabular outline-none placeholder:text-ink-muted/50 ${large ? 'text-[26px] leading-tight' : 'text-[17px]'}`}
        />
        <span className="shrink-0 text-[15px] text-ink-muted">{unit}</span>
      </div>
      {error ? (
        <p id={`${id}-error`} role="alert" className="px-1 text-[13px] text-danger">
          {error}
        </p>
      ) : hint ? (
        <p id={`${id}-hint`} className="px-1 text-[13px] text-ink-muted">
          {hint}
        </p>
      ) : null}
    </div>
  );
}

/** Day of month 1–28 (the contract's limit, so every month has it), or "not set". */
/**
 * Day 1–28 of the month. `required`: no "Belgilanmagan" choice (a rule's day must be a real one);
 * otherwise empty means not set (a service's billing / reading day).
 */
export function DayOfMonthSelect({
  label,
  value,
  onChange,
  hint,
  t,
  required = false,
  error,
}: {
  label: string;
  value: number | null;
  onChange: (day: number | null) => void;
  hint?: string;
  t: UT;
  required?: boolean;
  error?: string | null;
}) {
  const id = useId();
  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={id} className="text-[14px] font-medium text-ink">
        {label}
      </label>
      <select
        id={id}
        value={value ?? ''}
        onChange={(e) => onChange(e.target.value ? Number(e.target.value) : null)}
        aria-describedby={hint ? `${id}-hint` : undefined}
        aria-invalid={error ? true : undefined}
        required={required}
        className={`min-h-12 rounded-xl border bg-surface px-3 text-[16px] text-ink outline-none focus:border-accent ${error ? 'border-danger' : 'border-line'}`}
      >
        {!required || value === null ? <option value="">{required ? t('util.day.pick') : t('util.day.none')}</option> : null}
        {Array.from({ length: 28 }, (_, i) => i + 1).map((d) => (
          <option key={d} value={d}>
            {t('util.day.option', { day: d })}
          </option>
        ))}
      </select>
      {hint ? (
        <p id={`${id}-hint`} className="px-1 text-[13px] text-ink-muted">
          {hint}
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="px-1 text-[13px] text-danger">
          {error}
        </p>
      ) : null}
    </div>
  );
}

/** A soft info box. */
export function InfoBox({ icon, children, tone = 'muted' }: { icon?: ReactNode; children: ReactNode; tone?: 'muted' | 'danger' | 'accent' }) {
  const toneClass = tone === 'danger' ? 'text-danger' : tone === 'accent' ? 'text-ink' : 'text-ink-muted';
  return (
    <div className={`flex gap-2 rounded-xl bg-surface px-4 py-3 text-[14px] ${toneClass}`}>
      {icon ? <span className="mt-0.5 shrink-0">{icon}</span> : null}
      <div className="min-w-0 flex-1">{children}</div>
    </div>
  );
}
