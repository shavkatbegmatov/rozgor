import { createElement, useState } from 'react';
import { Link } from 'react-router';
import { Archive, ChevronRight, Pencil, Plus, Repeat } from 'lucide-react';
import { useProperties, useRecurringRules, useUtilityServices } from '../../api/utilities';
import type { Property, PropertyKind, UtilityService } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import { formatDay } from '../../lib/dateLabels';
import { dayKey } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { ChipGroup } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { Row, Section } from '../../ui/Section';
import { Sheet } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';
import { activeServices, ruleDue, sortRules } from './due';
import { utilErrorKey } from './errors';
import { useUt } from './i18n';
import { PROPERTY_KIND_KEY, attentionText, formatQty } from './format';
import { PROPERTY_ICONS, PROPERTY_KINDS } from './kinds';
import { useCreateProperty, useUpdateProperty } from './mutations';
import { AttentionLine, KindBadge } from './parts';
import { isUrgent, serviceState, type ServiceState } from './status';
import { toMilli } from './tariff';

const rowLink = 'block hover:bg-surface-muted active:bg-surface-muted';

/**
 * The household's properties, each with its services and what each one needs now; the attention
 * list on top; recurring payments one tap away.
 */
export function UtilitiesScreen() {
  const { t } = useUt();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const hid = household.id;
  const properties = useProperties(hid);
  const services = useUtilityServices(hid);
  const rules = useRecurringRules(hid);
  const manage = current.can('utilities.manage');
  const [editing, setEditing] = useState<Property | 'new' | null>(null);
  const today = dayKey(new Date(), timezone);

  const header = <ScreenHeader title={t('util.title')} back />;
  if (properties.isError || services.isError) {
    return (
      <>
        {header}
        <ErrorState error={properties.error ?? services.error} onRetry={() => void Promise.all([properties.refetch(), services.refetch()])} />
      </>
    );
  }
  if (properties.isPending || services.isPending) {
    return (
      <>
        {header}
        <LoadingState />
      </>
    );
  }

  const liveProperties = properties.data.filter((p) => !p.archived);
  const live = activeServices(services.data, properties.data);
  const states = new Map(live.map((s) => [s.id, serviceState(s, today)]));
  const needing = live
    .filter((s) => states.get(s.id)!.attention.length > 0)
    .sort((a, b) => urgency(states.get(a.id)!) - urgency(states.get(b.id)!) || a.name.localeCompare(b.name));
  const archivedProperties = properties.data.filter((p) => p.archived);
  const archivedServices = services.data.filter((s) => s.archived && !archivedProperties.some((p) => p.id === s.propertyId));
  const propertyName = (id: number) => properties.data.find((p) => p.id === id)?.name ?? '…';

  return (
    <>
      {header}

      {liveProperties.length === 0 ? (
        <div className="mb-6 flex flex-col gap-3 rounded-2xl bg-surface px-4 py-5">
          <p className="font-medium">{t('util.empty.title')}</p>
          <p className="text-[14px] text-ink-muted">{t('util.empty.body')}</p>
          {manage ? (
            <Button icon={<Plus size={18} aria-hidden="true" />} onClick={() => setEditing('new')}>
              {t('util.property.add')}
            </Button>
          ) : (
            <p className="text-[14px] text-ink-muted">{t('util.empty.readOnly')}</p>
          )}
        </div>
      ) : null}

      {needing.length > 0 ? (
        <Section title={t('util.attention.title')} className="[&>div]:ring-2 [&>div]:ring-accent/30">
          {needing.map((s) => {
            const state = states.get(s.id)!;
            return (
              <Link key={s.id} to={`/utilities/services/${s.id}`} className={rowLink}>
                <Row>
                  <KindBadge kind={s.kind} size={36} tone={state.attention.some(isUrgent) ? 'danger' : 'accent'} />
                  <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <span className="truncate font-medium">
                      {s.name} <span className="font-normal text-ink-muted">· {propertyName(s.propertyId)}</span>
                    </span>
                    {state.attention.map((a) => (
                      <AttentionLine key={a} attention={a}>
                        {attentionText(t, a, s, state, today)}
                      </AttentionLine>
                    ))}
                  </span>
                  <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
                </Row>
              </Link>
            );
          })}
        </Section>
      ) : liveProperties.length > 0 && live.length > 0 ? (
        <p role="status" className="mb-4 rounded-2xl bg-surface px-4 py-3 text-[14px] text-ink-muted">
          {t('util.attention.none')}
        </p>
      ) : null}

      {liveProperties.map((p) => (
        <PropertySection
          key={p.id}
          property={p}
          services={live.filter((s) => s.propertyId === p.id)}
          states={states}
          today={today}
          manage={manage}
          onEdit={() => setEditing(p)}
        />
      ))}

      <RecurringLink count={sortRules(rules.data ?? []).length} overdue={(rules.data ?? []).filter((r) => !r.archived && ruleDue(r, today).state === 'overdue').length} />

      {manage && liveProperties.length > 0 ? (
        <Button variant="secondary" block className="mb-6" icon={<Plus size={18} aria-hidden="true" />} onClick={() => setEditing('new')}>
          {t('util.property.add')}
        </Button>
      ) : null}

      {archivedProperties.length + archivedServices.length > 0 ? (
        <Section title={t('util.archived', { count: archivedProperties.length + archivedServices.length })}>
          {archivedProperties.map((p) =>
            manage ? (
              <button key={`p${p.id}`} type="button" className={`w-full text-left ${rowLink}`} onClick={() => setEditing(p)} aria-label={t('util.property.editLabel', { name: p.name })}>
                <Row className="text-ink-muted">
                  <Archive size={18} aria-hidden="true" />
                  <span className="flex-1 truncate">{p.name}</span>
                </Row>
              </button>
            ) : (
              <Row key={`p${p.id}`} className="text-ink-muted">
                <Archive size={18} aria-hidden="true" />
                <span className="flex-1 truncate">{p.name}</span>
              </Row>
            ),
          )}
          {archivedServices.map((s) => (
            <Link key={`s${s.id}`} to={`/utilities/services/${s.id}`} className={rowLink}>
              <Row className="text-ink-muted">
                <KindBadge kind={s.kind} size={28} tone="muted" />
                <span className="flex-1 truncate">
                  {s.name} · {propertyName(s.propertyId)}
                </span>
              </Row>
            </Link>
          ))}
        </Section>
      ) : null}

      {editing !== null ? <PropertySheet property={editing === 'new' ? null : editing} onClose={() => setEditing(null)} /> : null}
    </>
  );
}

