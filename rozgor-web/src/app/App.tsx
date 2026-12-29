import { lazy, Suspense, useEffect, useLayoutEffect, useMemo, useState, type ReactNode } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { Link, Route, Routes } from 'react-router';
import { CloudOff, RotateCw, ShieldAlert, X } from 'lucide-react';
import { useMe } from '../api/queries';
import { isNetworkError } from '../api/errors';
import { EntryOr, OnlineOr } from '../offline/OnlineOr';
import { useConnection } from '../offline/online';
import { useKeepSnapshot, useOutboxReplay, useRefetchOnRecovery } from '../offline/session';
import { useOfflineEditing } from '../offline/editing';
import { useOutbox } from '../offline/outbox';
import { clearSessionMarker, dropSnapshot, readSnapshot, sessionMarker, snapshotLocale } from '../offline/snapshot';
import type { Household, Locale, Role } from '../api/types';
import type { CurrentHousehold } from '../features/households/current';
import type { MeResponse } from '../api/types';
import { AccountsScreen } from '../features/accounts/AccountsScreen';
import { HomeScreen } from '../features/home/HomeScreen';
import { CurrentHouseholdContext, makeCurrentHousehold } from '../features/households/current';
import { useSelectedHousehold } from '../features/households/selection';
import { HistoryScreen } from '../features/transactions/HistoryScreen';
import { I18nProvider } from '../i18n/I18nProvider';
import { useT } from '../i18n/context';
import { useShell } from '../shell/ShellContext';
import { Button } from '../ui/Button';
import { buttonClass } from '../ui/buttonClass';
import { ErrorState, LoadingState } from '../ui/ErrorState';
import { Splash } from '../ui/Splash';
import { AppLayout, ScreenHeader } from './layout';

