import { CircleAlert, RotateCw } from 'lucide-react';
import { useT } from '../i18n/context';
import { errorKey } from '../lib/errorMessage';
import type { MessageKey } from '../i18n';
import { Button } from './Button';
import { Spinner } from './Spinner';

export function ErrorState({
  error,
  messageKey,
  onRetry,
}: {
  error?: unknown;
  messageKey?: MessageKey;
  onRetry?: () => void;
}) {
  const { t } = useT();
  return (
    <div className="flex flex-col items-center gap-4 px-6 py-12 text-center" role="alert">
      <CircleAlert size={32} className="text-ink-muted" aria-hidden="true" />
      <p className="max-w-xs text-ink">{t(messageKey ?? errorKey(error))}</p>
      {onRetry ? (
        <Button variant="secondary" onClick={onRetry} icon={<RotateCw size={18} aria-hidden="true" />}>
          {t('common.retry')}
        </Button>
      ) : null}
    </div>
  );
}

export function LoadingState() {
  const { t } = useT();
  return (
    <div className="flex justify-center py-16 text-ink-muted">
      <Spinner size={24} label={t('common.loading')} />
    </div>
  );
}
