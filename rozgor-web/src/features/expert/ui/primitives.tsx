/**
 * Small building blocks of the workbench. Sized in rem: the workbench scales the root font size, and
 * everything here follows.
 */
import { forwardRef, useRef, type ButtonHTMLAttributes, type InputHTMLAttributes, type KeyboardEvent, type ReactNode } from 'react';

import { cx } from './cx';

type IconButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & { label: string; active?: boolean; tone?: 'default' | 'danger' };

/**
 * A square button with an icon; the label is its accessible name and its tooltip. `aria-disabled`
 * looks like `disabled` but keeps the focus (a stepper that reaches its end under the keyboard): the
 * caller ignores the click.
 */
export const IconButton = forwardRef<HTMLButtonElement, IconButtonProps>(function IconButton(
  { label, active, tone = 'default', className, children, type = 'button', ...rest },
  ref,
) {
  return (
    <button
      ref={ref}
      type={type}
      aria-label={label}
      title={label}
      className={cx(
        'inline-flex size-8 shrink-0 items-center justify-center rounded-lg transition-colors disabled:pointer-events-none disabled:opacity-35 aria-disabled:pointer-events-none aria-disabled:opacity-35',
        tone === 'danger' ? 'text-ink-muted hover:bg-danger-soft hover:text-danger' : 'text-ink-muted hover:bg-hover hover:text-ink',
        active && 'bg-selected text-accent',
        className,
      )}
      {...rest}
    >
      {children}
    </button>
  );
});

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & { variant?: 'primary' | 'secondary' | 'ghost' | 'danger'; icon?: ReactNode; size?: 'sm' | 'md' };

export const Btn = forwardRef<HTMLButtonElement, ButtonProps>(function Btn(
  { variant = 'secondary', icon, size = 'md', className, children, type = 'button', ...rest },
  ref,
) {
  return (
    <button
      ref={ref}
      type={type}
      className={cx(
        'inline-flex shrink-0 items-center justify-center gap-1.5 rounded-lg font-medium whitespace-nowrap transition-colors disabled:pointer-events-none disabled:opacity-40',
        size === 'sm' ? 'h-7 px-2.5 text-[0.8125rem]' : 'h-8 px-3 text-sm',
        variant === 'primary' && 'bg-accent text-accent-ink hover:opacity-90',
        variant === 'secondary' && 'border border-line bg-surface text-ink hover:bg-hover',
        variant === 'ghost' && 'text-ink-muted hover:bg-hover hover:text-ink',
        variant === 'danger' && 'border border-line bg-surface text-danger hover:bg-danger-soft',
        className,
      )}
      {...rest}
    >
      {icon}
      {children}
    </button>
  );
});

/** A native checkbox, styled; `mixed` shows the indeterminate state. */
export function Checkbox({ mixed, className, ...rest }: InputHTMLAttributes<HTMLInputElement> & { mixed?: boolean }) {
  return (
    <input
      type="checkbox"
      ref={(el) => {
        if (el) el.indeterminate = !!mixed;
      }}
      className={cx('size-4 shrink-0 cursor-pointer rounded accent-[var(--accent)]', className)}
      {...rest}
    />
  );
}

export function Kbd({ children }: { children: ReactNode }) {
  return (
    <kbd className="inline-flex min-w-6 items-center justify-center rounded-md border border-line border-b-2 bg-surface px-1.5 font-sans text-xs leading-5 font-medium text-ink">
      {children}
    </kbd>
  );
}

export const inputClass =
  'h-8 w-full min-w-0 rounded-lg border border-line bg-surface px-2.5 text-sm text-ink outline-none placeholder:text-ink-muted focus:border-accent focus-visible:outline-none';

export const labelClass = 'mb-1 block text-xs font-medium text-ink-muted';

/**
 * A row of mutually exclusive options — a radio group: one Tab stop (the chosen option, else the
 * first), the arrows (and Home / End) move the choice within it.
 */
export function Choice<T extends string>({
  label,
  value,
  options,
  onChange,
  disabled,
}: {
  label: string;
  value: T;
  options: readonly { value: T; label: string }[];
  onChange: (value: T) => void;
  disabled?: boolean;
}) {
  const group = useRef<HTMLDivElement>(null);
  const chosen = options.findIndex((o) => o.value === value);
  const onKeyDown = (e: KeyboardEvent<HTMLButtonElement>, index: number) => {
    const n = options.length;
    const step = e.key === 'ArrowRight' || e.key === 'ArrowDown' ? 1 : e.key === 'ArrowLeft' || e.key === 'ArrowUp' ? -1 : 0;
    const to = e.key === 'Home' ? 0 : e.key === 'End' ? n - 1 : step !== 0 ? (index + step + n) % n : -1;
    if (to < 0 || e.altKey || e.ctrlKey || e.metaKey) return;
    e.preventDefault();
    onChange(options[to]!.value);
    group.current?.querySelectorAll<HTMLButtonElement>('[role="radio"]')[to]?.focus();
  };
  return (
    <div ref={group} role="radiogroup" aria-label={label} className="inline-flex flex-wrap gap-0.5 rounded-lg border border-line bg-surface-muted p-0.5">
      {options.map((o, i) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={o.value === value}
          tabIndex={i === (chosen < 0 ? 0 : chosen) ? 0 : -1}
          disabled={disabled}
          onKeyDown={(e) => onKeyDown(e, i)}
          onClick={() => onChange(o.value)}
          className={cx(
            'h-7 rounded-md px-2.5 text-[0.8125rem] whitespace-nowrap transition-colors',
            o.value === value ? 'bg-surface font-medium text-ink shadow-sm' : 'text-ink-muted hover:text-ink',
          )}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

/** A calm centred state: an icon, a title, a sentence and an optional action. */
export function EmptyState({ icon, title, body, action }: { icon: ReactNode; title: string; body?: string; action?: ReactNode }) {
  return (
    <div className="flex flex-col items-center justify-center gap-3 px-6 py-12 text-center">
      <span className="inline-flex size-12 items-center justify-center rounded-2xl bg-surface-muted text-ink-muted">{icon}</span>
      <div className="max-w-sm">
        <p className="font-semibold">{title}</p>
        {body ? <p className="mt-1 text-sm text-ink-muted">{body}</p> : null}
      </div>
      {action}
    </div>
  );
}
