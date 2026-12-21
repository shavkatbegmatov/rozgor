import { useContext } from 'react';
import { Link, NavLink } from 'react-router';
import {
  BookHeart,
  CalendarClock,
  CalendarDays,
  ChartBar,
  ChartColumn,
  ClockArrowDown,
  HandCoins,
  House,
  PiggyBank,
  Plus,
  Settings,
  ShoppingCart,
  Table2,
  Target,
  TrendingUp,
  UsersRound,
  Wallet,
} from 'lucide-react';
import { CurrentHouseholdContext } from '../features/households/current';
import { useT } from '../i18n/context';

const sideLinkClass = ({ isActive }: { isActive: boolean }) =>
  'flex min-h-10 items-center gap-3 rounded-xl px-3 text-[14px] font-medium transition-colors ' +
  (isActive ? 'bg-accent-soft text-accent' : 'text-ink hover:bg-surface-muted');

/**
 * Fixed desktop sidebar (≥ 1024 px, browser shell only). Lazy-loaded so phones, Telegram Mini App
 * and the initial JS bundle never pay for its icons or strings.
 */
export function DesktopSidebar() {
  const { t } = useT();
  const current = useContext(CurrentHouseholdContext);
  if (!current) return null;
  const canWrite = current.can('tx.write');
  const canRead = current.can('ledger.read');
  const hasCircles = current.me.households.some((h) => h.myRole === 'owner' || h.myRole === 'adult');
  const hasExpert = current.can('expert');

  return (
    <aside
      aria-label={t('nav.sidebar')}
      className="fixed inset-y-0 left-0 z-30 hidden w-64 flex-col border-r border-line bg-surface px-3 py-5 lg:flex"
    >
      <Link to="/" className="mb-4 flex items-center gap-2.5 px-2">
        <img src="/icon.svg" alt="" width={32} height={32} className="rounded-lg" />
        <span className="min-w-0">
          <span className="block truncate text-[16px] leading-tight font-semibold tracking-tight">{t('nav.brand')}</span>
          <span className="block truncate text-[12px] text-ink-muted">{current.household.name}</span>
        </span>
      </Link>

      {canWrite ? (
        <Link
          to="/tx/new"
          className="mb-4 inline-flex min-h-11 items-center justify-center gap-2 rounded-xl bg-accent px-4 text-[15px] font-medium text-accent-ink shadow-xs transition-opacity hover:opacity-95"
        >
          <Plus size={18} aria-hidden="true" />
          <span>{t('nav.add')}</span>
        </Link>
      ) : null}

      <div className="flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto">
        <NavLink to="/" end className={sideLinkClass}>
          <House size={18} aria-hidden="true" />
          {t('nav.home')}
        </NavLink>
        <NavLink to="/history" className={sideLinkClass}>
          <ClockArrowDown size={18} aria-hidden="true" />
          {t('nav.history')}
        </NavLink>
        <NavLink to="/accounts" className={sideLinkClass}>
          <Wallet size={18} aria-hidden="true" />
          {t('nav.accounts')}
        </NavLink>

        {canRead ? (
          <>
            <p className="mt-4 mb-1 px-3 text-[11px] font-semibold tracking-wider text-section-title uppercase">{t('nav.sections')}</p>
            <NavLink to="/summary" className={sideLinkClass}>
              <ChartBar size={18} aria-hidden="true" />
              {t('sidebar.summary')}
            </NavLink>
            <NavLink to="/analytics" end className={sideLinkClass}>
              <ChartColumn size={18} aria-hidden="true" />
              {t('sidebar.analytics')}
            </NavLink>
            <NavLink to="/analytics/net-worth" className={sideLinkClass}>
              <TrendingUp size={18} aria-hidden="true" />
              {t('sidebar.netWorth')}
            </NavLink>
            <NavLink to="/upcoming" className={sideLinkClass}>
              <CalendarDays size={18} aria-hidden="true" />
              {t('sidebar.upcoming')}
            </NavLink>
            <NavLink to="/shopping" className={sideLinkClass}>
              <ShoppingCart size={18} aria-hidden="true" />
              {t('sidebar.shopping')}
            </NavLink>
            <NavLink to="/debts" className={sideLinkClass}>
              <HandCoins size={18} aria-hidden="true" />
              {t('sidebar.debts')}
            </NavLink>
            <NavLink to="/utilities" className={sideLinkClass}>
              <CalendarClock size={18} aria-hidden="true" />
              {t('sidebar.utilities')}
            </NavLink>
            <NavLink to="/budgets" className={sideLinkClass}>
              <PiggyBank size={18} aria-hidden="true" />
              {t('sidebar.budgets')}
            </NavLink>
            <NavLink to="/goals" className={sideLinkClass}>
              <Target size={18} aria-hidden="true" />
              {t('sidebar.goals')}
            </NavLink>
            {hasCircles ? (
              <NavLink to="/circles" className={sideLinkClass}>
                <UsersRound size={18} aria-hidden="true" />
                {t('sidebar.circles')}
              </NavLink>
            ) : null}
            <NavLink to="/gifts" className={sideLinkClass}>
              <BookHeart size={18} aria-hidden="true" />
              {t('sidebar.gifts')}
            </NavLink>
            {hasExpert ? (
              <NavLink to="/expert" className={sideLinkClass}>
                <Table2 size={18} aria-hidden="true" />
                {t('sidebar.expert')}
              </NavLink>
            ) : null}
          </>
        ) : null}
      </div>

      <div className="mt-3 border-t border-line pt-3">
        <NavLink to="/settings" className={sideLinkClass}>
          <Settings size={18} aria-hidden="true" />
          {t('nav.settings')}
        </NavLink>
      </div>
    </aside>
  );
}

export default DesktopSidebar;
