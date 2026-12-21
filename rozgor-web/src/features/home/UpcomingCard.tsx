import { Link } from 'react-router';
import { CalendarDays, ChevronRight } from 'lucide-react';
import { useUpcomingPayments } from '../../api/planning';
import type { UpcomingPayment } from '../../api/types';
import { useT } from '../../i18n/context';
import { MASKED_AMOUNT, useAmountsHidden } from '../../lib/privacy';
import { Row, Section } from '../../ui/Section';
import { useCurrentHousehold } from '../households/current';
import { rowAmount, UPCOMING_ICON, upcomingHref } from '../planning/upcomingRow';
import { daysBetween } from '../utilities/due';
import { dueLabel } from '../utilities/dueLabel';

/** The week Home looks at (the screen offers longer windows). */
const HOME_DAYS = 7;
/** Rows shown on Home: the overdue ones and the nearest come first (the server's order). */
const PREVIEW = 3;

const rowLink = 'block hover:bg-surface-muted active:bg-surface-muted';

/**
 * Home's «Yaqin toʻlovlar»: how many payments fall due this week and how many are overdue, the first
 * few of them, and the way to the whole list (`/upcoming`). Only the read hook and a few small helpers
 * ship with Home; the screen and its model are a lazy chunk. Nothing while loading or on an error;
 * when nothing is due this week, only managers get a short line and the way to the longer list. A
 * child has their own app and never gets here.
 */
export function UpcomingCard() {
  const { t } = useT();
  const [hidden] = useAmountsHidden();
  const current = useCurrentHousehold();
  const readable = current.can('ledger.read');
  const query = useUpcomingPayments(current.household.id, HOME_DAYS, readable);
  const data = query.data;
  if (!readable || !data) return null;
  // An empty week: managers (who set rules and services up) still get the way to the longer list —
  // Home kept a «Yaqin toʻlovlar» section for them before this card; other roles see nothing.
  const empty = data.items.length === 0;
  if (empty && !current.can('utilities.manage')) return null;

  const overdue = data.items.filter((i) => i.overdue).length;
  // `more`: rows past the server's cap — a week never has that many, but they would be due too.
  const coming = data.items.length - overdue + data.more;
  const line = empty
    ? t('home.upcoming.none')
    : [coming > 0 ? t('home.upcoming.week', { count: coming }) : null, overdue > 0 ? t('home.upcoming.overdue', { count: overdue }) : null]
        .filter(Boolean)
        .join(' · ');
  const rest = data.items.length - PREVIEW + data.more;

  return (
    <Section title={t('home.upcoming')}>
      <Row>
        <span className="text-[14px] text-ink-muted">{line}</span>
      </Row>
      {data.items.slice(0, PREVIEW).map((item) => (
        <UpcomingRow key={`${item.kind}:${item.id}:${item.round ?? 0}:${item.dueOn}`} item={item} today={data.today} masked={hidden} />
      ))}
      <Link to="/upcoming" className={rowLink}>
        <Row className="text-link">
          <CalendarDays size={20} aria-hidden="true" />
          <span className="flex-1">{t('home.upcoming.all')}</span>
          {rest > 0 ? <span className="text-[14px] text-ink-muted">{t('home.upcoming.more', { count: rest })}</span> : null}
          <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
        </Row>
      </Link>
    </Section>
  );
}

function UpcomingRow({ item, today, masked }: { item: UpcomingPayment; today: string; masked: boolean }) {
  const { t } = useT();
  const Icon = UPCOMING_ICON[item.kind];
  const amount = rowAmount(item);
  return (
    <Link to={upcomingHref(item)} className={rowLink}>
      <Row>
        <span
          className={`inline-flex size-9 shrink-0 items-center justify-center rounded-full ${item.direction === 'in' ? 'bg-kind-income-soft text-positive' : 'bg-surface-muted text-ink-muted'}`}
        >
          <Icon size={18} aria-hidden="true" />
        </span>
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="truncate">{item.title}</span>
          <span className={`text-[13px] ${item.overdue ? 'font-medium text-danger' : 'text-ink-muted'}`}>
            {dueLabel(t, daysBetween(today, item.dueOn), item.dueOn, today)}
          </span>
        </span>
        <span
          className={`shrink-0 tabular whitespace-nowrap ${amount === null ? 'text-[13px] text-ink-muted' : `font-medium ${item.direction === 'in' && !masked ? 'text-positive' : item.direction === 'transfer' || masked ? 'text-ink-muted' : ''}`}`}
        >
          {amount === null ? t('home.upcoming.unknown') : masked ? MASKED_AMOUNT : amount}
        </span>
      </Row>
    </Link>
  );
}