function urgency(state: ServiceState): number {
  if (state.attention.some(isUrgent)) return 0;
  if (state.attention.includes('pay_today')) return 1;
  return 2;
}

function PropertySection({
  property,
  services,
  states,
  today,
  manage,
  onEdit,
}: {
  property: Property;
  services: UtilityService[];
  states: Map<number, ServiceState>;
  today: string;
  manage: boolean;
  onEdit: () => void;
}) {
  const { t } = useUt();
  return (
    <section className="mb-6" aria-label={property.name}>
      <div className="mb-1.5 flex min-h-11 items-center gap-2 px-4">
        {createElement(PROPERTY_ICONS[property.kind], { size: 16, 'aria-hidden': true, className: 'text-section-title' })}
        <h2 className="min-w-0 flex-1 truncate text-[13px] font-medium tracking-wide text-section-title uppercase">{property.name}</h2>
        {manage ? (
          <button type="button" className={`-mr-3 ${iconButton}`} onClick={onEdit} aria-label={t('util.property.editLabel', { name: property.name })}>
            <Pencil size={16} aria-hidden="true" />
          </button>
        ) : null}
      </div>
      <div className="overflow-hidden rounded-2xl bg-surface">
        {services.length === 0 ? (
          <Row>
            <span className="text-[14px] text-ink-muted">{t('util.property.noServices')}</span>
          </Row>
        ) : null}
        {services.map((s) => (
          <ServiceRow key={s.id} service={s} state={states.get(s.id)!} today={today} />
        ))}
        {manage ? (
          <Link to={`/utilities/services/new?property=${property.id}`} className={rowLink}>
            <Row className="text-link">
              <Plus size={20} aria-hidden="true" />
              <span className="flex-1">{t('util.service.add')}</span>
            </Row>
          </Link>
        ) : null}
      </div>
    </section>
  );
}

/** One service at a glance: this month's payment, the last reading, the last period's cost, prepaid days. */
function ServiceRow({ service: s, state, today }: { service: UtilityService; state: ServiceState; today: string }) {
  const { t } = useUt();
  const { status } = s;
  const lines: string[] = [];
  if (state.pay === 'paid') lines.push(t('util.paidThisMonth', { amount: formatMoney(status.paidThisMonthMinor + status.sharedPaidThisMonthMinor, s.currency) }));
  else if (state.dueOn) lines.push(t('util.unpaidDue', { date: formatDay(t, state.dueOn, today) }));
  else lines.push(t('util.notPaidThisMonth'));
  if (status.lastReading) {
    const value = toMilli(status.lastReading.value);
    if (value !== null) lines.push(t('util.lastReading', { value: formatQty(t, value, s.unit), date: formatDay(t, status.lastReading.readingOn, today) }));
  }
  if (status.expectedCostMinor !== null) lines.push(t('util.lastPeriodCost', { amount: formatMoney(status.expectedCostMinor, s.currency) }));
  if (s.prepaid && status.prepaidDaysLeft !== null) lines.push(t('util.prepaidDays', { days: status.prepaidDaysLeft }));
  const flagged = state.attention.length > 0;
  return (
    <Link to={`/utilities/services/${s.id}`} className={rowLink}>
      <Row>
        <KindBadge kind={s.kind} tone={state.attention.some(isUrgent) ? 'danger' : flagged ? 'accent' : 'muted'} />
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="flex items-center gap-2">
            <span className="truncate font-medium">{s.name}</span>
            {state.pay === 'paid' ? <span className="shrink-0 rounded-md bg-accent-soft px-1.5 py-0.5 text-[11px] font-medium text-accent">{t('util.badge.paid')}</span> : null}
            {state.anomaly ? (
              <span className="shrink-0 rounded-md border border-danger/40 px-1.5 py-0.5 text-[11px] font-medium text-danger tabular">
                {t('util.badge.jump', { percent: s.status.anomalyPercent ?? 0 })}
              </span>
            ) : null}
          </span>
          {lines.map((line) => (
            <span key={line} className="truncate text-[13px] text-ink-muted tabular">
              {line}
            </span>
          ))}
        </span>
        <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
      </Row>
    </Link>
  );
}

