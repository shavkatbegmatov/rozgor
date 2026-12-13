import { Link } from 'react-router';
import { ChevronRight, ShoppingCart } from 'lucide-react';
import { useShoppingList } from '../../api/shopping';
import { useT } from '../../i18n/context';
import { useCurrentHousehold } from '../households/current';

/** Titles shown on the card: the first few things to buy, in the list's order. */
const PREVIEW = 3;

/**
 * Home's «Xarid roʻyxati» card: how many things are to buy, the first few of them and how many are
 * bought, or a short invitation when the list is empty; it opens the list. Only the read hook ships
 * with Home (api/shopping.ts) — the screen and its writes are a lazy chunk. Nothing while loading or
 * when the list cannot be read (Home goes on without it); a child has their own app and never gets here.
 */
export function ShoppingCard() {
  const { t } = useT();
  const current = useCurrentHousehold();
  const readable = current.can('ledger.read');
  const list = useShoppingList(current.household.id, { enabled: readable });
  if (!readable || !list.data) return null;
  // The server lists the things to buy first, oldest first.
  const toBuy = list.data.items.filter((i) => i.boughtAt === null);
  const bought = list.data.items.length - toBuy.length;
  const status = [
    toBuy.length > 0 ? t('home.shopping.toBuy', { count: toBuy.length }) : bought > 0 ? t('home.shopping.allBought') : null,
    bought > 0 && toBuy.length > 0 ? t('home.shopping.bought', { count: bought }) : null,
  ].filter(Boolean);
  const preview = toBuy
    .slice(0, PREVIEW)
    .map((i) => i.title)
    .join(', ');

  return (
    <Link to="/shopping" className="mb-4 flex min-h-16 items-center gap-3 rounded-2xl bg-surface px-4 py-3 hover:bg-surface-muted">
      <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-full bg-accent-soft text-accent">
        <ShoppingCart size={20} aria-hidden="true" />
      </span>
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="font-semibold">{t('home.shopping.title')}</span>
        {status.length > 0 ? <span className="text-[13px] text-ink-muted">{status.join(' · ')}</span> : null}
        {preview ? (
          <span className="truncate text-[14px] text-ink">
            {preview}
            {toBuy.length > PREVIEW ? '…' : ''}
          </span>
        ) : null}
        {list.data.items.length === 0 ? <span className="text-[13px] text-ink-muted">{t('home.shopping.empty')}</span> : null}
      </span>
      <ChevronRight size={18} className="shrink-0 text-ink-muted" aria-hidden="true" />
    </Link>
  );
}
