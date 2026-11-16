import { Link } from 'react-router';
import { Receipt } from 'lucide-react';
import type { Circle, SharedUtility } from '../../api/types';
import { formatMoney } from '../../lib/money';
import { buttonClass } from '../../ui/buttonClass';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { useSharedUtilities } from './api';
import { useSt } from './i18n';
import { periodLabel } from './model';
import { PaymentItem, type Here } from './parts';

/**
 * The circle screen's «Ulashilgan kommunal» (in that lazy screen's chunk): the services households shared
 * with the circle, what the circle may see of each, its payments, and «Toʻlash» for a household of
 * mine that is not the service's. `here`: the household on screen and its day.
 */
export function SharedUtilitiesSection({ circle, here }: { circle: Circle; here: Here }) {
  const { t } = useSt();
  const list = useSharedUtilities(circle.id);
  const other = list.data?.myOtherPending ?? [];
  return (
    <>
      <Section title={t('su.title')} footer={t('su.footer')}>
        {list.isPending ? <LoadingState /> : null}
        {list.isError ? <ErrorState error={list.error} onRetry={() => void list.refetch()} /> : null}
        {list.isSuccess && list.data.items.length === 0 ? (
          <Row>
            <span className="text-[14px] text-ink-muted">{t('su.empty')}</span>
          </Row>
        ) : null}
        <ul aria-label={t('su.title')}>
          {(list.data?.items ?? []).map((item) => (
            <SharedItem key={item.id} circle={circle} item={item} here={here} />
          ))}
        </ul>
      </Section>
      {other.length > 0 ? (
        // My pending payments of services no longer shown: still mine to see and to take back.
        <Section title={t('su.otherPending')} footer={t('su.otherPendingHint')}>
          <ul aria-label={t('su.otherPending')}>
            {other.map((p) => (
              <PaymentItem key={p.id} payment={p} here={here} showService />
            ))}
          </ul>
        </Section>
      ) : null}
    </>
  );
}

function SharedItem({ circle, item, here }: { circle: Circle; item: SharedUtility; here: Here }) {
  const { t } = useSt();
  const payers = circle.households.filter((h) => h.active && h.isMine && h.householdId !== item.householdId);
  const canPay = payers.length > 0 && !circle.archived;
  const month = periodLabel(t, item.period, here.today);
  const facts = [
    item.accountLast4 ? t('su.account', { last4: item.accountLast4 }) : null,
    item.billingDay ? t('su.billingDay', { day: item.billingDay }) : null,
    item.expectedCostMinor !== null ? t('su.expected', { amount: formatMoney(item.expectedCostMinor, item.currency) }) : null,
  ].filter(Boolean);
  return (
    <li className="[&+&]:border-t [&+&]:border-line" data-testid={`shared-utility-${item.id}`}>
      <Row>
        <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-full bg-surface-muted text-ink-muted">
          <Receipt size={20} aria-hidden="true" />
        </span>
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="flex flex-wrap items-center gap-1.5">
            <span className="truncate font-medium">{item.name}</span>
            {item.isMine ? <span className="rounded-full bg-surface-muted px-2 py-0.5 text-[12px] font-medium text-ink-muted">{t('su.mine')}</span> : null}
          </span>
          <span className="truncate text-[13px] text-ink-muted">{[item.householdLabel, item.propertyName].filter(Boolean).join(' · ')}</span>
          <span className={`text-[14px] ${item.periodPaid ? 'text-accent' : 'text-ink'}`}>{t(item.periodPaid ? 'su.periodPaid' : 'su.periodUnpaid', { month })}</span>
          {facts.length > 0 ? <span className="text-[13px] text-ink-muted">{facts.join(' · ')}</span> : null}
        </span>
        {canPay ? (
          <Link to={`/circles/${circle.id}/shared-utilities/${item.id}/pay`} className={buttonClass('secondary', false, 'shrink-0')} aria-label={t('su.payFor', { name: item.name })}>
            {t('su.pay')}
          </Link>
        ) : null}
      </Row>
      {item.payments.length > 0 ? (
        <ul>
          {item.payments.map((p) => (
            <PaymentItem key={p.id} payment={p} here={here} />
          ))}
        </ul>
      ) : null}
    </li>
  );
}