// Less-used screens are split into their own chunks to keep the initial JS small. Each brings the
// dictionary strings only such screens use (i18n/more.ts), loaded alongside it.
const withStrings = <T,>(screen: Promise<T>): Promise<T> => Promise.all([screen, import('../i18n/more')]).then(([m]) => m);
// The transaction form is the most used of them: it is fetched in the background once the app is up
// (preloadTransactionForm), so opening it does not wait for the network.
const loadTransactionForm = () => withStrings(import('../features/transactions/TransactionFormScreen'));
const NewTransactionScreen = lazy(() => loadTransactionForm().then((m) => ({ default: m.NewTransactionScreen })));
const EditTransactionScreen = lazy(() => loadTransactionForm().then((m) => ({ default: m.EditTransactionScreen })));
// Only before signing in / before the first household: never needed again in a session.
const LoginScreen = lazy(() => withStrings(import('../features/login/LoginScreen')).then((m) => ({ default: m.LoginScreen })));
const OnboardingScreen = lazy(() => withStrings(import('../features/households/OnboardingScreen')).then((m) => ({ default: m.OnboardingScreen })));
const SettingsScreen = lazy(() => withStrings(import('../features/settings/SettingsScreen')).then((m) => ({ default: m.SettingsScreen })));
const CategoriesScreen = lazy(() => withStrings(import('../features/categories/CategoriesScreen')).then((m) => ({ default: m.CategoriesScreen })));
const HouseholdScreen = lazy(() => withStrings(import('../features/households/HouseholdScreen')).then((m) => ({ default: m.HouseholdScreen })));
const NewHouseholdScreen = lazy(() =>
  withStrings(import('../features/households/NewHouseholdScreen')).then((m) => ({ default: m.NewHouseholdScreen })),
);
const SummaryScreen = lazy(() => withStrings(import('../features/summary/SummaryScreen')).then((m) => ({ default: m.SummaryScreen })));
const AccountNewScreen = lazy(() =>
  withStrings(import('../features/accounts/AccountManageScreens')).then((m) => ({ default: m.AccountNewScreen })),
);
const AccountDetailScreen = lazy(() =>
  withStrings(import('../features/accounts/AccountManageScreens')).then((m) => ({ default: m.AccountDetailScreen })),
);
const DebtsScreen = lazy(() => withStrings(import('../features/debts/DebtsScreen')).then((m) => ({ default: m.DebtsScreen })));
const NewDebtScreen = lazy(() => withStrings(import('../features/debts/DebtFormScreen')).then((m) => ({ default: m.NewDebtScreen })));
const CounterpartiesScreen = lazy(() =>
  withStrings(import('../features/debts/CounterpartiesScreen')).then((m) => ({ default: m.CounterpartiesScreen })),
);
const UtilitiesScreen = lazy(() => withStrings(import('../features/utilities/UtilitiesScreen')).then((m) => ({ default: m.UtilitiesScreen })));
const ServiceScreen = lazy(() => withStrings(import('../features/utilities/ServiceScreen')).then((m) => ({ default: m.ServiceScreen })));
const NewServiceScreen = lazy(() => withStrings(import('../features/utilities/ServiceFormScreen')).then((m) => ({ default: m.NewServiceScreen })));
const EditServiceScreen = lazy(() => withStrings(import('../features/utilities/ServiceFormScreen')).then((m) => ({ default: m.EditServiceScreen })));
const RecurringScreen = lazy(() => withStrings(import('../features/utilities/RecurringScreen')).then((m) => ({ default: m.RecurringScreen })));
const NewRuleScreen = lazy(() => withStrings(import('../features/utilities/RecurringFormScreen')).then((m) => ({ default: m.NewRuleScreen })));
const EditRuleScreen = lazy(() => withStrings(import('../features/utilities/RecurringFormScreen')).then((m) => ({ default: m.EditRuleScreen })));
const PocketScreen = lazy(() => withStrings(import('../features/pocket/PocketScreen')).then((m) => ({ default: m.PocketScreen })));
const pocketForm = () => withStrings(import('../features/pocket/PocketFormScreen'));
const NewPocketScreen = lazy(() => pocketForm().then((m) => ({ default: m.NewPocketScreen })));
const EditPocketScreen = lazy(() => pocketForm().then((m) => ({ default: m.EditPocketScreen })));
const BudgetsScreen = lazy(() => withStrings(import('../features/planning/BudgetsScreen')).then((m) => ({ default: m.BudgetsScreen })));
const GoalsScreen = lazy(() => withStrings(import('../features/planning/GoalsScreen')).then((m) => ({ default: m.GoalsScreen })));
const NewGoalScreen = lazy(() => withStrings(import('../features/planning/GoalFormScreen')).then((m) => ({ default: m.NewGoalScreen })));
const EditGoalScreen = lazy(() => withStrings(import('../features/planning/GoalFormScreen')).then((m) => ({ default: m.EditGoalScreen })));
const AnalyticsScreen = lazy(() => withStrings(import('../features/planning/AnalyticsScreen')).then((m) => ({ default: m.AnalyticsScreen })));
const YearScreen = lazy(() => withStrings(import('../features/planning/YearScreen')).then((m) => ({ default: m.YearScreen })));
const NetWorthScreen = lazy(() => withStrings(import('../features/planning/NetWorthScreen')).then((m) => ({ default: m.NetWorthScreen })));
const UpcomingScreen = lazy(() => withStrings(import('../features/planning/UpcomingScreen')).then((m) => ({ default: m.UpcomingScreen })));
const ExportScreen = lazy(() => withStrings(import('../features/planning/ExportScreen')).then((m) => ({ default: m.ExportScreen })));
const DebtDetailScreen = lazy(() => withStrings(import('../features/debts/DebtDetailScreen')).then((m) => ({ default: m.DebtDetailScreen })));
const circles = () => withStrings(import('../features/circles/CirclesScreen'));
const CirclesScreen = lazy(() => circles().then((m) => ({ default: m.CirclesScreen })));
const NewCircleScreen = lazy(() => circles().then((m) => ({ default: m.NewCircleScreen })));
const CircleScreen = lazy(() => withStrings(import('../features/circles/CircleScreen')).then((m) => ({ default: m.CircleScreen })));
const potForm = () => withStrings(import('../features/circles/PotFormScreen'));
const NewPotScreen = lazy(() => potForm().then((m) => ({ default: m.NewPotScreen })));
const EditPotScreen = lazy(() => potForm().then((m) => ({ default: m.EditPotScreen })));
const PotScreen = lazy(() => withStrings(import('../features/circles/PotScreen')).then((m) => ({ default: m.PotScreen })));
const entryForm = () => withStrings(import('../features/circles/EntryFormScreen'));
const NewEntryScreen = lazy(() => entryForm().then((m) => ({ default: m.NewEntryScreen })));
const EditEntryScreen = lazy(() => entryForm().then((m) => ({ default: m.EditEntryScreen })));
// Gap (navbatli jamgʻarma): its own chunks, opened only from a circle (or a bot link).
const GapScreen = lazy(() => withStrings(import('../features/circles/GapScreen')).then((m) => ({ default: m.GapScreen })));
const NewGapScreen = lazy(() => withStrings(import('../features/circles/GapFormScreen')).then((m) => ({ default: m.NewGapScreen })));
const SharedUtilityPayScreen = lazy(() => withStrings(import('../features/sharedUtilities/PayScreen')).then((m) => ({ default: m.PayScreen })));
const GiftsScreen = lazy(() => withStrings(import('../features/gifts/GiftsScreen')).then((m) => ({ default: m.GiftsScreen })));
const giftForm = () => withStrings(import('../features/gifts/GiftFormScreen'));
const NewGiftScreen = lazy(() => giftForm().then((m) => ({ default: m.NewGiftScreen })));
const EditGiftScreen = lazy(() => giftForm().then((m) => ({ default: m.EditGiftScreen })));
// Phase 6: the child's own app, the parents' "Bolalar", smart entry and the offline screens.
const ChildApp = lazy(() => import('../features/kids/ChildApp').then((m) => ({ default: m.ChildApp })));
const KidsScreen = lazy(() => withStrings(import('../features/kids/KidsScreen')).then((m) => ({ default: m.KidsScreen })));
const BankEntryScreen = lazy(() => withStrings(import('../features/smart/BankEntryScreen')).then((m) => ({ default: m.BankEntryScreen })));
const IngestTokensScreen = lazy(() => withStrings(import('../features/smart/IngestTokensScreen')).then((m) => ({ default: m.IngestTokensScreen })));
const ReceiptEntryScreen = lazy(() => withStrings(import('../features/smart/ReceiptEntryScreen')).then((m) => ({ default: m.ReceiptEntryScreen })));
const offlineScreens = () => withStrings(import('../offline/OfflineScreens'));
const OutboxScreen = lazy(() => offlineScreens().then((m) => ({ default: m.OutboxScreen })));
const OfflineApp = lazy(() => offlineScreens().then((m) => ({ default: m.OfflineApp })));
const ForeignOutboxGate = lazy(() => offlineScreens().then((m) => ({ default: m.ForeignOutboxGate })));
// Expert mode: a full-screen workbench outside the app layout, with its own strings (lazy as well).
const ExpertRoute = lazy(() => withStrings(import('../features/expert/ExpertRoute')).then((m) => ({ default: m.ExpertRoute })));
// «Oilaviy xarid roʻyxati»: its own chunk with its strings; Home's card only links to it.
const ShoppingScreen = lazy(() => withStrings(import('../features/shopping/ShoppingScreen')).then((m) => ({ default: m.ShoppingScreen })));
const GiftPersonScreen = lazy(() => withStrings(import('../features/gifts/GiftPersonScreen')).then((m) => ({ default: m.GiftPersonScreen })));

