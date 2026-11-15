import { useEffect, useState } from 'react';
import { Link } from 'react-router';
import { ArrowDownLeft, ArrowUpRight, Pencil } from 'lucide-react';
import type { Gift, GiftTotal } from '../../api/types';
import { iconButton } from '../../app/navigation';
import { formatDay } from '../../lib/dateLabels';
import { formatDirected } from '../../lib/money';
import { clearFlash, peekFlash } from '../../lib/flash';
import { useGt, type GT } from './i18n';
import { GIFT_REPLAYED, personSummary } from './model';

/** One gift: who (unless the screen is about one person), the occasion and date, the amount with its direction. */
export function GiftItem({ t, gift, name, today, canEdit, showName = true }: { t: GT; gift: Gift; name: string; today: string; canEdit: boolean; showName?: boolean }) {
  const given = gift.direction === 'given';
  const occasion = gift.occasion || t('gift.noOccasion');
  const body = (
    <>
      <span className={`inline-flex size-9 shrink-0 items-center justify-center rounded-full ${given ? 'bg-surface-muted text-ink-muted' : 'bg-accent-soft text-accent'}`}>
        {given ? <ArrowUpRight size={18} aria-hidden="true" /> : <ArrowDownLeft size={18} aria-hidden="true" />}
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate font-medium">{showName ? name : occasion}</span>
        <span className="block truncate text-[13px] text-ink-muted">
          {[showName ? occasion : null, formatDay(t, gift.occurredOn, today), t(given ? 'gift.direction.given' : 'gift.direction.received')].filter(Boolean).join(' · ')}
        </span>
        {gift.note ? <span className="block truncate text-[13px] text-ink-muted italic">{gift.note}</span> : null}
      </span>
      <span className={`shrink-0 font-semibold tabular whitespace-nowrap ${given ? '' : 'text-accent'}`}>{formatDirected(gift.amountMinor, gift.currency, given ? 'out' : 'in')}</span>
    </>
  );
  return (
    <li className="flex min-h-12 items-center gap-3 px-4 py-2.5 [&+&]:border-t [&+&]:border-line">
      {showName ? (
        <Link to={`/gifts/people/${gift.counterpartyId}`} className="flex min-w-0 flex-1 items-center gap-3" aria-label={t('gift.person.open', { name })}>
          {body}
        </Link>
      ) : (
        <span className="flex min-w-0 flex-1 items-center gap-3">{body}</span>
      )}
      {canEdit ? (
        <Link to={`/gifts/${gift.id}`} className={`-mr-2 ${iconButton}`} aria-label={t('gift.edit', { name, occasion })}>
          <Pencil size={18} aria-hidden="true" />
        </Link>
      ) : null}
    </li>
  );
}

/** "Biz berganmiz: …" / "Ular berishgan: …" — the server's totals per currency. */
export function TotalsCard({ t, totals, label }: { t: GT; totals: readonly GiftTotal[]; label: string }) {
  const { given, received } = personSummary(t, totals);
  return (
    <section aria-label={label} className="mb-4 grid grid-cols-2 gap-3 rounded-2xl bg-surface px-4 py-4">
      <div>
        <p className="text-[13px] text-ink-muted">{t('gift.person.given')}</p>
        <p className="font-semibold tabular" data-testid="gift-given">
          {given}
        </p>
      </div>
      <div>
        <p className="text-[13px] text-ink-muted">{t('gift.person.received')}</p>
        <p className="font-semibold text-accent tabular" data-testid="gift-received">
          {received}
        </p>
      </div>
    </section>
  );
}

/** "Already saved" after a replayed `clientId` (the form came back here): what was actually saved. */
export function ReplayedNote() {
  const { t } = useGt();
  const [note] = useState(() => peekFlash<{ name: string; amount: string }>(GIFT_REPLAYED));
  useEffect(() => clearFlash(GIFT_REPLAYED), []);
  return note ? (
    <p role="status" className="mb-4 rounded-xl bg-accent-soft px-4 py-3 text-[14px] text-ink tabular">
      {t('gift.replayed', note)}
    </p>
  ) : null;
}
