import { lazy, Suspense, useEffect, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { CircleCheck, CircleX, Clock, QrCode as QrIcon, Send } from 'lucide-react';
import { queryKeys, useConfig } from '../../api/queries';
import { useT } from '../../i18n/context';
import { errorKey } from '../../lib/errorMessage';
import { Button, LinkButton } from '../../ui/Button';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Spinner } from '../../ui/Spinner';
import { DevLoginForm } from './DevLoginForm';
import { formatCountdown, type LoginState } from './loginFlow';
import { useLoginFlow } from './useLoginFlow';

const QrCode = lazy(() => import('./QrCode'));

function prefersQr(): boolean {
  try {
    // A fine pointer means a desktop/laptop: the phone with Telegram is a different device.
    return window.matchMedia('(pointer: fine)').matches;
  } catch {
    return false;
  }
}

export function LoginScreen() {
  const { t } = useT();
  const config = useConfig();

  return (
    <div className="min-h-dvh pt-safe pb-safe px-safe">
      <main className="mx-auto grid w-full max-w-5xl gap-10 py-10 md:min-h-[calc(100dvh-5rem)] md:grid-cols-[1fr_minmax(0,26rem)] md:items-center md:gap-16">
        <div className="max-w-md">
          <img src="/icon.svg" alt="" width={56} height={56} className="mb-6 rounded-2xl" />
          <h1 className="text-[28px] leading-tight font-semibold tracking-tight md:text-[34px]">{t('app.name')}</h1>
          <p className="mt-3 text-[17px] text-ink-muted">{t('app.tagline')}</p>
        </div>

        <div className="w-full">
          {config.isPending ? <LoadingState /> : null}
          {config.isError ? <ErrorState error={config.error} onRetry={() => void config.refetch()} /> : null}
          {config.data ? (
            <>
              {config.data.botUsername ? (
                <BotLogin />
              ) : !config.data.devLogin ? (
                <section className="rounded-2xl bg-surface p-5">
                  <h2 className="text-[18px] font-semibold">{t('login.botMissingTitle')}</h2>
                  <p className="mt-2 text-ink-muted">{t('login.botMissingBody')}</p>
                </section>
              ) : null}
              {config.data.devLogin ? <DevLoginForm /> : null}
            </>
          ) : null}
        </div>
      </main>
    </div>
  );
}

function BotLogin() {
  const { t } = useT();
  const queryClient = useQueryClient();
  const { state, start } = useLoginFlow();
  const [showQr, setShowQr] = useState(prefersQr);

  useEffect(() => {
    if (state?.status === 'approved') void queryClient.invalidateQueries({ queryKey: queryKeys.me });
  }, [state?.status, queryClient]);

  return (
    <section className="rounded-2xl bg-surface p-5" aria-live="polite">
      <h2 className="text-[18px] font-semibold">{t('login.title')}</h2>
      <p className="mt-1.5 mb-5 text-ink-muted">{t('login.subtitle')}</p>
      <LoginBody state={state} start={start} showQr={showQr} onShowQr={() => setShowQr(true)} />
    </section>
  );
}

/**
 * The two-digit number the bot will ask for. One text node so screen readers read it as a number
 * ("forty-seven", not "four seven"); letter-spacing is visual only.
 */
function MatchCode({ code }: { code: string }) {
  const { t } = useT();
  return (
    <div className="flex items-center gap-4 rounded-xl border-2 border-accent bg-accent-soft px-4 py-3">
      <p className="shrink-0 text-[56px] leading-none font-bold tracking-[0.08em] text-accent tabular md:text-[64px]">
        <span className="sr-only">{t('login.matchCodeLabel')} </span>
        {code}
      </p>
      <p className="text-[15px] leading-snug font-medium text-ink">{t('login.matchHint')}</p>
    </div>
  );
}

function LoginBody({
  state,
  start,
  showQr,
  onShowQr,
}: {
  state: LoginState | null;
  start: () => void;
  showQr: boolean;
  onShowQr: () => void;
}) {
  const { t } = useT();

  if (!state) {
    return (
      <Button block onClick={start} icon={<Send size={18} aria-hidden="true" />}>
        {t('login.start')}
      </Button>
    );
  }

  switch (state.status) {
    case 'creating':
      return (
        <p className="flex min-h-11 items-center gap-3 text-ink-muted">
          <Spinner size={18} />
          {t('login.creating')}
        </p>
      );
    case 'waiting':
      return (
        <div className="flex flex-col gap-4">
          {/* Number matching: shown before the QR/button so the user has it before switching to Telegram. */}
          <MatchCode code={state.link.matchCode} />
          {showQr ? (
            <div className="flex flex-col items-center gap-3 rounded-xl bg-surface-muted p-4 text-center">
              <Suspense fallback={<div className="size-56 rounded-xl bg-white" />}>
                <QrCode value={state.link.deepLink} label={t('login.qrAlt')} />
              </Suspense>
              <p className="text-[15px] font-medium">{t('login.scanTitle')}</p>
              <p className="text-[14px] text-ink-muted">{t('login.scanHint')}</p>
            </div>
          ) : null}
          <LinkButton
            href={state.link.deepLink}
            target="_blank"
            rel="noopener noreferrer"
            variant={showQr ? 'secondary' : 'primary'}
            block
            icon={<Send size={18} aria-hidden="true" />}
          >
            {t('login.openTelegram')}
          </LinkButton>
          {!showQr ? (
            <Button variant="ghost" block onClick={onShowQr} icon={<QrIcon size={18} aria-hidden="true" />}>
              {t('login.showQr')}
            </Button>
          ) : (
            <p className="-mt-2 text-center text-[13px] text-ink-muted">{t('login.sameDeviceHint')}</p>
          )}
          {/* The countdown ticks every second: keep it out of the live region's announcements. */}
          <p aria-live="off" className="flex items-center justify-center gap-2 text-[14px] text-ink-muted">
            <Spinner size={14} />
            <span>{t('login.waiting')}</span>
            <span aria-hidden="true">·</span>
            <Clock size={14} aria-hidden="true" />
            <span className="tabular">{t('login.expiresIn', { time: formatCountdown(state.remainingMs) })}</span>
          </p>
        </div>
      );
    case 'approved':
      return (
        <p className="flex min-h-11 items-center gap-3 text-accent">
          <CircleCheck size={20} aria-hidden="true" />
          {t('login.approved')}
        </p>
      );
    case 'rejected':
    case 'expired':
      return (
        <div className="flex flex-col gap-4">
          <div className="flex items-start gap-3">
            {state.status === 'rejected' ? (
              <CircleX size={20} className="mt-0.5 shrink-0 text-danger" aria-hidden="true" />
            ) : (
              <Clock size={20} className="mt-0.5 shrink-0 text-ink-muted" aria-hidden="true" />
            )}
            <div>
              <p className="font-medium">{t(state.status === 'rejected' ? 'login.rejected' : 'login.expired')}</p>
              <p className="text-[14px] text-ink-muted">
                {t(state.status === 'rejected' ? 'login.rejectedHint' : 'login.expiredHint')}
              </p>
            </div>
          </div>
          <Button block onClick={start}>
            {t('login.again')}
          </Button>
        </div>
      );
    case 'error':
      return (
        <div className="flex flex-col gap-4">
          <p role="alert" className="text-danger">
            {t(errorKey(state.error))}
          </p>
          <Button block onClick={start}>
            {t('common.retry')}
          </Button>
        </div>
      );
  }
}
