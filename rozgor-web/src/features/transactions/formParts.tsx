import type { ReactNode } from 'react';
import { CalendarDays } from 'lucide-react';
import type { Category, CategoryKind } from '../../api/types';
import { useT } from '../../i18n/context';
import { formatDay } from '../../lib/dateLabels';
import { shiftDay } from '../../lib/dates';
import { IconBadge } from '../../ui/CategoryIcon';
import { ChipGroup } from '../../ui/controls';

/*
 * Form pieces shared by the transaction form and the debt and utilities screens. Kept out of
 * TransactionFormScreen so that the form itself can load lazily.
 */

/** A labelled checkbox row (≥ 44 px), used for "bu qarz". */
export function CheckRow({ checked, onChange, label, hint }: { checked: boolean; onChange: (checked: boolean) => void; label: string; hint?: string }) {
  return (
    <label className="flex min-h-12 cursor-pointer items-start gap-3 rounded-xl border border-line bg-surface px-4 py-3">
      <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} className="mt-0.5 size-5 shrink-0 accent-[var(--accent)]" />
      <span className="flex flex-col gap-0.5">
        <span className="text-[15px] font-medium">{label}</span>
        {hint ? <span className="text-[13px] text-ink-muted">{hint}</span> : null}
      </span>
    </label>
  );
}

export function Notice({ icon, tone = 'muted', children }: { icon: ReactNode; tone?: 'muted' | 'danger'; children: ReactNode }) {
  return (
    <p className={`flex gap-2 rounded-xl bg-surface px-4 py-3 text-[14px] ${tone === 'danger' ? 'text-danger' : 'text-ink-muted'}`}>
      <span className="mt-0.5 shrink-0">{icon}</span>
      <span>{children}</span>
    </p>
  );
}

export function FieldError({ text }: { text: string | null }) {
  return text ? (
    <p role="alert" className="px-1 text-[13px] text-danger">
      {text}
    </p>
  ) : null;
}

/** Icon grid of top-level categories; a chip row for subcategories of the chosen one. */
export function CategoryPicker({
  kind,
  categories,
  value,
  onChange,
  error,
}: {
  kind: CategoryKind;
  categories: readonly Category[];
  value: number | null;
  onChange: (id: number) => void;
  error: string | null;
}) {
  const { t } = useT();
  const active = categories.filter((c) => c.kind === kind && (!c.archived || c.id === value));
  const top = active.filter((c) => c.parentId === null);
  const selected = active.find((c) => c.id === value);
  const selectedTop = selected ? (selected.parentId === null ? selected : active.find((c) => c.id === selected.parentId)) : undefined;
  const children = selectedTop ? active.filter((c) => c.parentId === selectedTop.id) : [];

  return (
    <div className="flex flex-col gap-2">
      <div role="radiogroup" aria-label={t('tx.category')} className="grid grid-cols-4 gap-1.5">
        {top.map((c) => {
          const checked = selectedTop?.id === c.id;
          return (
            <button
              key={c.id}
              type="button"
              role="radio"
              aria-checked={checked}
              onClick={() => onChange(c.id)}
              className={
                'flex min-h-[76px] flex-col items-center justify-start gap-1 rounded-xl border px-1 pt-2 pb-1.5 text-center transition-colors ' +
                (checked ? 'border-accent bg-accent-soft' : 'border-transparent bg-surface')
              }
            >
              <IconBadge icon={c.icon} size={36} tone={checked ? 'accent' : 'muted'} />
              <span className="line-clamp-2 text-[12px] leading-tight">{c.name}</span>
            </button>
          );
        })}
      </div>
      {top.length === 0 ? <p className="px-1 text-[14px] text-ink-muted">{t('tx.noCategories')}</p> : null}
      {selectedTop && children.length > 0 ? (
        <ChipGroup
          label={t('tx.subcategory')}
          value={value}
          onChange={onChange}
          options={[
            { value: selectedTop.id, label: t('tx.subcategoryAll') },
            ...children.map((c) => ({ value: c.id, label: c.name })),
          ]}
        />
      ) : null}
      <FieldError text={error} />
    </div>
  );
}

/** Bugun / Kecha / any earlier day (native date picker; the future is not allowed). */
export function DayPicker({ value, onChange, today, error }: { value: string; onChange: (day: string) => void; today: string; error: string | null }) {
  const { t } = useT();
  const yesterday = shiftDay(today, -1);
  const other = value !== today && value !== yesterday;
  const chip = (checked: boolean) =>
    'relative inline-flex min-h-11 shrink-0 items-center gap-2 rounded-xl border px-3 text-[15px] ' +
    (checked ? 'border-accent bg-accent-soft font-medium' : 'border-line bg-surface');
  return (
    <div className="flex flex-col gap-1.5">
      <span className="px-1 text-[14px] font-medium text-ink-muted">{t('tx.date')}</span>
      <div className="flex flex-wrap gap-2" role="group" aria-label={t('tx.date')}>
        <button type="button" aria-pressed={value === today} className={chip(value === today)} onClick={() => onChange(today)}>
          {t('date.today')}
        </button>
        <button type="button" aria-pressed={value === yesterday} className={chip(value === yesterday)} onClick={() => onChange(yesterday)}>
          {t('date.yesterday')}
        </button>
        <label className={chip(other)}>
          <CalendarDays size={18} aria-hidden="true" />
          <span>{other ? formatDay(t, value, today) : t('tx.pickDate')}</span>
          <input
            type="date"
            aria-label={t('tx.pickDate')}
            max={today}
            value={value}
            onChange={(e) => e.target.value && onChange(e.target.value)}
            className="absolute inset-0 cursor-pointer opacity-0"
          />
        </label>
      </div>
      <FieldError text={error} />
    </div>
  );
}
