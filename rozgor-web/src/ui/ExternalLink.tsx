import type { ReactNode } from 'react';
import { ExternalLink as ExternalIcon } from 'lucide-react';
import { useShell } from '../shell/ShellContext';

/**
 * A link that leaves the app: inside Telegram through WebApp.openLink (the system browser, the Mini
 * App stays open), in the browser as a new tab without opener or referrer.
 */
export function ExternalLink({ href, children, className = '' }: { href: string; children: ReactNode; className?: string }) {
  const { webApp } = useShell();
  const classes = `flex min-h-12 items-center gap-2 rounded-xl bg-surface px-4 py-2.5 text-link ${className}`;
  if (webApp?.openLink) {
    return (
      <button type="button" className={`${classes} w-full text-left`} onClick={() => webApp.openLink?.(href)}>
        <span className="flex-1">{children}</span>
        <ExternalIcon size={18} aria-hidden="true" />
      </button>
    );
  }
  return (
    <a href={href} target="_blank" rel="noopener noreferrer" referrerPolicy="no-referrer" className={classes}>
      <span className="flex-1">{children}</span>
      <ExternalIcon size={18} aria-hidden="true" />
    </a>
  );
}
