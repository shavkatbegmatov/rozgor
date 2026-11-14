import { createElement } from 'react';
import { Banknote, CreditCard, Landmark, Smartphone, Wallet, type LucideIcon } from 'lucide-react';
import type { AccountType } from '../../api/types';

const ICONS: Record<AccountType, LucideIcon> = {
  cash: Banknote,
  card: CreditCard,
  deposit: Landmark,
  ewallet: Smartphone,
  other: Wallet,
};

export function AccountIcon({ type, size = 40 }: { type: AccountType; size?: number }) {
  return (
    <span
      className="inline-flex shrink-0 items-center justify-center rounded-full bg-surface-muted text-ink-muted"
      style={{ width: size, height: size }}
    >
      {createElement(ICONS[type] ?? Wallet, { size: Math.round(size * 0.5), 'aria-hidden': true })}
    </span>
  );
}
