import { useParams } from 'react-router';
import { useHousehold } from '../../api/queries';
import { ScreenHeader } from '../../app/layout';
import { useT } from '../../i18n/context';
import { Avatar } from '../../ui/Avatar';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { ROLE_KEY } from './roles';

const badge = 'rounded-md px-1.5 py-0.5 text-[12px] font-medium';

export function HouseholdScreen() {
  const { t } = useT();
  const params = useParams();
  const id = Number(params.householdId);
  const query = useHousehold(id);

  if (!Number.isSafeInteger(id) || id <= 0) {
    return (
      <>
        <ScreenHeader title={t('household.title')} back />
        <ErrorState messageKey="error.not_found" />
      </>
    );
  }

  const household = query.data;
  return (
    <>
      <ScreenHeader title={household?.name ?? t('household.title')} back />
      {query.isPending ? <LoadingState /> : null}
      {query.isError ? <ErrorState error={query.error} onRetry={() => void query.refetch()} /> : null}
      {household ? (
        <>
          <Section title={t('household.members')}>
            {household.members.map((m) => (
              <Row key={m.id}>
                <Avatar name={m.displayName} photoUrl={m.photoUrl} />
                <div className="min-w-0 flex-1">
                  <p className="flex items-center gap-1.5">
                    <span className="truncate">{m.displayName}</span>
                    {m.isMe ? <span className={`${badge} bg-accent-soft text-accent`}>{t('household.me')}</span> : null}
                    {m.isVirtual ? (
                      <span className={`${badge} bg-surface-muted text-ink-muted`}>{t('household.virtual')}</span>
                    ) : null}
                  </p>
                  <p className="text-[13px] text-ink-muted">
                    {t(ROLE_KEY[m.role])}
                    {m.username ? ` · @${m.username}` : ''}
                  </p>
                </div>
              </Row>
            ))}
          </Section>
          <div className="space-y-1 px-4 text-[14px] text-ink-muted">
            <p>{t('household.currency', { currency: household.baseCurrency })}</p>
            <p>{t('household.timezone', { tz: household.timezone })}</p>
          </div>
        </>
      ) : null}
    </>
  );
}
