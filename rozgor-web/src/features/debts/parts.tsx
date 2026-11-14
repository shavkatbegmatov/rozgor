import { CalendarClock, Landmark, Store, UserRound, Users } from 'lucide-react';
import type { CounterpartyKind, Debt } from '../../api/types';
import { useT } from '../../i18n/context';
import { dueStatus } from './model';

/** Round icon for the other side of a debt (decorative: the name is always next to it). */
export function DebtIcon({ kind }: { kind: CounterpartyKind | 'internal' }) {
  const Icon = kind === 'shop' ? Store : kind === 'bank' ? Landmark : kind === 'internal' ? Users : UserRound;
  return (
    <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-full bg-surface-muted text-ink-muted">
      <Icon size={20} aria-hidden="true" />
    </span>
  );
}

/** "Muddati oʻtgan" / "Muddati yaqin" in words (with an icon), never colour alone. */
export function DueBadge({ debt, today }: { debt: Pick<Debt, 'dueOn' | 'balanceMinor' | 'closed'>; today: string }) {
  const { t } = useT();
  const status = dueStatus(debt, today);
  if (!status) return null;
  return (
    <span
      className={
        'inline-flex shrink-0 items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] font-medium ' +
        (status === 'overdue' ? 'border border-danger/40 text-danger' : 'bg-accent-soft text-ink')
      }
    >
      <CalendarClock size={12} aria-hidden="true" />
      {t(status === 'overdue' ? 'debts.overdue' : 'debts.dueSoon')}
    </span>
  );
}
