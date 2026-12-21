import { lazy, Suspense, useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import {
  ArrowDownLeft,
  ArrowLeftRight,
  ArrowUpRight,
  Baby,
  Check,
  ChevronDown,
  ChevronRight,
  Eye,
  EyeOff,
  HandCoins,
  MessageSquareText,
  ScanLine,
  Sparkles,
} from 'lucide-react';
import { useDebts } from '../../api/debts';
import { useAccounts, useSummary, useTransactionPages } from '../../api/ledger';
import type { Account, MeResponse, Transaction } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import { useT } from '../../i18n/context';
import { formatDay, formatMonth } from '../../lib/dateLabels';
import { dayKey, monthBounds, monthOf } from '../../lib/dates';
import { formatDirected, formatMoney, sumByCurrency } from '../../lib/money';
import { MASKED_AMOUNT, useAmountsHidden } from '../../lib/privacy';
import { useShell } from '../../shell/ShellContext';
import { ErrorState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { Sheet } from '../../ui/Sheet';
import { SkeletonLine, SkeletonRows } from '../../ui/Skeleton';
import { AccountIcon } from '../accounts/AccountIcon';
import { sortAccountsForMe } from '../accounts/grouping';
import { useCurrentHousehold } from '../households/current';
import { setSelectedHouseholdId } from '../households/selection';
import { dueStatus, householdDebtTotals } from '../debts/grouping';
import { transactionTitle, useLookups, type Lookups } from '../transactions/lookups';
import { ConfirmActions } from '../transactions/ConfirmActions';
import { TransactionAmount, TransactionRow } from '../transactions/TransactionRow';
import { yearCardYear } from '../planning/yearWindow';
import { ApproxLine } from './ApproxLine';
import { BudgetCard } from './BudgetCard';
import { ShoppingCard } from './ShoppingCard';
import { UpcomingCard } from './UpcomingCard';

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
  const { haptic } = useShell();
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
  const [hidden, toggleHidden] = useAmountsHidden();
  const [switchOpen, setSwitchOpen] = useState(false);
  const [scanOpen, setScanOpen] = useState(false);

  if (!current.can('ledger.read')) {
    return (
      <>
        <ScreenHeader title={household.name} />
        <ErrorState messageKey="home.noLedgerAccess" />
      </>
    );
  }

  const active = (accounts.data ?? EMPTY).filter((a) => !a.archived);
  const sortedAccounts = sortAccountsForMe(active, household.myMemberId);
  const balances = sumByCurrency(active, (a) => a.currency, (a) => a.balanceMinor);
  const latestItems = latest.data?.pages[0]?.items ?? [];
  const canWrite = current.can('tx.write');
  const canSmart = current.can('smart.entry');
  const canManageAccounts = current.can('ledger.manage');
  const hasMultipleHouseholds = me.households.length > 1;
  const mask = (text: string) => (hidden ? MASKED_AMOUNT : text);

  return (
    <>
      <ScreenHeader
        title={
          hasMultipleHouseholds ? (
            <button
              type="button"
              onClick={() => setSwitchOpen(true)}
              aria-label={household.name}
              className="inline-flex max-w-full items-center gap-1 rounded-xl text-left hover:opacity-80"
            >
              <span className="truncate">{household.name}</span>
              <ChevronDown size={18} className="shrink-0 text-ink-muted" aria-hidden="true" />
            </button>
          ) : (
            household.name
          )
        }
        subtitle={t('home.greeting', { name: me.user.firstName })}
        actions={
          <button
            type="button"
            onClick={() => {
              haptic('selection');
              toggleHidden();
            }}
            aria-pressed={hidden}
            aria-label={hidden ? t('home.showAmounts') : t('home.hideAmounts')}
            className={`-mr-2 ${iconButton} text-ink-muted`}
          >
            {hidden ? <EyeOff size={20} aria-hidden="true" /> : <Eye size={20} aria-hidden="true" />}
          </button>
        }
      />

      <div className="lg:grid lg:grid-cols-12 lg:items-start lg:gap-6">
        <div className="min-w-0 lg:col-span-7">
          {/* Hero balance card with integrated current-month summary strip */}
          <section
            aria-label={t('home.balance')}
            className="mb-4 overflow-hidden rounded-3xl bg-accent px-5 py-5 text-accent-ink shadow-md shadow-black/10"
          >
            <p className="text-[13px] font-medium text-accent-ink/80">{t('home.balance')}</p>
            {accounts.isPending ? (
              <div className="mt-2 flex flex-col gap-2">
                <div className="h-8 w-44 animate-pulse rounded-lg bg-accent-ink/20" />
              </div>
            ) : null}
            {accounts.isError ? <ErrorState error={accounts.error} onRetry={() => void accounts.refetch()} /> : null}
            {accounts.isSuccess && balances.size === 0 ? <p className="mt-1 text-accent-ink/80">{t('home.noAccounts')}</p> : null}
            <ul className="mt-1 flex flex-col gap-0.5">
              {[...balances].map(([currency, amount]) => (
                <li key={currency} className="text-[28px] leading-tight font-semibold tracking-tight tabular sm:text-[32px]">
                  {mask(formatMoney(amount, currency))}
                </li>
              ))}
            </ul>
            {!hidden ? <ApproxLine amounts={balances} className="mt-1 !text-accent-ink/75" /> : null}

            <div className="mt-4 border-t border-accent-ink/15 pt-3.5">
              <div className="mb-2 flex items-center justify-between gap-2">
                <span className="text-[12px] font-medium tracking-wide text-accent-ink/75 uppercase">
                  {t('home.thisMonth', { month: formatMonth(t, nowMonth, nowMonth) })}
                </span>
                <Link
                  to="/summary"
                  className="inline-flex items-center gap-0.5 rounded-lg bg-accent-ink/12 px-2.5 py-1 text-[12px] font-medium text-accent-ink hover:bg-accent-ink/20"
                >
                  {t('home.openSummary')}
                  <ChevronRight size={14} aria-hidden="true" />
                </Link>
              </div>
              {summary.isPending ? (
                <div className="grid grid-cols-2 gap-3">
                  <div className="h-5 w-24 animate-pulse rounded bg-accent-ink/20" />
                  <div className="h-5 w-24 animate-pulse rounded bg-accent-ink/20" />
                </div>
              ) : null}
              {summary.isSuccess && summary.data.totals.length === 0 ? (
                <p className="text-[13px] text-accent-ink/75">{t('home.monthEmpty')}</p>
              ) : null}
              {summary.data?.totals.map((total) => (
                <div key={total.currency} className="grid grid-cols-2 gap-3 py-0.5">
                  <div>
                    <p className="text-[12px] text-accent-ink/75">{t('home.expense')}</p>
                    <p className="text-[15px] font-semibold tabular">{mask(formatDirected(total.expenseMinor, total.currency, 'out'))}</p>
                  </div>
                  <div>
                    <p className="text-[12px] text-accent-ink/75">{t('home.income')}</p>
                    <p className="text-[15px] font-semibold tabular">{mask(formatDirected(total.incomeMinor, total.currency, 'in'))}</p>
                  </div>
                </div>
              ))}
            </div>
          </section>

          {canWrite ? (
            <div className={`mb-5 grid gap-2 ${canSmart ? 'grid-cols-4' : 'grid-cols-3'}`}>
              <QuickAdd to="/tx/new?type=expense" icon={<ArrowUpRight size={20} aria-hidden="true" />} label={t('tx.type.expense')} />
              <QuickAdd to="/tx/new?type=income" icon={<ArrowDownLeft size={20} aria-hidden="true" />} label={t('tx.type.income')} />
              <QuickAdd to="/tx/new?type=transfer" icon={<ArrowLeftRight size={20} aria-hidden="true" />} label={t('tx.type.transfer')} />
              {canSmart ? (
                <button
                  type="button"
                  onClick={() => setScanOpen(true)}
                  className="flex min-h-16 flex-col items-center justify-center gap-1 rounded-2xl border border-line/60 bg-surface px-1 py-2 text-[12px] font-medium text-ink transition-colors hover:border-accent/40 hover:bg-surface-muted"
                >
                  <span className="inline-flex size-8 items-center justify-center rounded-full bg-accent-soft text-accent">
                    <ScanLine size={18} aria-hidden="true" />
                  </span>
                  <span className="truncate">{t('home.quickScan')}</span>
                </button>
              ) : null}
            </div>
          ) : null}

          <PendingConfirmations items={awaiting.data?.pages[0]?.items ?? NO_TX} lookups={lookups} masked={hidden} />
          <RejectedMine items={rejected.data?.pages[0]?.items ?? NO_TX} lookups={lookups} masked={hidden} />

          {/* Horizontal snap-scroll accounts strip */}
          {accounts.isPending ? (
            <div className="mb-5 flex gap-2.5 overflow-hidden">
              <div className="h-22 w-40 shrink-0 animate-pulse rounded-2xl bg-surface" />
              <div className="h-22 w-40 shrink-0 animate-pulse rounded-2xl bg-surface" />
            </div>
          ) : active.length > 0 ? (
            <section className="mb-5" aria-label={t('home.accounts')}>
              <div className="mb-1.5 flex items-center justify-between px-1">
                <h2 className="text-[13px] font-medium tracking-wide text-section-title uppercase">{t('home.accounts')}</h2>
                <Link to="/accounts" className="inline-flex items-center gap-0.5 text-[13px] font-medium text-link hover:underline">
                  {t('home.allAccounts', { count: active.length })}
                  <ChevronRight size={15} aria-hidden="true" />
                </Link>
              </div>
              <div className="-mx-4 flex snap-x gap-2.5 overflow-x-auto px-4 pb-1 [scrollbar-width:none] lg:mx-0 lg:px-0">
                {sortedAccounts.slice(0, 8).map((a) => (
                  <Link
                    key={a.id}
                    to={canManageAccounts ? `/accounts/${a.id}` : `/history?account=${a.id}`}
                    className="flex min-w-[152px] shrink-0 snap-start flex-col gap-2 rounded-2xl border border-line/70 bg-surface p-3.5 transition-colors hover:border-accent/50"
                  >
                    <div className="flex items-center gap-2">
                      <AccountIcon type={a.type} />
                      <span className="min-w-0 truncate text-[13px] font-medium text-ink-muted">{a.name}</span>
                    </div>
                    <p className={`truncate text-[16px] font-semibold tabular ${a.balanceMinor < 0 && !hidden ? 'text-danger' : 'text-ink'}`}>
                      {mask(formatMoney(a.balanceMinor, a.currency))}
                    </p>
                  </Link>
                ))}
              </div>
            </section>
          ) : null}

          <Section title={t('home.latest')}>
            {latest.isPending ? <SkeletonRows count={4} /> : null}
            {latest.isError ? <ErrorState error={latest.error} onRetry={() => void latest.refetch()} /> : null}
            {latest.isSuccess && latestItems.length === 0 ? (
              <Row>
                <span className="text-ink-muted">{t('history.empty')}</span>
              </Row>
            ) : null}
            {latestItems.map((tx) => (
              <TransactionRow key={tx.id} tx={tx} lookups={lookups} timezone={timezone} masked={hidden} />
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
        </div>

        <div className="min-w-0 lg:col-span-5">
          <YearCard />

          <BudgetCard />

          <ShoppingCard />

          {/* Circles belong to the user across households: owner or adult in any of them. */}
          {me.households.some((h) => h.myRole === 'owner' || h.myRole === 'adult') ? (
            <Suspense fallback={null}>
              <HomeCircles />
            </Suspense>
          ) : null}

          <UpcomingCard />

          <DebtsCard masked={hidden} />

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
        </div>
      </div>

      {/* Household switcher sheet */}
      <Sheet open={switchOpen} onClose={() => setSwitchOpen(false)} title={t('home.switchHousehold')}>
        <div className="overflow-hidden rounded-2xl bg-surface">
          {me.households.map((h) => {
            const activeH = h.id === household.id;
            return (
              <button
                key={h.id}
                type="button"
                className={`w-full text-left ${rowLink}`}
                onClick={() => {
                  haptic('selection');
                  setSelectedHouseholdId(h.id);
                  setSwitchOpen(false);
                }}
              >
                <Row>
                  <span className="min-w-0 flex-1 truncate font-medium">{h.name}</span>
                  {activeH ? <Check size={18} className="shrink-0 text-accent" aria-hidden="true" /> : null}
                </Row>
              </button>
            );
          })}
        </div>
      </Sheet>

      {/* Quick smart-entry sheet (Receipt QR or Bank SMS) */}
      <Sheet open={scanOpen} onClose={() => setScanOpen(false)} title={t('home.scanSheetTitle')}>
        <div className="flex flex-col gap-2">
          <Link
            to="/tx/receipt"
            onClick={() => setScanOpen(false)}
            className="flex min-h-14 items-center gap-3 rounded-2xl bg-surface px-4 py-3 font-medium text-ink hover:bg-surface-muted"
          >
            <span className="inline-flex size-10 items-center justify-center rounded-full bg-accent-soft text-accent">
              <ScanLine size={20} aria-hidden="true" />
            </span>
            <span className="flex-1">{t('home.scanReceipt')}</span>
            <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
          </Link>
          <Link
            to="/tx/bank"
            onClick={() => setScanOpen(false)}
            className="flex min-h-14 items-center gap-3 rounded-2xl bg-surface px-4 py-3 font-medium text-ink hover:bg-surface-muted"
          >
            <span className="inline-flex size-10 items-center justify-center rounded-full bg-accent-soft text-accent">
              <MessageSquareText size={20} aria-hidden="true" />
            </span>
            <span className="flex-1">{t('home.fromBank')}</span>
            <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
          </Link>
        </div>
      </Sheet>
    </>
  );
}

/**
 * Transfers and loans that wait for my acknowledgment, at the top of Home. The balance already
 * includes them; the hint says so.
 */
function PendingConfirmations({ items, lookups, masked }: { items: readonly Transaction[]; lookups: Lookups; masked: boolean }) {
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
              <TransactionAmount tx={tx} lookups={lookups} masked={masked} />
            </Link>
            <ConfirmActions tx={tx} compact onDecidedElsewhere={() => setDecidedElsewhere(true)} />
          </li>
        ))}
      </ul>
    </Section>
  );
}