/**
 * Session gate:
 *   loading            → splash (same markup as index.html, so no jump)
 *   server not reached → the offline app (OfflineStart), until it answers
 *   not signed in      → Login (browser) / "could not sign in" (Telegram)
 *   no households      → Onboarding
 *   otherwise          → routed app
 */
export function App() {
  const me = useMe();
  const { kind } = useShell();
  const editingOffline = useOfflineEditing();
  const [startedOffline, setStartedOffline] = useState(false);
  const link = useConnection();
  useRefetchOnRecovery();
  // Only while nothing is known about the session: a later check that fails (the app was already open)
  // must not take away the screen, and what is being typed there.
  const unknown = me.data === undefined;
  const offlineNow = unknown && (me.isPending ? me.fetchStatus === 'paused' || link !== 'online' : isNetworkError(me.error));
  if (offlineNow && !startedOffline) setStartedOffline(true);
  // The session is known to be gone: the offline app must not open for that user any more.
  const signedOut = me.isSuccess && me.data === null;
  useEffect(() => {
    if (signedOut) clearSessionMarker();
  }, [signedOut]);

  // No connection (or no answer from the server) at start: the session cannot be checked. With a
  // snapshot of this device's last household the outbox and the short entry form still work; otherwise
  // a calm explanation. A form being filled in offline stays until the user leaves it, even when the
  // connection is back.
  if (offlineNow || (startedOffline && editingOffline)) return <OfflineStart onRetry={() => void me.refetch()} />;
  if (me.isPending) return <Splash />;
  if (me.isError && unknown) {
    return (
      <div className="flex min-h-dvh items-center justify-center pt-safe pb-safe px-safe">
        <ErrorState error={me.error} onRetry={() => void me.refetch()} />
      </div>
    );
  }
  if (!me.data) {
    return (
      <I18nProvider locale={signedOutLocale()}>
        {kind === 'telegram' ? (
          <TelegramAuthFailed onRetry={() => void me.refetch()} />
        ) : (
          <Suspense fallback={<Splash />}>
            <LoginScreen />
          </Suspense>
        )}
      </I18nProvider>
    );
  }

  return (
    <I18nProvider locale={me.data.user.locale}>
      {me.data.households.length === 0 ? (
        <Suspense fallback={<Splash />}>
          <OnboardingScreen user={me.data.user} />
        </Suspense>
      ) : (
        <SignedIn me={me.data} />
      )}
    </I18nProvider>
  );
}

