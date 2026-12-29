import { Link } from 'react-router';
import { CloudOff, RefreshCw } from 'lucide-react';
import { useT } from '../i18n/context';
import { useConnection } from './online';
import { useOutbox } from './outbox';
import { applyUpdate, useUpdateState } from './swState';

/**
 * A quiet strip above every screen: no connection (or no answer from the server), what waits in the outbox (or failed, or waits
 * for a sign-in), a new version ready — or already active in another tab, so this one must reload.
 * Renders nothing when all is well.
 */
export function OfflineBar({ canQueue = true, userId }: { canQueue?: boolean; userId?: number }) {
  const { t } = useT();
  const link = useConnection();
  const online = link === 'online';
  const outbox = useOutbox();
  const update = useUpdateState();
  // Only this user's items (another user's wait behind ForeignOutboxGate).
  const items = userId === undefined || outbox.userId === userId ? outbox.items : [];
  const queued = items.filter((i) => i.status === 'queued').length;
  const failed = items.length - queued;
  if (online && update === 'none' && items.length === 0) return null;
  return (
    <div className="mb-3 flex flex-col gap-1.5">
      {!online ? (
        <p role="status" className="flex items-start gap-2 rounded-xl bg-surface-muted px-3.5 py-2.5 text-[14px]">
          <CloudOff size={18} className="mt-0.5 shrink-0 text-ink-muted" aria-hidden="true" />
          <span>
            <span className="font-medium">{t(link === 'server' ? 'offline.barServer' : 'offline.bar')}</span>
            {canQueue ? <span className="text-ink-muted"> {t('offline.barHint')}</span> : null}
          </span>
        </p>
      ) : null}
      {items.length > 0 ? (
        <Link to="/outbox" className="flex min-h-11 items-center gap-2 rounded-xl bg-surface px-3.5 py-2 text-[14px]">
          <span className="flex-1">
            {outbox.paused ? (
              <span className="text-danger">{t('offline.paused')}</span>
            ) : (
              [queued > 0 ? t('offline.queued', { count: queued }) : null, failed > 0 ? t('offline.failed', { count: failed }) : null].filter(Boolean).join(' · ')
            )}
          </span>
          <span className="text-link">{t('offline.open')}</span>
        </Link>
      ) : null}
      {update !== 'none' ? (
        <div role="status" className="flex min-h-11 items-center gap-2 rounded-xl bg-accent-soft px-3.5 py-1.5 text-[14px]">
          <span className="flex-1">{t(update === 'reload' ? 'sw.reloadNeeded' : 'sw.update')}</span>
          <button type="button" onClick={applyUpdate} className="inline-flex min-h-9 items-center gap-1.5 rounded-lg px-2.5 font-medium text-link">
            <RefreshCw size={16} aria-hidden="true" />
            {t(update === 'reload' ? 'sw.reload' : 'sw.apply')}
          </button>
        </div>
      ) : null}
    </div>
  );
}
