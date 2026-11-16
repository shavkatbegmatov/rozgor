import '../../i18n/smart';
import { ShoppingBasket } from 'lucide-react';
import { useT } from '../../i18n/context';
import { formatMoney } from '../../lib/money';
import type { ReceiptItem } from './api';
import { formatQuantity } from './model';

/** A short unit next to the quantity ("kg"); a long package description stays out of the line. */
const SHORT_UNIT = 12;

/**
 * A receipt's lines (chekdagi mahsulotlar): name, quantity × unit price, the line's total and its
 * discount. Collapsed by default — the amount above is what is recorded; the lines are details.
 */
export function ReceiptLines({ items, currency, open = false }: { items: readonly ReceiptItem[]; currency: string; open?: boolean }) {
  const { t } = useT();
  if (items.length === 0) return null;
  return (
    <details className="rounded-xl bg-surface px-4 py-3 text-[14px]" open={open}>
      <summary className="flex min-h-8 cursor-pointer items-center gap-2 text-ink">
        <ShoppingBasket size={18} aria-hidden="true" className="shrink-0 text-ink-muted" />
        <span className="flex-1">{t('smart.receipt.items', { count: items.length })}</span>
      </summary>
      <ul className="mt-2 flex flex-col divide-y divide-line" aria-label={t('smart.receipt.items', { count: items.length })}>
        {items.map((it) => {
          const unit = it.unit && it.unit.length <= SHORT_UNIT ? ` ${it.unit}` : '';
          return (
            <li key={it.position} className="flex items-start gap-3 py-2">
              <span className="min-w-0 flex-1">
                <span className="block break-words text-ink">{it.name}</span>
                <span className="block text-[13px] text-ink-muted tabular">
                  {t('smart.receipt.itemPrice', { quantity: formatQuantity(it.quantity) + unit, price: formatMoney(it.unitPriceMinor, currency) })}
                  {it.discountMinor > 0 ? ` · ${t('smart.receipt.itemDiscount', { amount: formatMoney(it.discountMinor, currency) })}` : ''}
                </span>
              </span>
              <span className="shrink-0 text-ink tabular">{formatMoney(it.totalMinor, currency)}</span>
            </li>
          );
        })}
      </ul>
    </details>
  );
}
