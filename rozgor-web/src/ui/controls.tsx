import { useId, useLayoutEffect, useRef, type ReactNode, type RefObject, type SelectHTMLAttributes } from 'react';
import { caretAfterDigits, digitsBefore, formatAmountInput, type AmountOptions } from '../lib/amount';
import { currencyInfo } from '../lib/money';

/** iOS-style segmented control (radio group). Each segment is ≥ 44 px tall. */
export function Segmented<T extends string>({
  label,
  value,
  options,
  onChange,
}: {
  label: string;
  value: T;
  options: readonly { value: T; label: string; icon?: ReactNode }[];
  onChange: (value: T) => void;
}) {
  return (
    <div role="radiogroup" aria-label={label} className="flex rounded-xl bg-surface-muted p-1">
      {options.map((o) => {
        const checked = o.value === value;
        return (
          <button
            key={o.value}
            type="button"
            role="radio"
            aria-checked={checked}
            onClick={() => onChange(o.value)}
            className={
              'inline-flex min-h-10 flex-1 items-center justify-center gap-1.5 rounded-lg px-2 text-[15px] font-medium transition-colors ' +
              (checked ? 'bg-surface text-ink shadow-sm' : 'text-ink-muted')
            }
          >
            {o.icon}
            {o.label}
          </button>
        );
      })}
    </div>
  );
}

/** A horizontally scrolling single-choice row of chips. */
export function ChipGroup<T extends string | number>({
  label,
  value,
  options,
  onChange,
  labelHidden,
}: {
  label: string;
  value: T | null;
  options: readonly { value: T; label: ReactNode; ariaLabel?: string; hint?: ReactNode; icon?: ReactNode }[];
  onChange: (value: T) => void;
  labelHidden?: boolean;
}) {
  const id = useId();
  return (
    <div className="flex flex-col gap-1.5">
      <span id={id} className={labelHidden ? 'sr-only' : 'px-1 text-[14px] font-medium text-ink-muted'}>
        {label}
      </span>
      <div role="radiogroup" aria-labelledby={id} className="-mx-4 flex gap-2 overflow-x-auto px-4 pb-1 [scrollbar-width:none]">
        {options.map((o) => {
          const checked = o.value === value;
          return (
            <button
              key={String(o.value)}
              type="button"
              role="radio"
              aria-checked={checked}
              aria-label={o.ariaLabel}
              onClick={() => onChange(o.value)}
              className={
                'inline-flex min-h-11 shrink-0 items-center gap-2 rounded-xl border px-3 text-left text-[15px] transition-colors ' +
                (checked ? 'border-accent bg-accent-soft text-ink' : 'border-line bg-surface text-ink')
              }
            >
              {o.icon}
              <span className="flex flex-col leading-tight">
                <span className={checked ? 'font-medium' : ''}>{o.label}</span>
                {o.hint ? <span className="text-[12px] text-ink-muted tabular">{o.hint}</span> : null}
              </span>
            </button>
          );
        })}
      </div>
    </div>
  );
}

/**
 * Large amount field: numeric keyboard, digit grouping while typing, the caret kept in place,
 * the currency symbol beside it. Keystrokes that would make the text invalid are refused.
 */
export function AmountInput({
  label,
  value,
  onChange,
  currency,
  error,
  size = 'large',
  autoFocus,
  allowNegative,
  hint,
  inputRef,
}: {
  label: string;
  value: string;
  onChange: (text: string) => void;
  currency: string;
  error?: string | null;
  size?: 'large' | 'normal';
  autoFocus?: boolean;
  allowNegative?: boolean;
  hint?: ReactNode;
  /** The input itself, for a caller that moves the focus to it (e.g. after a quick-entry tap). */
  inputRef?: RefObject<HTMLInputElement | null>;
}) {
  const id = useId();
  const ownInput = useRef<HTMLInputElement>(null);
  const input = inputRef ?? ownInput;
  const pendingCaret = useRef<number | null>(null);
  const options: AmountOptions = { allowNegative };

  useLayoutEffect(() => {
    if (pendingCaret.current === null || !input.current) return;
    const pos = caretAfterDigits(value, pendingCaret.current);
    pendingCaret.current = null;
    if (document.activeElement === input.current) input.current.setSelectionRange(pos, pos);
  }, [value, input]);

  const large = size === 'large';
  const symbol = currencyInfo(currency).symbol;
  const describedBy = error ? `${id}-error` : hint ? `${id}-hint` : undefined;
  return (
    <div className="flex flex-col gap-1.5">
      <label htmlFor={id} className={large ? 'sr-only' : 'text-[14px] font-medium text-ink'}>
        {label}
      </label>
      <div
        className={
          'flex items-baseline gap-2 rounded-2xl border bg-surface px-4 focus-within:border-accent ' +
          (error ? 'border-danger ' : 'border-line ') +
          (large ? 'py-3' : 'min-h-12 py-2')
        }
      >
        <input
          ref={input}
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
            const raw = e.target.value;
            const next = formatAmountInput(raw, currency, options);
            if (next === null) return; // refused keystroke: keep the previous text
            pendingCaret.current = digitsBefore(raw, e.target.selectionStart ?? raw.length);
            onChange(next);
          }}
          className={
            'w-full min-w-0 bg-transparent font-semibold text-ink tabular outline-none placeholder:text-ink-muted/50 ' +
            (large ? 'text-[36px] leading-tight' : 'text-[18px]')
          }
        />
        <span className={large ? 'text-[20px] text-ink-muted' : 'text-[16px] text-ink-muted'}>{symbol}</span>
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

/** Labelled native select, styled like Field. */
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
