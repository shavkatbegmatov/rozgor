import { useId, type ReactNode, type SelectHTMLAttributes } from 'react';

/** Labelled native select, styled like Field. Split out of controls.tsx so screens that only need a select never pull AmountInput into the initial bundle. */
export function SelectField({
  label,
  children,
  className = '',
  ...rest
}: { label: string; children: ReactNode } & SelectHTMLAttributes<HTMLSelectElement>) {
  const id = useId();
  return (
    <div className={`flex flex-col gap-1.5 ${className}`}>
      <label htmlFor={id} className="text-[14px] font-medium text-ink">
        {label}
      </label>
      <select
        id={id}
        className="min-h-12 rounded-xl border border-line bg-surface px-3 text-[16px] text-ink outline-none focus:border-accent"
        {...rest}
      >
        {children}
      </select>
    </div>
  );
}
