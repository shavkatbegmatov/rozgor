import { lazy, Suspense, useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import { ArrowDownLeft, ArrowLeftRight, ArrowUpRight, Baby, CalendarClock, ChartBar, ChevronRight, HandCoins, Receipt, Repeat, Sparkles } from 'lucide-react';
import { useDebts } from '../../api/debts';
import { useAccounts, useSummary, useTransactionPages } from '../../api/ledger';
import { useProperties, useRecurringRules, useUtilityServices } from '../../api/utilities';
import type { Account, MeResponse, Transaction } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { useT } from '../../i18n/context';
import { formatDay, formatMonth } from '../../lib/dateLabels';
import { dayKey, monthBounds, monthOf } from '../../lib/dates';
import { formatDirected, formatMoney, sumByCurrency } from '../../lib/money';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { AccountIcon } from '../accounts/AccountIcon';
import { sortAccountsForMe } from '../accounts/grouping';
import { useCurrentHousehold } from '../households/current';
import { dueStatus, householdDebtTotals } from '../debts/grouping';
import { transactionTitle, useLookups, type Lookups } from '../transactions/lookups';
import { ConfirmActions } from '../transactions/ConfirmActions';
import { upcomingDue, type DueItem } from '../utilities/due';
import { dueLabel } from '../utilities/dueLabel';
import { TransactionAmount, TransactionRow } from '../transactions/TransactionRow';
import { yearCardYear } from '../planning/yearWindow';
import { ApproxLine } from './ApproxLine';
import { BudgetCard } from './BudgetCard';
import { ShoppingCard } from './ShoppingCard';

const rowLink = 'block hover:bg-surface-muted active:bg-surface-muted';
// Circles (phase 5) are for owners and adults only and live in their own chunk with their strings;
// if that chunk cannot load, Home simply goes without them.
const HomeCircles = lazy(() =>
  Promise.all([import('../circles/HomeCircles'), import('../../i18n/more')]).then(
    ([m]): { default: () => ReactNode } => m,
    () => ({ default: () => null }),
  ),
);
const EMPTY: Account[] = [];
const NO_TX: Transaction[] = [];

export function HomeScreen({ me }: { me: MeResponse }) {
  const { t } = useT();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const accounts = useAccounts(household.id);
  const nowMonth = monthOf(new Date(), timezone);
  const bounds = monthBounds(nowMonth, timezone);
  const summary = useSummary(household.id, bounds.from, bounds.to);
  const latest = useTransactionPages(household.id, {}, 5);
  const awaiting = useTransactionPages(household.id, { awaitingMe: true }, 20);
  const rejected = useTransactionPages(household.id, { rejectedMine: true }, 20);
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
        <ApproxLine amounts={balances} className="mt-1" />
      </section>

      <YearCard />

      <BudgetCard />

      <ShoppingCard />

      <PendingConfirmations items={awaiting.data?.pages[0]?.items ?? NO_TX} lookups={lookups} />
      <RejectedMine items={rejected.data?.pages[0]?.items ?? NO_TX} lookups={lookups} />
      {/* Circles belong to the user across households: owner or adult in any of them. */}
      {me.households.some((h) => h.myRole === 'owner' || h.myRole === 'adult') ? (
        <Suspense fallback={null}>
          <HomeCircles />
        </Suspense>
      ) : null}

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

      <UpcomingPayments />

      <DebtsCard />

      {(household.myRole === 'owner' || household.myRole === 'adult') && lookups.members.some((m) => m.role === 'child') ? (
        <Section>
          <Link to="/kids" className={rowLink}>
            <Row>
              <Baby size={20} className="text-accent" aria-hidden="true" />
              <span className="flex-1">{t('home.kids')}</span>
              <span className="text-[14px] text-ink-muted tabular">{t('home.kidsCount', { count: lookups.members.filter((m) => m.role === 'child').length })}</span>
              <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
            </Row>
          </Link>
        </Section>
      ) : null}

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

/**
 * Transfers and loans that wait for my acknowledgment, at the top of Home. The balance already
 * includes them; the hint says so.
 */
function PendingConfirmations({ items, lookups }: { items: readonly Transaction[]; lookups: Lookups }) {
  const { t } = useT();
  const { timezone } = useCurrentHousehold();
  // Tapped on an item that had already been decided elsewhere (409): the refetch removes it from the
  // list, so the explanation lives here, not on the item.
  const [decidedElsewhere, setDecidedElsewhere] = useState(false);
  if (items.length === 0 && !decidedElsewhere) return null;
  return (
    <Section title={t('confirm.title')} footer={items.length > 0 ? t('confirm.hint') : undefined} className="[&>div]:ring-2 [&>div]:ring-accent/40">
      {decidedElsewhere ? (
        <p role="status" className="px-4 py-3 text-[14px] text-ink-muted">
          {t('confirm.err.decided')}
        </p>
      ) : null}
      <ul aria-label={t('confirm.title')}>
        {items.map((tx) => (
          <li key={tx.id} className="relative flex flex-col gap-2 px-4 py-3 [&+&]:border-t [&+&]:border-line">
            <Link to={`/tx/${tx.id}`} className="flex items-start gap-3">
              <span className="min-w-0 flex-1">
                <span className="block truncate font-medium">{transactionTitle(tx, lookups, t)}</span>
                <span className="block truncate text-[13px] text-ink-muted">
                  {[t('confirm.by', { name: lookups.member(tx.createdBy)?.displayName ?? '…' }), tx.purpose ? t(`purpose.${tx.purpose}`) : null, tx.debtId !== null ? t('tx.badge.loan') : null, formatDay(t, dayKey(tx.occurredAt, timezone), dayKey(new Date(), timezone))]
                    .filter(Boolean)
                    .join(' · ')}
                </span>
                {tx.note ? <span className="block truncate text-[13px] text-ink-muted italic">{tx.note}</span> : null}
              </span>
              <TransactionAmount tx={tx} lookups={lookups} />
            </Link>
            <ConfirmActions tx={tx} compact onDecidedElsewhere={() => setDecidedElsewhere(true)} />
          </li>
        ))}
      </ul>
    </Section>
  );
}

/** My own transactions the other side rejected: each opens its page, where it is fixed or deleted. */
function RejectedMine({ items, lookups }: { items: readonly Transaction[]; lookups: Lookups }) {
  const { t } = useT();
  const { timezone } = useCurrentHousehold();
  if (items.length === 0) return null;
  return (
    <Section title={t('rejected.title')} footer={t('rejected.hint')} className="[&>div]:ring-2 [&>div]:ring-danger/40">
      {items.map((tx) => (
        <TransactionRow key={tx.id} tx={tx} lookups={lookups} timezone={timezone} />
      ))}
    </Section>
  );
}

/**
 * «Yil yakuni» in its season (household zone): from 15 December the year that is ending, through
 * January the one just finished. Only for those who can open Analytics (a child never gets Home at all).
 * Nothing of the year screen ships with Home: only the date window (planning/yearWindow.ts).
 */
function YearCard() {
  const { t } = useT();
  const current = useCurrentHousehold();
  const today = dayKey(new Date(), current.timezone);
  const year = yearCardYear(today);
  if (year === null || !current.can('ledger.read')) return null;
  // December: the year is still going; January: it is over.
  const ongoing = year === Number(today.slice(0, 4));
  return (
    <Link to={`/analytics/year?year=${year}`} className="mb-4 flex min-h-16 items-center gap-3 rounded-2xl bg-accent-soft px-4 py-3 hover:bg-selected">
      <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-full bg-surface text-accent">
        <Sparkles size={20} aria-hidden="true" />
      </span>
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="font-semibold">{t('home.year.title', { year })}</span>
        <span className="text-[13px] text-ink-muted">{t(ongoing ? 'home.year.ongoing' : 'home.year.done')}</span>
      </span>
      <ChevronRight size={18} className="shrink-0 text-ink-muted" aria-hidden="true" />
    </Link>
  );
}

/** Per currency: what is owed to the household and what it owes (external debts); link to Debts. */
function DebtsCard() {
  const { t } = useT();
  const { household, timezone } = useCurrentHousehold();
  const debts = useDebts(household.id, 'open');
  const totals = householdDebtTotals(debts.data ?? []);
  const today = dayKey(new Date(), timezone);
  const overdue = (debts.data ?? []).filter((d) => dueStatus(d, today) === 'overdue').length;
  const line = (label: string, map: Map<string, bigint>, direction: 'in' | 'out') =>
    map.size > 0 ? (
      <Row>
        <span className="flex-1 text-[14px] text-ink-muted">{label}</span>
        <span className="flex flex-col items-end">
          {[...map].map(([currency, amount]) => (
            <span key={currency} className={`font-semibold tabular whitespace-nowrap ${direction === 'in' ? 'text-accent' : ''}`}>
              {formatMoney(amount, currency)}
            </span>
          ))}
          <ApproxLine amounts={map} className="text-right" />
        </span>
      </Row>
    ) : null;
  return (
    <Section title={t('home.debts')}>
      {debts.isError ? <ErrorState error={debts.error} onRetry={() => void debts.refetch()} /> : null}
      {debts.isSuccess && totals.owedToUs.size === 0 && totals.weOwe.size === 0 ? (
        <Row>
          <span className="text-ink-muted">{t('home.debtsNone')}</span>
        </Row>
      ) : null}
      {line(t('debts.owedToUs'), totals.owedToUs, 'in')}
      {line(t('debts.weOwe'), totals.weOwe, 'out')}
      {overdue > 0 ? (
        <Row>
          <span className="text-[14px] font-medium text-danger">{t('home.debtsOverdue', { count: overdue })}</span>
        </Row>
      ) : null}
      <Link to="/debts" className={rowLink}>
        <Row className="text-link">
          <HandCoins size={20} aria-hidden="true" />
          <span className="flex-1">{t('home.debtsOpen')}</span>
          <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
        </Row>
      </Link>
    </Section>
  );
}

/**
 * "Yaqin toʻlovlar": the next few things due across utility services and recurring rules (overdue
 * first). Without any set up yet, a single row invites managers to set them up.
 */
function UpcomingPayments() {
  const { t } = useT();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const properties = useProperties(household.id);
  const services = useUtilityServices(household.id);
  const rules = useRecurringRules(household.id);
  if (properties.isPending || services.isPending || rules.isPending) return null;
  const today = dayKey(new Date(), timezone);
  const items = upcomingDue(services.data ?? [], properties.data ?? [], rules.data ?? [], today);
  const nothingSetUp = (services.data ?? []).every((s) => s.archived) && (rules.data ?? []).every((r) => r.archived);
  if (nothingSetUp && !current.can('utilities.manage')) return null;
  return (
    <Section title={t('home.upcoming')}>
      {properties.isError || services.isError || rules.isError ? (
        <Row>
          <span className="text-[14px] text-ink-muted">{t('home.upcomingError')}</span>
        </Row>
      ) : null}
      {!nothingSetUp && items.length === 0 ? (
        <Row>
          <span className="text-[14px] text-ink-muted">{t('home.upcomingNone')}</span>
        </Row>
      ) : null}
      {items.map((item) => (
        <UpcomingRow key={item.key} item={item} today={today} />
      ))}
      <Link to="/utilities" className={rowLink}>
        <Row className="text-link">
          <CalendarClock size={20} aria-hidden="true" />
          <span className="flex-1">{nothingSetUp ? t('home.upcomingSetUp') : t('home.upcomingAll')}</span>
          <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
        </Row>
      </Link>
    </Section>
  );
}

function UpcomingRow({ item, today }: { item: DueItem; today: string }) {
  const { t } = useT();
  const overdue = item.days < 0;
  const amount = item.amountMinor === null ? null : `${item.estimate ? '≈' : item.income ? '+' : '−'}${formatMoney(item.amountMinor, item.currency)}`;
  return (
    <Link to={item.kind === 'service' ? `/utilities/services/${item.id}` : '/recurring'} className={rowLink}>
      <Row>
        <span className={`inline-flex size-9 shrink-0 items-center justify-center rounded-full ${overdue ? 'bg-danger/10 text-danger' : 'bg-surface-muted text-ink-muted'}`}>
          {item.kind === 'service' ? <Receipt size={18} aria-hidden="true" /> : <Repeat size={18} aria-hidden="true" />}
        </span>
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="truncate">
            {item.title}
            {item.subtitle ? <span className="text-ink-muted"> · {item.subtitle}</span> : null}
          </span>
          <span className={`text-[13px] ${overdue ? 'font-medium text-danger' : item.days <= 3 ? 'text-link' : 'text-ink-muted'}`}>{dueLabel(t, item.days, item.dueOn, today)}</span>
        </span>
        {amount ? <span className={`shrink-0 font-medium tabular whitespace-nowrap ${item.income ? 'text-accent' : ''}`}>{amount}</span> : null}
      </Row>
    </Link>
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