function RecurringLink({ count, overdue }: { count: number; overdue: number }) {
  const { t } = useUt();
  return (
    <Section title={t('rec.title')}>
      <Link to="/recurring" className={rowLink}>
        <Row>
          <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-full bg-accent-soft text-accent">
            <Repeat size={20} aria-hidden="true" />
          </span>
          <span className="flex min-w-0 flex-1 flex-col">
            <span className="font-medium">{t('rec.linkTitle')}</span>
            <span className="text-[13px] text-ink-muted">{count === 0 ? t('rec.linkEmpty') : t('rec.linkCount', { count })}</span>
            {overdue > 0 ? <span className="text-[13px] font-medium text-danger">{t('rec.linkOverdue', { count: overdue })}</span> : null}
          </span>
          <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
        </Row>
      </Link>
    </Section>
  );
}

// ── Property sheet ─────────────────────────────────────────────────────────

const PROPERTY_NAME_MAX = 60;
const PROPERTY_NOTE_MAX = 300;

function PropertySheet({ property, onClose }: { property: Property | null; onClose: () => void }) {
  const { t } = useUt();
  const { haptic } = useShell();
  const { household } = useCurrentHousehold();
  const create = useCreateProperty(household.id);
  const update = useUpdateProperty(household.id);
  const [name, setName] = useState(property?.name ?? '');
  const [kind, setKind] = useState<PropertyKind>(property?.kind ?? 'apartment');
  const [note, setNote] = useState(property?.note ?? '');
  const [submitted, setSubmitted] = useState(false);
  const trimmed = name.trim();
  const nameError = !submitted ? null : !trimmed ? t('util.property.err.name') : trimmed.length > PROPERTY_NAME_MAX ? t('util.property.err.nameLong') : null;
  const noteError = note.trim().length > PROPERTY_NOTE_MAX ? t('util.err.noteLong') : null;
  const pending = create.isPending || update.isPending;
  const error = create.error ?? update.error;

  const done = () => {
    haptic('success');
    onClose();
  };
  const save = () => {
    setSubmitted(true);
    if (!trimmed || trimmed.length > PROPERTY_NAME_MAX || noteError || pending) return haptic('error');
    const body = { name: trimmed, kind, note: note.trim() };
    if (!property) void create.mutateAsync(body).then(done, () => haptic('error'));
    else void update.mutateAsync({ id: property.id, body }).then(done, () => haptic('error'));
  };
  const toggleArchive = () => {
    if (!property || pending) return;
    void update.mutateAsync({ id: property.id, body: { archived: !property.archived } }).then(done, () => haptic('error'));
  };

  return (
    <Sheet
      open
      title={property ? t('util.property.edit') : t('util.property.new')}
      onClose={onClose}
      footer={
        <div className="flex flex-col gap-2">
          <Button block loading={pending && !update.variables?.body.archived} onClick={save}>
            {t('common.save')}
          </Button>
          {property ? (
            <Button variant={property.archived ? 'secondary' : 'danger'} block disabled={pending} onClick={toggleArchive} icon={<Archive size={18} aria-hidden="true" />}>
              {property.archived ? t('util.unarchive') : t('util.archive')}
            </Button>
          ) : null}
        </div>
      }
    >
      <form
        className="flex flex-col gap-4"
        aria-label={property ? t('util.property.edit') : t('util.property.new')}
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          save();
        }}
      >
        <Field label={t('util.property.name')} placeholder={t('util.property.namePlaceholder')} value={name} onChange={(e) => setName(e.target.value)} maxLength={PROPERTY_NAME_MAX} error={nameError} data-autofocus autoComplete="off" />
        <ChipGroup
          label={t('util.property.kind')}
          value={kind}
          onChange={setKind}
          options={PROPERTY_KINDS.map((k) => ({ value: k, label: t(PROPERTY_KIND_KEY[k]), icon: createElement(PROPERTY_ICONS[k], { size: 18, 'aria-hidden': true }) }))}
        />
        <Field label={t('util.property.note')} value={note} onChange={(e) => setNote(e.target.value)} maxLength={PROPERTY_NOTE_MAX} error={noteError} autoComplete="off" />
        {property?.archived ? <p className="text-[13px] text-ink-muted">{t('util.property.archivedHint')}</p> : property ? <p className="text-[13px] text-ink-muted">{t('util.property.archiveHint')}</p> : null}
        {error ? (
          <p role="alert" className="text-[14px] text-danger">
            {t(utilErrorKey(error, 'property'))}
          </p>
        ) : null}
      </form>
    </Sheet>
  );
}
