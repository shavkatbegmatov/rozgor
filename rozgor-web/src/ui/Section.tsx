import type { ReactNode } from 'react';

/** Telegram-style grouped section: optional small title above a rounded surface. */
export function Section({
  title,
  footer,
  children,
  className = '',
}: {
  title?: ReactNode;
  footer?: ReactNode;
  children: ReactNode;
  className?: string;
}) {
  return (
    <section className={`mb-6 ${className}`}>
      {title ? (
        <h2 className="mb-1.5 px-4 text-[13px] font-medium tracking-wide text-section-title uppercase">{title}</h2>
      ) : null}
      <div className="overflow-hidden rounded-2xl bg-surface">{children}</div>
      {footer ? <p className="mt-1.5 px-4 text-[13px] text-ink-muted">{footer}</p> : null}
    </section>
  );
}

/** A row inside a Section; rows are separated by a hairline inset from the left. */
export function Row({ children, className = '' }: { children: ReactNode; className?: string }) {
  return (
    <div
      className={`relative flex min-h-12 items-center gap-3 px-4 py-2.5 [&+&]:before:absolute [&+&]:before:top-0 [&+&]:before:right-0 [&+&]:before:left-4 [&+&]:before:h-px [&+&]:before:bg-line [&+&]:before:content-[''] ${className}`}
    >
      {children}
    </div>
  );
}
