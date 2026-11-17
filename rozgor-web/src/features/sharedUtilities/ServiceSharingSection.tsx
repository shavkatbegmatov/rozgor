import type { ServiceCircleShare, UtilityService } from '../../api/types';
import { useShell } from '../../shell/ShellContext';
import { ErrorState } from '../../ui/ErrorState';
import { Section } from '../../ui/Section';
import { useServiceShares, useSetServiceShared } from './api';
import { useSt } from './i18n';
import { sharedErrorKey } from './model';
import { PaymentItem, type Here } from './parts';

/**
 * The service screen's «Doiraga ulashish» (owner, adult; in that lazy screen's chunk): one switch per circle
 * the household is in, and the payments that came from each circle — the pending ones to decide.
 * Nothing is shown when the household is in no circle. `here`: the service's household and its day.
 */
export function ServiceSharingSection({ service, archived, here }: { service: UtilityService; archived: boolean; here: Here }) {
  const { t } = useSt();
  const { haptic } = useShell();
  const hid = here.householdId;
  const shares = useServiceShares(hid, service.id);
  const set = useSetServiceShared(hid, service.id);
  if (shares.isPending) return null;
  if (shares.isError) {
    return (
      <Section title={t('su.service.title')}>
        <ErrorState error={shares.error} onRetry={() => void shares.refetch()} />
      </Section>
    );
  }
  if (shares.data.length === 0) return null;
  const toggle = (s: ServiceCircleShare, shared: boolean, showAmount?: boolean) =>
    set.mutate({ circleId: s.circleId, shared, showAmount }, { onSuccess: () => haptic('success'), onError: () => haptic('error') });
  return (
    <Section title={t('su.service.title')} footer={t('su.service.footer')}>
      <ul aria-label={t('su.service.title')}>
        {shares.data.map((s) => {
          // Stopping is always possible; starting needs an active service and circle.
          const disabled = set.isPending || (!s.shared && (archived || s.circleArchived));
          return (
            <li key={s.circleId} className="[&+&]:border-t [&+&]:border-line">
              <label className="flex min-h-12 cursor-pointer items-start gap-3 px-4 py-3">
                <input
                  type="checkbox"
                  checked={s.shared}
                  disabled={disabled}
                  onChange={(e) => toggle(s, e.target.checked)}
                  className="mt-0.5 size-5 shrink-0 accent-[var(--accent)]"
                />
                <span className="flex flex-col gap-0.5">
                  <span className="text-[15px] font-medium">{t('su.service.share', { circle: s.circleName })}</span>
                  <span className="text-[13px] text-ink-muted">{s.circleArchived ? t('su.service.archivedCircle') : t('su.service.shareHint', { label: s.label })}</span>
                </span>
              </label>
              {s.shared ? (
                <label className="flex min-h-12 cursor-pointer items-start gap-3 py-2 pr-4 pl-12">
                  <input
                    type="checkbox"
                    checked={s.showAmount}
                    disabled={set.isPending || s.circleArchived}
                    onChange={(e) => toggle(s, true, e.target.checked)}
                    className="mt-0.5 size-5 shrink-0 accent-[var(--accent)]"
                  />
                  <span className="flex flex-col gap-0.5">
                    <span className="text-[14px]">{t('su.service.showAmount')}</span>
                    <span className="text-[13px] text-ink-muted">{t('su.service.showAmountHint')}</span>
                  </span>
                </label>
              ) : null}
              {s.payments.length > 0 ? (
                <ul>
                  {s.payments.map((p) => (
                    <PaymentItem key={p.id} payment={p} here={here} />
                  ))}
                </ul>
              ) : null}
            </li>
          );
        })}
      </ul>
      {set.error ? (
        <p role="alert" className="px-4 pb-3 text-[13px] text-danger">
          {t(sharedErrorKey(set.error))}
        </p>
      ) : null}
    </Section>
  );
}