function SignedIn({ me }: { me: MeResponse }) {
  const { selected } = useSelectedHousehold(me.households);
  const current = useMemo(() => (selected ? makeCurrentHousehold(selected, me) : null), [selected, me]);
  const outbox = useOutbox();
  // Another user's unsent items on this device: asked about before anything else (never wiped silently).
  const foreign = outbox.items.length > 0 && outbox.userId !== me.user.id ? outbox.items.length : 0;
  const isChild = current?.household.myRole === 'child';
  // The adult form's chunk is fetched ahead only for adults.
  useEffect(() => (isChild === false ? preloadTransactionForm() : undefined), [isChild]);
  useOutboxReplay(me, foreign === 0);
  if (!current) return null;
  if (foreign > 0) {
    return (
      <Suspense fallback={<Splash />}>
        <ForeignOutboxGate count={foreign} />
      </Suspense>
    );
  }
  // A child here gets the child's app; the same user may be an adult in their other household.
  if (isChild) {
    return (
      <CurrentHouseholdContext.Provider value={current}>
        <RoleGate household={current.household}>
          <KeepSnapshot me={me} current={current} />
          <Suspense fallback={<Splash />}>
            <ChildApp me={me} />
          </Suspense>
        </RoleGate>
      </CurrentHouseholdContext.Provider>
    );
  }
  return (
    <CurrentHouseholdContext.Provider value={current}>
      <RoleGate household={current.household}>
      <KeepSnapshot me={me} current={current} />
      <Routes>
        {current.can('expert') ? <Route path="expert" element={<Suspense fallback={<Splash />}><ExpertRoute /></Suspense>} /> : null}
        <Route element={<AppLayout />}>
          <Route index element={<OnlineOr><HomeScreen me={me} /></OnlineOr>} />
          <Route path="history" element={<OnlineOr><HistoryScreen /></OnlineOr>} />
          <Route path="tx/new" element={<EntryOr><Lazy><NewTransactionScreen /></Lazy></EntryOr>} />
          <Route path="tx/bank" element={<Lazy><BankEntryScreen /></Lazy>} />
          <Route path="tx/receipt" element={<Lazy><ReceiptEntryScreen /></Lazy>} />
          <Route path="tx/:transactionId" element={<Lazy><EditTransactionScreen /></Lazy>} />
          <Route path="outbox" element={<Lazy><OutboxScreen /></Lazy>} />
          <Route path="kids" element={<Lazy><KidsScreen /></Lazy>} />
          <Route path="accounts" element={<OnlineOr><AccountsScreen /></OnlineOr>} />
          <Route path="accounts/new" element={<Lazy><AccountNewScreen /></Lazy>} />
          <Route path="accounts/:accountId" element={<Lazy><AccountDetailScreen /></Lazy>} />
          <Route path="summary" element={<Lazy><SummaryScreen /></Lazy>} />
          <Route path="debts" element={<Lazy><DebtsScreen /></Lazy>} />
          <Route path="debts/new" element={<Lazy><NewDebtScreen /></Lazy>} />
          <Route path="debts/counterparties" element={<Lazy><CounterpartiesScreen /></Lazy>} />
          <Route path="debts/:debtId" element={<Lazy><DebtDetailScreen /></Lazy>} />
          <Route path="utilities" element={<Lazy><UtilitiesScreen /></Lazy>} />
          <Route path="utilities/services/new" element={<Lazy><NewServiceScreen /></Lazy>} />
          <Route path="utilities/services/:serviceId" element={<Lazy><ServiceScreen /></Lazy>} />
          <Route path="utilities/services/:serviceId/edit" element={<Lazy><EditServiceScreen /></Lazy>} />
          <Route path="recurring" element={<Lazy><RecurringScreen /></Lazy>} />
          <Route path="recurring/new" element={<Lazy><NewRuleScreen /></Lazy>} />
          <Route path="recurring/:ruleId" element={<Lazy><EditRuleScreen /></Lazy>} />
          <Route path="pocket-money" element={<Lazy><PocketScreen /></Lazy>} />
          <Route path="pocket-money/new" element={<Lazy><NewPocketScreen /></Lazy>} />
          <Route path="pocket-money/:ruleId" element={<Lazy><EditPocketScreen /></Lazy>} />
          <Route path="shopping" element={<Lazy><ShoppingScreen /></Lazy>} />
          <Route path="budgets" element={<Lazy><BudgetsScreen /></Lazy>} />
          <Route path="goals" element={<Lazy><GoalsScreen /></Lazy>} />
          <Route path="goals/new" element={<Lazy><NewGoalScreen /></Lazy>} />
          <Route path="goals/:goalId/edit" element={<Lazy><EditGoalScreen /></Lazy>} />
          <Route path="analytics" element={<Lazy><AnalyticsScreen /></Lazy>} />
          <Route path="analytics/year" element={<Lazy><YearScreen /></Lazy>} />
          <Route path="analytics/net-worth" element={<Lazy><NetWorthScreen /></Lazy>} />
          <Route path="upcoming" element={<Lazy><UpcomingScreen /></Lazy>} />
          <Route path="export" element={<Lazy><ExportScreen /></Lazy>} />
          <Route path="circles" element={<Lazy><CirclesScreen /></Lazy>} />
          <Route path="circles/new" element={<Lazy><NewCircleScreen /></Lazy>} />
          <Route path="circles/:circleId" element={<Lazy><CircleScreen /></Lazy>} />
          <Route path="circles/:circleId/pots/new" element={<Lazy><NewPotScreen /></Lazy>} />
          <Route path="circles/:circleId/pots/:potId" element={<Lazy><PotScreen /></Lazy>} />
          <Route path="circles/:circleId/pots/:potId/edit" element={<Lazy><EditPotScreen /></Lazy>} />
          <Route path="circles/:circleId/pots/:potId/entries/new" element={<Lazy><NewEntryScreen /></Lazy>} />
          <Route path="circles/:circleId/pots/:potId/entries/:entryId" element={<Lazy><EditEntryScreen /></Lazy>} />
          <Route path="circles/:circleId/gaps/new" element={<Lazy><NewGapScreen /></Lazy>} />
          <Route path="circles/:circleId/gaps/:gapId" element={<Lazy><GapScreen /></Lazy>} />
          <Route path="circles/:circleId/shared-utilities/:shareId/pay" element={<Lazy><SharedUtilityPayScreen /></Lazy>} />
          <Route path="gifts" element={<Lazy><GiftsScreen /></Lazy>} />
          <Route path="gifts/new" element={<Lazy><NewGiftScreen /></Lazy>} />
          <Route path="gifts/people/:counterpartyId" element={<Lazy><GiftPersonScreen /></Lazy>} />
          <Route path="gifts/:giftId" element={<Lazy><EditGiftScreen /></Lazy>} />
          <Route path="settings" element={<Lazy><SettingsScreen user={me.user} /></Lazy>} />
          <Route path="settings/categories" element={<Lazy><CategoriesScreen /></Lazy>} />
          <Route path="settings/ingest" element={<Lazy><IngestTokensScreen /></Lazy>} />
          <Route path="households/new" element={<Lazy><NewHouseholdScreen user={me.user} /></Lazy>} />
          <Route path="households/:householdId" element={<Lazy><HouseholdScreen /></Lazy>} />
          <Route path="*" element={<NotFound />} />
        </Route>
      </Routes>
      </RoleGate>
    </CurrentHouseholdContext.Provider>
  );
}