/** My own transactions the other side rejected: each opens its page, where it is fixed or deleted. */
function RejectedMine({ items, lookups, masked }: { items: readonly Transaction[]; lookups: Lookups; masked: boolean }) {
  const { t } = useT();
  const { timezone } = useCurrentHousehold();
  if (items.length === 0) return null;
  return (
    <Section title={t('rejected.title')} footer={t('rejected.hint')} className="[&>div]:ring-2 [&>div]:ring-danger/40">
      {items.map((tx) => (
        <TransactionRow key={tx.id} tx={tx} lookups={lookups} timezone={timezone} masked={masked} />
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
function DebtsCard({ masked }: { masked: boolean }) {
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
              {masked ? MASKED_AMOUNT : formatMoney(amount, currency)}
            </span>
          ))}
          {!masked ? <ApproxLine amounts={map} className="text-right" /> : null}
        </span>
      </Row>
    ) : null;
  return (
    <Section title={t('home.debts')}>
      {debts.isPending ? (
        <Row>
          <SkeletonLine className="h-4 w-40" />
        </Row>
      ) : null}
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

function QuickAdd({ to, icon, label }: { to: string; icon: ReactNode; label: string }) {
  return (
    <Link
      to={to}
      className="flex min-h-16 flex-col items-center justify-center gap-1 rounded-2xl border border-line/60 bg-surface px-1 py-2 text-[12px] font-medium text-ink transition-colors hover:border-accent/40 hover:bg-surface-muted"
    >
      <span className="inline-flex size-8 items-center justify-center rounded-full bg-accent-soft text-accent">{icon}</span>
      <span className="truncate">{label}</span>
    </Link>
  );
}
