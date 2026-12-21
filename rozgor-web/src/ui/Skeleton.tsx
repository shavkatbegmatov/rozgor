/** Calm pulse skeleton placeholders that preserve card height while queries load. */

export function SkeletonLine({ className = 'h-4 w-32' }: { className?: string }) {
  return <div aria-hidden="true" className={`animate-pulse rounded-lg bg-surface-muted ${className}`} />;
}

export function SkeletonRows({ count = 3 }: { count?: number }) {
  return (
    <div aria-hidden="true" className="overflow-hidden rounded-2xl bg-surface">
      {Array.from({ length: count }, (_, i) => (
        <div
          key={i}
          className="relative flex min-h-16 items-center gap-3 px-4 py-3 [&+&]:before:absolute [&+&]:before:top-0 [&+&]:before:right-0 [&+&]:before:left-16 [&+&]:before:h-px [&+&]:before:bg-line [&+&]:before:content-['']"
        >
          <div className="size-10 shrink-0 animate-pulse rounded-full bg-surface-muted" />
          <div className="flex min-w-0 flex-1 flex-col gap-2">
            <div className="h-3.5 w-36 animate-pulse rounded bg-surface-muted" />
            <div className="h-3 w-24 animate-pulse rounded bg-surface-muted/80" />
          </div>
          <div className="h-4 w-20 shrink-0 animate-pulse rounded bg-surface-muted" />
        </div>
      ))}
    </div>
  );
}
