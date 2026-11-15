import '../../i18n/more';
import '../../i18n/kids';
import { lazy, Suspense, type ReactNode } from 'react';
import { Link, NavLink, Route, Routes } from 'react-router';
import { ClockArrowDown, Plus, Settings, Target, Wallet } from 'lucide-react';
import type { MeResponse } from '../../api/types';
import { AppLayout, ScreenHeader } from '../../app/layout';
import { useT } from '../../i18n/context';
import { OnlineOr } from '../../offline/OnlineOr';
import { useShell } from '../../shell/ShellContext';
import { buttonClass } from '../../ui/buttonClass';
import { LoadingState } from '../../ui/ErrorState';
import { ChildHistoryScreen, ChildHomeScreen } from './ChildHome';
import { ChildNewTxScreen, ChildTxScreen } from './ChildEntry';
import { ChildGoalFormScreen, ChildGoalScreen } from './ChildGoal';
import { isChildRoot } from './model';

// Shared with the adult app, each in its own chunk.
const SettingsScreen = lazy(() => import('../settings/SettingsScreen').then((m) => ({ default: m.SettingsScreen })));
const BankEntryScreen = lazy(() => import('../smart/BankEntryScreen').then((m) => ({ default: m.BankEntryScreen })));
const ReceiptEntryScreen = lazy(() => import('../smart/ReceiptEntryScreen').then((m) => ({ default: m.ReceiptEntryScreen })));
const OutboxScreen = lazy(() => import('../../offline/OfflineScreens').then((m) => ({ default: m.OutboxScreen })));

/**
 * The app of a member whose role in the selected household is `child`: their wallet, their entries,
 * their goal — nothing of the family's finances, and no route to any of it (an adult URL typed by
 * hand lands on "Bu sahifa yoʻq"). The server shows a child nothing else either (contract).
 */
export function ChildApp({ me }: { me: MeResponse }) {
  return (
    <Routes>
      <Route element={<AppLayout tabBar={<ChildTabBar />} isRoot={isChildRoot} />}>
        <Route index element={<OnlineOr><ChildHomeScreen me={me} /></OnlineOr>} />
        <Route path="history" element={<OnlineOr><ChildHistoryScreen /></OnlineOr>} />
        <Route path="tx/new" element={<ChildNewTxScreen />} />
        <Route path="tx/bank" element={<Lazy><BankEntryScreen /></Lazy>} />
        <Route path="tx/receipt" element={<Lazy><ReceiptEntryScreen /></Lazy>} />
        <Route path="tx/:transactionId" element={<ChildTxScreen />} />
        <Route path="goal" element={<ChildGoalScreen />} />
        <Route path="goal/new" element={<ChildGoalFormScreen />} />
        <Route path="goal/:goalId/edit" element={<ChildGoalFormScreen />} />
        <Route path="outbox" element={<Lazy><OutboxScreen /></Lazy>} />
        <Route path="settings" element={<Lazy><SettingsScreen user={me.user} /></Lazy>} />
        <Route path="*" element={<ChildNotFound />} />
      </Route>
    </Routes>
  );
}

function Lazy({ children }: { children: ReactNode }) {
  return <Suspense fallback={<LoadingState />}>{children}</Suspense>;
}

const tabClass = ({ isActive }: { isActive: boolean }) =>
  'flex min-h-16 flex-1 flex-col items-center justify-center gap-0.5 text-[12px] font-medium ' + (isActive ? 'text-accent' : 'text-ink-muted');

/** Bigger targets than the adult bar; only what a child can use. */
function ChildTabBar() {
  const { t } = useT();
  const { haptic } = useShell();
  return (
    <nav aria-label={t('nav.label')} className="fixed inset-x-0 bottom-0 z-40 border-t border-line bg-surface pb-safe">
      <div className="mx-auto flex max-w-lg items-stretch px-[max(0.5rem,var(--inset-left))]">
        <NavLink to="/" end className={tabClass}>
          <Wallet size={24} aria-hidden="true" />
          {t('kids.nav.wallet')}
        </NavLink>
        <NavLink to="/history" className={tabClass}>
          <ClockArrowDown size={24} aria-hidden="true" />
          {t('nav.history')}
        </NavLink>
        <div className="flex flex-1 items-center justify-center">
          <Link
            to="/tx/new?type=expense"
            onClick={() => haptic('light')}
            aria-label={t('kids.spent')}
            className="-mt-6 inline-flex size-16 items-center justify-center rounded-full bg-accent text-accent-ink shadow-lg shadow-black/15 active:brightness-95"
          >
            <Plus size={30} aria-hidden="true" />
          </Link>
        </div>
        <NavLink to="/goal" className={tabClass}>
          <Target size={24} aria-hidden="true" />
          {t('kids.nav.goal')}
        </NavLink>
        <NavLink to="/settings" className={tabClass}>
          <Settings size={24} aria-hidden="true" />
          {t('nav.settings')}
        </NavLink>
      </div>
    </nav>
  );
}

function ChildNotFound() {
  const { t } = useT();
  return (
    <>
      <ScreenHeader title={t('kids.notFound')} back />
      <p className="mb-4 px-1 text-ink-muted">{t('kids.notFoundBody')}</p>
      <Link to="/" replace className={buttonClass('primary', true)}>
        {t('kids.toWallet')}
      </Link>
    </>
  );
}
