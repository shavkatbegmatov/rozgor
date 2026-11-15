import { useEffect, useState } from 'react';
import { Link } from 'react-router';
import { BookHeart, ChevronRight, Plus, Search } from 'lucide-react';
import { useCounterparties } from '../../api/debts';
import type { Counterparty, Gift } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import { dayKey } from '../../lib/dates';
import { Button } from '../../ui/Button';
import { buttonClass } from '../../ui/buttonClass';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { useCurrentHousehold } from '../households/current';
import { useGiftPages } from './api';
import { useGt } from './i18n';
import { matchPeople } from './model';
import { GiftItem, ReplayedNote, TotalsCard } from './parts';

const NO_PEOPLE: Counterparty[] = [];
const rowLink = 'block hover:bg-surface-muted active:bg-surface-muted';

/** The gift ledger: totals, search by person (opens that family's page), the latest gifts. */
export function GiftsScreen() {
  const { t } = useGt();
  const current = useCurrentHousehold();
  const hid = current.household.id;
  const readable = current.can('ledger.read');
  const canWrite = current.can('tx.write');
  const people = useCounterparties(hid, readable);
  const [query, setQuery] = useState('');
  // The search runs on the server (whole ledger, and `totals` for exactly what matched), a moment
  // after typing stops.
  const [q, setQ] = useState('');
  useEffect(() => {
    const handle = setTimeout(() => setQ(query.trim()), 300);
    return () => clearTimeout(handle);
  }, [query]);
  const gifts = useGiftPages(hid, { q }, readable);
  if (!readable) {
    return (
      <>
        <ScreenHeader title={t('gift.title')} back />
        <ErrorState messageKey="error.forbidden" />
      </>
    );
  }
  const list = people.data ?? NO_PEOPLE;
  const byId = new Map(list.map((c) => [c.id, c]));
  const items: Gift[] = gifts.data?.pages.flatMap((p) => p.items) ?? [];
  const totals = gifts.data?.pages[0]?.totals ?? [];
  const matches = matchPeople(list, query);
  const withGifts = new Set(items.map((g) => g.counterpartyId));
  const searching = q !== '';
  const today = dayKey(new Date(), current.timezone);

  return (
    <>
      <ScreenHeader
        title={t('gift.title')}
        back
        actions={
          canWrite ? (
            <Link to="/gifts/new" className={`-mr-2 ${iconButton}`} aria-label={t('gift.add')}>
              <Plus size={22} aria-hidden="true" />
            </Link>
          ) : null
        }
      />
      <p className="mb-4 px-1 text-[14px] text-ink-muted">{t('gift.intro')}</p>

      {gifts.isPending ? <LoadingState /> : null}
      {gifts.isError ? <ErrorState error={gifts.error} onRetry={() => void gifts.refetch()} /> : null}

      <ReplayedNote />
      {gifts.isSuccess && items.length === 0 && !searching ? (
        <div className="flex flex-col items-center gap-3 px-6 py-8 text-center">
          <BookHeart size={36} className="text-ink-muted" aria-hidden="true" />
          <h2 className="text-[18px] font-semibold">{t('gift.empty.title')}</h2>
          <p className="text-ink-muted">{t('gift.empty.body')}</p>
          {canWrite ? (
            <Link to="/gifts/new" className={buttonClass('primary')}>
              <Plus size={18} aria-hidden="true" />
              {t('gift.add')}
            </Link>
          ) : (
            <p className="text-[14px] text-ink-muted">{t('gift.empty.readOnly')}</p>
          )}
        </div>
      ) : null}

      {gifts.isSuccess && (items.length > 0 || searching) ? (
        <>
          <TotalsCard t={t} totals={totals} label={t('gift.totals')} />

          <label className="mb-4 flex min-h-12 items-center gap-2 rounded-xl border border-line bg-surface px-3.5 focus-within:border-accent">
            <Search size={18} className="shrink-0 text-ink-muted" aria-hidden="true" />
            <span className="sr-only">{t('gift.search')}</span>
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t('gift.searchPlaceholder')}
              autoComplete="off"
              className="min-w-0 flex-1 bg-transparent text-[16px] text-ink outline-none placeholder:text-ink-muted/70"
              aria-label={t('gift.search')}
            />
          </label>

          {query.trim() ? (
            <Section title={t('gift.people')}>
              {matches.length === 0 ? (
                <Row>
                  <span className="text-[14px] text-ink-muted">{t('gift.peopleNone')}</span>
                </Row>
              ) : null}
              <ul aria-label={t('gift.people')}>
                {matches.slice(0, 8).map((c) => (
                  <li key={c.id}>
                    <Link to={`/gifts/people/${c.id}`} className={rowLink} aria-label={t('gift.person.open', { name: c.name })}>
                      <Row>
                        <span className={`min-w-0 flex-1 truncate ${withGifts.has(c.id) ? 'font-medium' : 'text-ink-muted'}`}>{c.name}</span>
                        <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
                      </Row>
                    </Link>
                  </li>
                ))}
              </ul>
            </Section>
          ) : null}

          <Section title={t('gift.list')}>
            <ul aria-label={t('gift.list')}>
              {searching && items.length === 0 ? (
                <Row>
                  <span className="text-[14px] text-ink-muted">{t('gift.peopleNone')}</span>
                </Row>
              ) : null}
              {items.map((g) => (
                <GiftItem key={g.id} t={t} gift={g} name={byId.get(g.counterpartyId)?.name ?? '…'} today={today} canEdit={canWrite} />
              ))}
            </ul>
            {gifts.hasNextPage ? (
              <Button variant="ghost" block loading={gifts.isFetchingNextPage} onClick={() => void gifts.fetchNextPage()}>
                {t('gift.more')}
              </Button>
            ) : null}
          </Section>
        </>
      ) : null}
    </>
  );
}

