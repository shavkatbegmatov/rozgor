import { useRef, useState, type FormEvent } from 'react';
import { Link, useNavigate } from 'react-router';
import { ChevronRight, Plus, UsersRound } from 'lucide-react';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { buttonClass } from '../../ui/buttonClass';
import { ChipGroup } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { Row, Section } from '../../ui/Section';
import { useCurrentHousehold } from '../households/current';
import { useCircles, useCreateCircle } from './api';
import { circleErrorKey } from './errors';
import { useCt } from './i18n';
import { TITLE_MAX, canUseCircles } from './model';
import { PrivacyNote } from './parts';

const rowLink = 'block hover:bg-surface-muted active:bg-surface-muted';

/** Not for proxies, viewers and children (contract): a direct link gets "no access". */
export function NoCircleAccess({ title }: { title: string }) {
  return (
    <>
      <ScreenHeader title={title} back />
      <ErrorState messageKey="error.forbidden" />
    </>
  );
}

export function CirclesScreen() {
  const { t } = useCt();
  const current = useCurrentHousehold();
  const allowed = canUseCircles(current.me.households);
  const circles = useCircles(allowed);
  const canCreate = current.me.households.some((h) => h.myRole === 'owner');
  if (!allowed) return <NoCircleAccess title={t('circle.title')} />;
  const list = circles.data ?? [];

  return (
    <>
      <ScreenHeader
        title={t('circle.title')}
        back
        actions={
          canCreate && list.length > 0 ? (
            <Link to="/circles/new" className={`-mr-2 ${iconButton}`} aria-label={t('circle.create')}>
              <Plus size={22} aria-hidden="true" />
            </Link>
          ) : null
        }
      />
      <p className="mb-5 px-1 text-[14px] text-ink-muted">{t('circle.intro')}</p>
      {circles.isPending ? <LoadingState /> : null}
      {circles.isError ? <ErrorState error={circles.error} onRetry={() => void circles.refetch()} /> : null}

      {circles.isSuccess && list.length === 0 ? (
        <div className="flex flex-col items-center gap-3 px-6 py-8 text-center">
          <UsersRound size={36} className="text-ink-muted" aria-hidden="true" />
          <h2 className="text-[18px] font-semibold">{t('circle.empty.title')}</h2>
          <p className="text-ink-muted">{t('circle.empty.body')}</p>
          {canCreate ? (
            <Link to="/circles/new" className={buttonClass('primary')}>
              <Plus size={18} aria-hidden="true" />
              {t('circle.create')}
            </Link>
          ) : (
            <p className="text-[14px] text-ink-muted">{t('circle.createOwnerOnly')}</p>
          )}
        </div>
      ) : null}

      {list.length > 0 ? (
        <Section>
          <ul aria-label={t('circle.title')}>
            {list.map((c) => {
              const mine = c.households.filter((h) => h.isMine).map((h) => h.label);
              return (
                <li key={c.id}>
                  <Link to={`/circles/${c.id}`} className={rowLink}>
                    <Row>
                      <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-xl bg-accent-soft text-accent">
                        <UsersRound size={20} aria-hidden="true" />
                      </span>
                      <span className="min-w-0 flex-1">
                        <span className="block truncate font-medium">{c.name}</span>
                        <span className="block truncate text-[13px] text-ink-muted">
                          {[t('circle.householdsCount', { count: c.households.length }), mine.join(', '), c.archived ? t('circle.archived') : null].filter(Boolean).join(' · ')}
                        </span>
                      </span>
                      <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
                    </Row>
                  </Link>
                </li>
              );
            })}
          </ul>
        </Section>
      ) : null}

      <p className="px-4 text-[13px] text-ink-muted">{t('circle.joinHint')}</p>
    </>
  );
}

/** A new circle on behalf of a household I own; it becomes the circle's admin. */
export function NewCircleScreen() {
  const { t } = useCt();
  const { haptic } = useShell();
  const navigate = useNavigate();
  const current = useCurrentHousehold();
  const owned = current.me.households.filter((h) => h.myRole === 'owner');
  const create = useCreateCircle();
  const [name, setName] = useState('');
  const [householdId, setHouseholdId] = useState<number | null>((owned.find((h) => h.id === current.household.id) ?? owned[0])?.id ?? null);
  const [label, setLabel] = useState('');
  const [submitted, setSubmitted] = useState(false);
  const busy = useRef(false);
  if (!canUseCircles(current.me.households) || owned.length === 0) return <NoCircleAccess title={t('circle.new')} />;
  const household = owned.find((h) => h.id === householdId);
  const nameBad = !name.trim() || name.length > TITLE_MAX;

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (busy.current) return;
    setSubmitted(true);
    if (nameBad || householdId === null) return haptic('error');
    busy.current = true;
    void create.mutateAsync({ name: name.trim(), householdId, ...(label.trim() ? { label: label.trim() } : {}) }).then(
      (circle) => {
        haptic('success');
        void navigate(`/circles/${circle.id}`, { replace: true });
      },
      () => {
        busy.current = false;
        haptic('error');
      },
    );
  };

  return (
    <>
      <ScreenHeader title={t('circle.new')} back />
      <form onSubmit={onSubmit} noValidate aria-label={t('circle.new')} className="flex min-w-0 flex-col gap-5">
        <Field
          label={t('circle.field.name')}
          placeholder={t('circle.field.namePlaceholder')}
          value={name}
          maxLength={TITLE_MAX}
          autoComplete="off"
          onChange={(e) => setName(e.target.value)}
          error={submitted && nameBad ? t('circle.err.name') : null}
        />
        {owned.length > 1 ? (
          <ChipGroup label={t('circle.field.household')} value={householdId} onChange={setHouseholdId} options={owned.map((h) => ({ value: h.id, label: h.name }))} />
        ) : null}
        <Field
          label={t('circle.field.label')}
          hint={t('circle.field.labelHint')}
          placeholder={household?.name}
          value={label}
          maxLength={TITLE_MAX}
          autoComplete="off"
          onChange={(e) => setLabel(e.target.value)}
        />
        <PrivacyNote t={t} />
        {create.error ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(circleErrorKey(create.error, 'circle'))}
          </p>
        ) : null}
        <StickyActions>
          <Button type="submit" block loading={create.isPending} className="min-h-12 text-[16px]">
            {t('circle.create')}
          </Button>
        </StickyActions>
      </form>
    </>
  );
}
