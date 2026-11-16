import { useRef } from 'react';
import { Link } from 'react-router';
import type { SharedUtilityPayment } from '../../api/types';
import { formatDay } from '../../lib/dateLabels';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { useDecideUtilityPayment, useWithdrawUtilityPayment } from './api';
import { useSt } from './i18n';
import { periodLabel, sharedErrorKey, statusText } from './model';

/** Where the lists are shown: the household on screen and its day (the callers know both). */
export interface Here {
  householdId: number;
  today: string;
}

/**
 * One payment of a shared service: who paid it, for which month, its status. The service's household
 * decides it here (canConfirm); the payer gets a link to its own expense when it is the household on
 * screen.
 */
export function PaymentItem({ payment: p, here, showService = false }: { payment: SharedUtilityPayment; here: Here; showService?: boolean }) {
  const { t } = useSt();
  const { haptic } = useShell();
  const { today } = here;
  const decide = useDecideUtilityPayment();
  const withdraw = useWithdrawUtilityPayment();
  const busy = useRef(false);
  const takeBack = () => {
    if (busy.current) return;
    busy.current = true;
    withdraw.mutate(p, {
      onSuccess: () => haptic('success'),
      onError: () => haptic('error'),
      onSettled: () => (busy.current = false),
    });
  };
  const run = (accept: boolean) => {
    if (busy.current) return;
    busy.current = true;
    decide.mutate(
      { payment: p, accept },
      {
        onSuccess: () => haptic('success'),
        onError: () => haptic('error'),
        onSettled: () => (busy.current = false),
      },
    );
  };
  const tone = p.confirmStatus === 'rejected' ? 'text-danger' : p.confirmStatus === 'pending' ? 'text-ink' : 'text-ink-muted';
  const ownExpense = p.isMine && p.transactionId !== null && p.payerHouseholdId === here.householdId;
  return (
    <li className="px-4 py-2.5" data-testid={`shared-payment-${p.id}`}>
      <div className="flex items-start gap-3">
        <span className="flex min-w-0 flex-1 flex-col">
          {showService ? <span className="truncate font-medium">{t('su.paymentFor', { name: p.serviceName, property: p.propertyName })}</span> : null}
          <span className={`text-[14px] font-medium ${tone}`}>{statusText(t, p)}</span>
          <span className="text-[13px] text-ink-muted">
            {t('su.payment.meta', { month: periodLabel(t, p.period, today), date: formatDay(t, p.paidOn, today) })}
          </span>
          {p.createdByName ? <span className="text-[13px] text-ink-muted">{t('su.payment.author', { name: p.createdByName })}</span> : null}
          {p.note ? <span className="text-[13px] text-ink-muted break-words">{p.note}</span> : null}
        </span>
        <span className="shrink-0 font-semibold tabular">{formatMoney(p.amountMinor, p.currency)}</span>
      </div>
      {p.canConfirm ? (
        <div className="mt-2 flex flex-col gap-2">
          <p className="text-[13px] text-ink-muted">{t('su.confirmHint')}</p>
          <div className="flex gap-2">
            <Button className="flex-1" loading={decide.isPending && decide.variables?.accept === true} onClick={() => run(true)}>
              {t('su.confirm')}
            </Button>
            <Button variant="secondary" className="flex-1" loading={decide.isPending && decide.variables?.accept === false} onClick={() => run(false)}>
              {t('su.reject')}
            </Button>
          </div>
        </div>
      ) : null}
      {p.isMine && p.confirmStatus === 'pending' ? (
        <div className="mt-2 flex flex-col gap-1">
          <Button variant="secondary" loading={withdraw.isPending} onClick={takeBack}>
            {t('su.withdraw')}
          </Button>
          <p className="text-[13px] text-ink-muted">{t('su.withdrawHint')}</p>
        </div>
      ) : null}
      {p.isMine && p.confirmStatus === 'rejected' ? <p className="mt-1 text-[13px] text-ink-muted">{t('su.rejectedHint')}</p> : null}
      {ownExpense ? (
        <Link to={`/tx/${p.transactionId}`} className="mt-1 inline-block text-[14px] text-link">
          {t('su.openExpense')}
        </Link>
      ) : null}
      {decide.error || withdraw.error ? (
        <p role="alert" className="mt-1 text-[13px] text-danger">
          {t(sharedErrorKey(decide.error ?? withdraw.error))}
        </p>
      ) : null}
    </li>
  );
}