/** The role last rendered per household (this session). */
const renderedRoles = new Map<number, Role>();

/**
 * The user's role in this household changed while the app is open (either way): its cached ledger,
 * planning and other household data and its offline snapshot go before the new app renders, so a
 * new child never sees cached adult data and the snapshot never keeps accounts they may not see.
 */
function RoleGate({ household, children }: { household: Household; children: ReactNode }) {
  const queryClient = useQueryClient();
  const known = renderedRoles.get(household.id);
  const changed = known !== undefined && known !== household.myRole;
  const [, rerender] = useState(0);
  useLayoutEffect(() => {
    if (!changed) {
      renderedRoles.set(household.id, household.myRole);
      return;
    }
    queryClient.removeQueries({ predicate: (q) => q.queryKey[1] === household.id && q.queryKey[0] !== 'household' });
    dropSnapshot(household.id);
    renderedRoles.set(household.id, household.myRole);
    // eslint-disable-next-line react-hooks/set-state-in-effect -- render again once the old data is gone, before paint
    rerender((n) => n + 1);
  }, [changed, queryClient, household.id, household.myRole]);
  return changed ? null : children;
}

function KeepSnapshot({ me, current }: { me: MeResponse; current: CurrentHousehold }) {
  useKeepSnapshot(me, current);
  return null;
}

