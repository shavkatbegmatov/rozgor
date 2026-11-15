import { Link, useParams } from 'react-router';
import { Plus } from 'lucide-react';
import { useCounterparties } from '../../api/debts';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { dayKey } from '../../lib/dates';
import { Button } from '../../ui/Button';
import { buttonClass } from '../../ui/buttonClass';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { useCurrentHousehold } from '../households/current';
import { useGiftPages } from './api';
import { useGt } from './i18n';
import { GiftItem, ReplayedNote, TotalsCard } from './parts';

/**
 * Everything exchanged with one person or family, and the totals each way per currency — what to
 * look at before going to their celebration.
 */
export function GiftPersonScreen() {
  const { t } = useGt();
  const { counterpartyId } = useParams();
  const id = Number(counterpartyId);
  const current = useCurrentHousehold();
  const hid = current.household.id;
  const readable = current.can('ledger.read');
  const canWrite = current.can('tx.write');
  const valid = Number.isSafeInteger(id) && id > 0;
  const gifts = useGiftPages(hid, { counterpartyId: id }, readable && valid);
  const people = useCounterparties(hid, readable);
  if (!readable || !valid) {
    return (
      <>
        <ScreenHeader title={t('gift.title')} back />
        <ErrorState messageKey={readable ? 'error.not_found' : 'error.forbidden'} />
      </>
    );
  }
  const person = people.data?.find((c) => c.id === id);
  if (gifts.isPending || people.isPending) return <LoadingState />;
  if (gifts.isError || people.isError || !person) {
    return (
      <>
        <ScreenHeader title={t('gift.title')} back />
        <ErrorState error={gifts.error ?? people.error} messageKey={!gifts.error && !people.error ? 'error.not_found' : undefined} />
      </>
    );
  }
  const items = gifts.data.pages.flatMap((p) => p.items);
  const totals = gifts.data.pages[0]?.totals ?? [];
  const today = dayKey(new Date(), current.timezone);

  return (
    <>
      <ScreenHeader title={person.name} subtitle={t('gift.title')} back />
      <ReplayedNote />
      <TotalsCard t={t} totals={totals} label={person.name} />
      <Section title={t('gift.person.history')}>
        {items.length === 0 ? (
          <Row>
            <span className="text-[14px] text-ink-muted">{t('gift.empty.title')}</span>
          </Row>
        ) : null}
        <ul aria-label={t('gift.person.history')}>
          {items.map((g) => (
            <GiftItem key={g.id} t={t} gift={g} name={person.name} today={today} canEdit={canWrite} showName={false} />
          ))}
        </ul>
        {gifts.hasNextPage ? (
          <Button variant="ghost" block loading={gifts.isFetchingNextPage} onClick={() => void gifts.fetchNextPage()}>
            {t('gift.more')}
          </Button>
        ) : null}
      </Section>
      {canWrite && !person.archived ? (
        <StickyActions>
          <Link to={`/gifts/new?counterpartyId=${person.id}`} className={buttonClass('primary', true, 'min-h-12')}>
            <Plus size={18} aria-hidden="true" />
            {t('gift.person.add')}
          </Link>
        </StickyActions>
      ) : null}
    </>
  );
}
