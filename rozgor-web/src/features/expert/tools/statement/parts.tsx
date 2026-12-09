/** Small layout pieces of the statement dialog. */
import type { ReactNode } from 'react';
import { cx } from '../../ui/cx';

/**
 * The step's actions, kept in view at the bottom of the dialog's scrolling body. The body has a 1rem
 * bottom padding (Dialog: `py-4`), and a sticky box sticks to the padding's inner edge: at `bottom-0`
 * the rows scrolled under the bar would show through that strip below it. `-bottom-4` sticks it to
 * the body's very edge, and `-mb-4` lets it cover the same strip when the body is scrolled to the end.
 */
export function ActionBar({ status, children }: { status?: ReactNode; children: ReactNode }) {
  return (
    <div className="sticky -bottom-4 z-10 -mx-5 -mb-4 mt-auto flex flex-wrap items-center gap-3 border-t border-line bg-surface px-5 py-3">
      <div className="min-w-0 flex-1 text-[0.8125rem] text-ink-muted tabular" role="status" aria-live="polite">
        {status}
      </div>
      {children}
    </div>
  );
}

export function Section({ title, children, className, aside }: { title: string; children: ReactNode; className?: string; aside?: ReactNode }) {
  return (
    <section className={cx('rounded-xl border border-line', className)} aria-label={title}>
      <header className="flex flex-wrap items-center gap-2 border-b border-line px-3 py-2">
        <h3 className="min-w-0 flex-1 text-[0.8125rem] font-semibold">{title}</h3>
        {aside}
      </header>
      <div className="space-y-2 p-3">{children}</div>
    </section>
  );
}

/** A sentence in a tone: muted, a warning or an error. */
export function Note({ tone = 'muted', children, className }: { tone?: 'muted' | 'warning' | 'danger' | 'positive'; children: ReactNode; className?: string }) {
  return (
    <p
      className={cx(
        'text-[0.8125rem]',
        tone === 'muted' && 'text-ink-muted',
        tone === 'warning' && 'text-warning',
        tone === 'danger' && 'text-danger',
        tone === 'positive' && 'text-positive',
        className,
      )}
    >
      {children}
    </p>
  );
}
