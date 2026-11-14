import type { ReactNode } from 'react';
import { Link } from 'react-router';
import { ArrowDownLeft, ArrowLeftRight, ArrowUpRight, ChartBar, ChevronRight } from 'lucide-react';
import { useAccounts, useSummary, useTransactionPages } from '../../api/ledger';
import type { Account, MeResponse } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { useT } from '../../i18n/context';
import { formatMonth } from '../../lib/dateLabels';
import { monthBounds, monthOf } from '../../lib/dates';
import { formatDirected, formatMoney, sumByCurrency } from '../../lib/money';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { AccountIcon } from '../accounts/AccountIcon';
import { sortAccountsForMe } from '../accounts/grouping';
import { useCurrentHousehold } from '../households/current';
import { useLookups } from '../transactions/lookups';
import { TransactionRow } from '../transactions/TransactionRow';

const rowLink = 'block hover:bg-surface-muted active:bg-surface-muted';
const EMPTY: Account[] = [];

export function HomeScreen({ me }: { me: MeResponse }) {
  const { t } = useT();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const accounts = useAccounts(household.id);
  const nowMonth = monthOf(new Date(), timezone);
  const bounds = monthBounds(nowMonth, timezone);
  const summary = useSummary(household.id, bounds.from, bounds.to);
  const latest = useTransactionPages(household.id, {}, 5);
  const lookups = useLookups();

  if (!current.can('ledger.read')) {
    return (
      <>
        <ScreenHeader title={household.name} />
        <ErrorState messageKey="home.noLedgerAccess" />
      </>
    );
  }

  const active = (accounts.data ?? EMPTY).filter((a) => !a.archived);
  const balances = sumByCurrency(active, (a) => a.currency, (a) => a.balanceMinor);
  const latestItems = latest.data?.pages[0]?.items ?? [];
  const canWrite = current.can('tx.write');

  return (
    <>
      <ScreenHeader title={household.name} subtitle={t('home.greeting', { name: me.user.firstName })} />

      <section aria-label={t('home.balance')} className="mb-4 rounded-2xl bg-surface px-4 py-4">
        <p className="text-[14px] text-ink-muted">{t('home.balance')}</p>
        {accounts.isPending ? <LoadingState /> : null}
        {accounts.isError ? <ErrorState error={accounts.error} onRetry={() => void accounts.refetch()} /> : null}
        {accounts.isSuccess && balances.size === 0 ? <p className="mt-1 text-ink-muted">{t('home.noAccounts')}</p> : null}
        <ul className="mt-1 flex flex-col gap-0.5">
          {[...balances].map(([currency, amount]) => (
            <li key={currency} className="text-[28px] leading-tight font-semibold tracking-tight tabular">
              {formatMoney(amount, currency)}
            </li>
          ))}
        </ul>
      </section>

      {canWrite ? (
        <div className="mb-6 grid grid-cols-3 gap-2">
          <QuickAdd to="/tx/new?type=expense" icon={<ArrowUpRight size={20} aria-hidden="true" />} label={t('tx.type.expense')} />
          <QuickAdd to="/tx/new?type=income" icon={<ArrowDownLeft size={20} aria-hidden="true" />} label={t('tx.type.income')} />
          <QuickAdd to="/tx/new?type=transfer" icon={<ArrowLeftRight size={20} aria-hidden="true" />} label={t('tx.type.transfer')} />
        </div>
      ) : null}

      <Section title={t('home.thisMonth', { month: formatMonth(t, nowMonth, nowMonth) })}>
        {summary.isPending ? <LoadingState /> : null}
        {summary.isError ? <ErrorState error={summary.error} onRetry={() => void summary.refetch()} /> : null}
        {summary.isSuccess && summary.data.totals.length === 0 ? (
          <Row>
            <span className="text-ink-muted">{t('home.monthEmpty')}</span>
          </Row>
        ) : null}
        {summary.data?.totals.map((total) => (
          <Row key={total.currency}>
            <div className="grid w-full grid-cols-2 gap-3">
              <div>
                <p className="text-[13px] text-ink-muted">{t('home.expense')}</p>
                <p className="font-semibold tabular">{formatDirected(total.expenseMinor, total.currency, 'out')}</p>
              </div>
              <div>
                <p className="text-[13px] text-ink-muted">{t('home.income')}</p>
                <p className="font-semibold text-accent tabular">{formatDirected(total.incomeMinor, total.currency, 'in')}</p>
              </div>
            </div>
          </Row>
        ))}
        <Link to="/summary" className={rowLink}>
          <Row className="text-link">
            <ChartBar size={20} aria-hidden="true" />
            <span className="flex-1">{t('home.openSummary')}</span>
            <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
          </Row>
        </Link>
      </Section>

      {active.length > 0 ? (
        <Section title={t('home.accounts')}>
          {sortAccountsForMe(active, household.myMemberId)
            .slice(0, 4)
            .map((a) => (
              <Row key={a.id}>
                <AccountIcon type={a.type} />
                <span className="min-w-0 flex-1 truncate">{a.name}</span>
                <span className="font-medium tabular whitespace-nowrap">{formatMoney(a.balanceMinor, a.currency)}</span>
              </Row>
            ))}
          <Link to="/accounts" className={rowLink}>
            <Row className="text-link">
              <span className="flex-1">{t('home.allAccounts', { count: active.length })}</span>
              <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
            </Row>
          </Link>
        </Section>
      ) : null}

      <Section title={t('home.latest')}>
        {latest.isPending ? <LoadingState /> : null}
        {latest.isError ? <ErrorState error={latest.error} onRetry={() => void latest.refetch()} /> : null}
        {latest.isSuccess && latestItems.length === 0 ? (
          <Row>
            <span className="text-ink-muted">{t('history.empty')}</span>
          </Row>
        ) : null}
        {latestItems.map((tx) => (
          <TransactionRow key={tx.id} tx={tx} lookups={lookups} timezone={timezone} />
        ))}
        {latestItems.length > 0 ? (
          <Link to="/history" className={rowLink}>
            <Row className="text-link">
              <span className="flex-1">{t('home.allHistory')}</span>
              <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
            </Row>
          </Link>
        ) : null}
      </Section>
    </>
  );
}

function QuickAdd({ to, icon, label }: { to: string; icon: ReactNode; label: string }) {
  return (
    <Link
      to={to}
      className="flex min-h-14 flex-col items-center justify-center gap-0.5 rounded-2xl bg-surface text-[13px] font-medium text-ink hover:bg-surface-muted"
    >
      <span className="text-accent">{icon}</span>
      {label}
    </Link>
  );
}
