import { useT } from '../../i18n/context';
import { IconBadge } from '../../ui/CategoryIcon';
import { quickItemPressed, type QuickItem } from './quickEntry';

/**
 * «Tez yozish»: one row of the member's most frequent expenses under the amount. A tap fills the
 * category and the account (the form's own setters do it); the amount stays the user's. On a phone
 * the row scrolls sideways and snaps to the buttons; on a wider screen it wraps. What to show and
 * how to name it comes from quickEntry.ts.
 */
export function QuickEntryStrip({
  items,
  categoryId,
  accountId,
  onPick,
}: {
  items: readonly QuickItem[];
  categoryId: number | null;
  accountId: number | null;
  onPick: (item: QuickItem) => void;
}) {
  const { t } = useT();
  if (items.length === 0) return null;
  return (
    <div className="flex flex-col gap-1.5">
      {/* The group's own label says more for a screen reader; this one is for the eye. */}
      <span aria-hidden="true" className="px-1 text-[14px] font-medium text-ink-muted">
        {t('tx.quick.title')}
      </span>
      <div
        role="group"
        aria-label={t('tx.quick.group')}
        className="-mx-4 flex snap-x snap-mandatory scroll-px-4 gap-2 overflow-x-auto px-4 pb-1 [scrollbar-width:none] sm:mx-0 sm:flex-wrap sm:overflow-visible sm:px-0 sm:pb-0 [&::-webkit-scrollbar]:hidden"
      >
        {items.map((item) => {
          const pressed = quickItemPressed(item, { categoryId, accountId });
          return (
            <button
              key={`${item.categoryId}:${item.accountId}`}
              type="button"
              aria-pressed={pressed}
              aria-label={t('tx.quick.item', { category: item.category, account: item.account })}
              onClick={() => onPick(item)}
              className={
                'inline-flex min-h-11 max-w-[15rem] shrink-0 snap-start items-center gap-2.5 rounded-xl border py-1.5 pr-3.5 pl-2 text-left transition-colors ' +
                (pressed ? 'border-accent bg-accent-soft' : 'border-line bg-surface')
              }
            >
              <IconBadge icon={item.icon} size={32} tone={pressed ? 'accent' : 'muted'} />
              <span className="flex min-w-0 flex-col leading-tight">
                <span className={`truncate text-[15px] text-ink ${pressed ? 'font-medium' : ''}`}>{item.category}</span>
                <span className="truncate text-[12px] text-ink-muted">{item.account}</span>
              </span>
            </button>
          );
        })}
      </div>
    </div>
  );
}