/** Started with no connection: the offline app from this device's snapshot, or an explanation. */
function OfflineStart({ onRetry }: { onRetry: () => void }) {
  const { t } = useT();
  const offline = useConnection() === 'offline';
  const snapshot = readSnapshot();
  // Only for the user last signed in here, while their session is not known to be gone.
  if (snapshot && sessionMarker() === snapshot.userId) {
    return (
      <Suspense fallback={<Splash />}>
        <OfflineApp snapshot={snapshot} onRetry={onRetry} />
      </Suspense>
    );
  }
  return (
    <div className="flex min-h-dvh items-center justify-center pt-safe pb-safe px-safe">
      <div className="flex max-w-sm flex-col items-center gap-4 text-center" role="status">
        <CloudOff size={36} className="text-ink-muted" aria-hidden="true" />
        <h1 className="text-[20px] font-semibold">{t(offline ? 'offline.startTitle' : 'offline.startTitleServer')}</h1>
        <p className="text-ink-muted">{t(offline ? 'offline.startBody' : 'offline.startBodyServer')}</p>
        <Button variant="secondary" onClick={onRetry} icon={<RotateCw size={18} aria-hidden="true" />}>
          {t('common.retry')}
        </Button>
      </div>
    </div>
  );
}

/**
 * Signed out (login, a failed Telegram sign-in): the language of the user last signed in here (their
 * offline snapshot keeps it); a device nobody signed in on yet: Russian for a Russian device, else
 * Uzbek — as the bot answers someone it does not know.
 */
function signedOutLocale(): Locale {
  const last = snapshotLocale();
  if (last) return last;
  return typeof navigator !== 'undefined' && /^ru\b/i.test(navigator.language) ? 'ru' : 'uz';
}

/** Fetches the transaction form's chunk shortly after the first screen (a failure is retried on open). */
function preloadTransactionForm() {
  const handle = setTimeout(() => void loadTransactionForm().catch(() => undefined), 800);
  return () => clearTimeout(handle);
}

function Lazy({ children }: { children: ReactNode }) {
  return <Suspense fallback={<LoadingState />}>{children}</Suspense>;
}

function NotFound() {
  const { t } = useT();
  return (
    <>
      <ScreenHeader title={t('notFound.title')} back />
      <Link to="/" replace className={buttonClass('secondary', true)}>
        {t('notFound.home')}
      </Link>
    </>
  );
}

function TelegramAuthFailed({ onRetry }: { onRetry: () => void }) {
  const { t } = useT();
  const { webApp } = useShell();
  return (
    <div className="flex min-h-dvh items-center justify-center pt-safe pb-safe px-safe">
      <div className="flex max-w-sm flex-col items-center gap-4 text-center" role="alert">
        <ShieldAlert size={36} className="text-ink-muted" aria-hidden="true" />
        <h1 className="text-[20px] font-semibold">{t('auth.failedTitle')}</h1>
        <p className="text-ink-muted">{t('auth.failedBody')}</p>
        <div className="flex w-full flex-col gap-2">
          <Button block onClick={onRetry} icon={<RotateCw size={18} aria-hidden="true" />}>
            {t('common.retry')}
          </Button>
          {webApp ? (
            <Button variant="secondary" block onClick={() => webApp.close()} icon={<X size={18} aria-hidden="true" />}>
              {t('auth.close')}
            </Button>
          ) : null}
        </div>
      </div>
    </div>
  );
}
