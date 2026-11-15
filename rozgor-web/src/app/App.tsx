import { lazy, Suspense, useMemo, type ReactNode } from 'react';
import { Link, Route, Routes } from 'react-router';
import { RotateCw, ShieldAlert, X } from 'lucide-react';
import { useMe } from '../api/queries';
import type { MeResponse } from '../api/types';
import { AccountsScreen } from '../features/accounts/AccountsScreen';
import { HomeScreen } from '../features/home/HomeScreen';
import { CurrentHouseholdContext, makeCurrentHousehold } from '../features/households/current';
import { OnboardingScreen } from '../features/households/OnboardingScreen';
import { useSelectedHousehold } from '../features/households/selection';
import { LoginScreen } from '../features/login/LoginScreen';
import { HistoryScreen } from '../features/transactions/HistoryScreen';
import { EditTransactionScreen, NewTransactionScreen } from '../features/transactions/TransactionFormScreen';
import { I18nProvider } from '../i18n/I18nProvider';
import { useT } from '../i18n/context';
import { useShell } from '../shell/ShellContext';
import { Button } from '../ui/Button';
import { buttonClass } from '../ui/buttonClass';
import { ErrorState, LoadingState } from '../ui/ErrorState';
import { Splash } from '../ui/Splash';
import { AppLayout, ScreenHeader } from './layout';

// Less-used screens are split into their own chunks to keep the initial JS small.
const SettingsScreen = lazy(() => import('../features/settings/SettingsScreen').then((m) => ({ default: m.SettingsScreen })));
const CategoriesScreen = lazy(() => import('../features/categories/CategoriesScreen').then((m) => ({ default: m.CategoriesScreen })));
const HouseholdScreen = lazy(() => import('../features/households/HouseholdScreen').then((m) => ({ default: m.HouseholdScreen })));
const NewHouseholdScreen = lazy(() =>
  import('../features/households/NewHouseholdScreen').then((m) => ({ default: m.NewHouseholdScreen })),
);
const SummaryScreen = lazy(() => import('../features/summary/SummaryScreen').then((m) => ({ default: m.SummaryScreen })));
const AccountNewScreen = lazy(() =>
  import('../features/accounts/AccountManageScreens').then((m) => ({ default: m.AccountNewScreen })),
);
const AccountDetailScreen = lazy(() =>
  import('../features/accounts/AccountManageScreens').then((m) => ({ default: m.AccountDetailScreen })),
);
const DebtsScreen = lazy(() => import('../features/debts/DebtsScreen').then((m) => ({ default: m.DebtsScreen })));
const NewDebtScreen = lazy(() => import('../features/debts/DebtFormScreen').then((m) => ({ default: m.NewDebtScreen })));
const CounterpartiesScreen = lazy(() =>
  import('../features/debts/CounterpartiesScreen').then((m) => ({ default: m.CounterpartiesScreen })),
);
const DebtDetailScreen = lazy(() => import('../features/debts/DebtDetailScreen').then((m) => ({ default: m.DebtDetailScreen })));

/**
 * Session gate:
 *   loading            → splash (same markup as index.html, so no jump)
 *   not signed in      → Login (browser) / "could not sign in" (Telegram)
 *   no households      → Onboarding
 *   otherwise          → routed app
 */
export function App() {
  const me = useMe();
  const { kind } = useShell();

  if (me.isPending) return <Splash />;
  if (me.isError) {
    return (
      <div className="flex min-h-dvh items-center justify-center pt-safe pb-safe px-safe">
        <ErrorState error={me.error} onRetry={() => void me.refetch()} />
      </div>
    );
  }
  if (!me.data) return kind === 'telegram' ? <TelegramAuthFailed onRetry={() => void me.refetch()} /> : <LoginScreen />;

  return (
    <I18nProvider locale={me.data.user.locale}>
      {me.data.households.length === 0 ? <OnboardingScreen user={me.data.user} /> : <SignedIn me={me.data} />}
    </I18nProvider>
  );
}

function SignedIn({ me }: { me: MeResponse }) {
  const { selected } = useSelectedHousehold(me.households);
  const current = useMemo(() => (selected ? makeCurrentHousehold(selected, me) : null), [selected, me]);
  if (!current) return null;
  return (
    <CurrentHouseholdContext.Provider value={current}>
      <Routes>
        <Route element={<AppLayout />}>
          <Route index element={<HomeScreen me={me} />} />
          <Route path="history" element={<HistoryScreen />} />
          <Route path="tx/new" element={<NewTransactionScreen />} />
          <Route path="tx/:transactionId" element={<EditTransactionScreen />} />
          <Route path="accounts" element={<AccountsScreen />} />
          <Route path="accounts/new" element={<Lazy><AccountNewScreen /></Lazy>} />
          <Route path="accounts/:accountId" element={<Lazy><AccountDetailScreen /></Lazy>} />
          <Route path="summary" element={<Lazy><SummaryScreen /></Lazy>} />
          <Route path="debts" element={<Lazy><DebtsScreen /></Lazy>} />
          <Route path="debts/new" element={<Lazy><NewDebtScreen /></Lazy>} />
          <Route path="debts/counterparties" element={<Lazy><CounterpartiesScreen /></Lazy>} />
          <Route path="debts/:debtId" element={<Lazy><DebtDetailScreen /></Lazy>} />
          <Route path="settings" element={<Lazy><SettingsScreen user={me.user} /></Lazy>} />
          <Route path="settings/categories" element={<Lazy><CategoriesScreen /></Lazy>} />
          <Route path="households/new" element={<Lazy><NewHouseholdScreen user={me.user} /></Lazy>} />
          <Route path="households/:householdId" element={<Lazy><HouseholdScreen /></Lazy>} />
          <Route path="*" element={<NotFound />} />
        </Route>
      </Routes>
    </CurrentHouseholdContext.Provider>
  );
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
