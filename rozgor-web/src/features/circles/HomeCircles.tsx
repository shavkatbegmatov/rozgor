import { useState } from 'react';
import { Link } from 'react-router';
import { ChevronRight, UsersRound } from 'lucide-react';
import type { CirclesOverview } from '../../api/types';
import { formatDay } from '../../lib/dateLabels';
import { dayKey } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { Row, Section } from '../../ui/Section';
import { useCurrentHousehold } from '../households/current';
import { useCirclesOverview } from './api';
import { useCt } from './i18n';
import { positionText } from './model';
import { EntryConfirm } from './parts';

const rowLink = 'block hover:bg-surface-muted active:bg-surface-muted';
// Home does not know the household's gap accounts (the gap screen does): the server refuses one.

/**
 * Home's circle part (lazy, only for owners and adults), from one request (getCirclesOverview):
 * transfers from other households awaiting my decision, next to the household's own confirmations;
 * then one line per circle where my households' position over the open pots is not zero.
 */
export default function HomeCircles() {
  const overview = useCirclesOverview();
  if (!overview.data) return null;
  return (
    <>
      <CirclePending items={overview.data.awaiting} />
      <CirclePositions items={overview.data.positions} />
    </>
  );
}

function CirclePending({ items }: { items: CirclesOverview['awaiting'] }) {
  const { t } = useCt();
  const { timezone, me } = useCurrentHousehold();
  const [decidedElsewhere, setDecidedElsewhere] = useState(false);
  if (items.length === 0 && !decidedElsewhere) return null;
  const today = dayKey(new Date(), timezone);
  // The receiving household is always one of mine: its own name is known here.
  const mine = (id: number | null) => me.households.find((h) => h.id === id)?.name ?? '…';
  return (
    <Section title={t('home.circle.pendingTitle')} footer={items.length > 0 ? t('home.circle.pendingHint') : undefined} className="[&>div]:ring-2 [&>div]:ring-accent/40">
      {decidedElsewhere ? (
        <p role="status" className="px-4 py-3 text-[14px] text-ink-muted">
          {t('entry.err.changed')}
        </p>
      ) : null}
      <ul aria-label={t('home.circle.pendingTitle')}>
        {items.map(({ circleId, circleName, potId, potTitle, potKind, fromLabel, entry }) => {
          const title = t('home.circle.pendingItem', { from: fromLabel, to: mine(entry.toHouseholdId) });
          return (
            <li key={entry.id} className="flex flex-col gap-2 px-4 py-3 [&+&]:border-t [&+&]:border-line">
              <Link to={potKind === 'gap' ? `/circles/${circleId}/gaps/${potId}` : `/circles/${circleId}/pots/${potId}`} className="flex items-start gap-3">
                <span className="min-w-0 flex-1">
                  <span className="block truncate font-medium">{title}</span>
                  <span className="block truncate text-[13px] text-ink-muted">
                    {[potTitle, circleName, t('entry.by', { name: entry.createdByName }), formatDay(t, entry.occurredOn, today)].join(' · ')}
                  </span>
                  {entry.note ? <span className="block truncate text-[13px] text-ink-muted italic">{entry.note}</span> : null}
                </span>
                <span className="shrink-0 font-semibold text-accent tabular whitespace-nowrap">{`+${formatMoney(entry.amountMinor, entry.currency)}`}</span>
              </Link>
              <EntryConfirm
                circleId={circleId}
                potId={potId}
                entry={entry}
                title={title}
                fromLabel={fromLabel}
                toLabel={mine(entry.toHouseholdId)}
                gap={potKind === 'gap'}
                onDecidedElsewhere={() => setDecidedElsewhere(true)}
              />
            </li>
          );
        })}
      </ul>
    </Section>
  );
}

function CirclePositions({ items }: { items: CirclesOverview['positions'] }) {
  const { t } = useCt();
  if (items.length === 0) return null;
  // Rows arrive per circle and currency (from the server, non-zero only): one line per circle.
  const circles = new Map<number, { name: string; rows: CirclesOverview['positions'] }>();
  for (const row of items) {
    const entry = circles.get(row.circleId) ?? { name: row.circleName, rows: [] };
    entry.rows.push(row);
    circles.set(row.circleId, entry);
  }
  return (
    <Section title={t('home.circle.title')}>
      {[...circles].map(([id, { name, rows }]) => (
        <Link key={id} to={`/circles/${id}`} className={rowLink}>
          <Row>
            <UsersRound size={20} className="shrink-0 text-ink-muted" aria-hidden="true" />
            <span className="min-w-0 flex-1">
              <span className="block truncate font-medium">{name}</span>
              {rows.map((r) => (
                <span key={r.currency} className={`block text-[14px] font-medium tabular ${r.netMinor > 0 ? 'text-accent' : 'text-ink'}`}>
                  {positionText(t, { netMinor: r.netMinor, currency: r.currency, mine: true, label: '', mineCount: 1 })}
                </span>
              ))}
            </span>
            <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
          </Row>
        </Link>
      ))}
    </Section>
  );
}
