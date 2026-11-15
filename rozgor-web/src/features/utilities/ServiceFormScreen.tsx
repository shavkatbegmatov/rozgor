import { createElement, useState, type FormEvent } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router';
import { Archive } from 'lucide-react';
import { useCategories } from '../../api/ledger';
import { useProperties, useUtilityServices } from '../../api/utilities';
import type { Category, Property, UtilityKind, UtilityService, UtilityUnit } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { useGoBack } from '../../app/navigation';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { ChipGroup, Segmented, SelectField } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { ConfirmDialog } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';
import { CheckRow } from '../transactions/formParts';
import { utilErrorKey } from './errors';
import { useUt, type UT } from './i18n';
import { KINDS, UNITS, UTILITY_KINDS } from './kinds';
import { useCreateService, useUpdateService } from './mutations';
import { UNIT_KEY } from './format';
import { DayOfMonthSelect } from './parts';
import {
  ACCOUNT_NUMBER_MAX,
  NAME_MAX,
  PROVIDER_MAX,
  buildServiceCreateBody,
  buildServicePatch,
  isMetered,
  newServiceState,
  serviceStateFrom,
  switchKind,
  validateServiceForm,
  type ServiceErrorCode,
  type ServiceFormState,
} from './serviceForm';
import { TariffEditor } from './TariffEditor';
import { tiersFromDraft } from './tariff';

export function NewServiceScreen() {
  const { t } = useUt();
  const [params] = useSearchParams();
  const current = useCurrentHousehold();
  const hid = current.household.id;
  const properties = useProperties(hid);
  const categories = useCategories(hid);
  if (!current.can('utilities.manage')) return <NoAccess title={t('util.service.new')} t={t} />;
  if (properties.isError || categories.isError) return <ErrorState error={properties.error ?? categories.error} />;
  if (properties.isPending || categories.isPending) return <LoadingState />;
  const live = properties.data.filter((p) => !p.archived);
  const wanted = Number(params.get('property'));
  const propertyId = live.find((p) => p.id === wanted)?.id ?? live[0]?.id ?? null;
  const initial = newServiceState('electricity', propertyId, categories.data, t(KINDS.electricity.nameKey));
  return <ServiceForm original={null} initial={initial} properties={live} categories={categories.data} />;
}

export function EditServiceScreen() {
  const { t } = useUt();
  const { serviceId } = useParams();
  const id = Number(serviceId);
  const current = useCurrentHousehold();
  const hid = current.household.id;
  const properties = useProperties(hid);
  const services = useUtilityServices(hid);
  const categories = useCategories(hid);
  if (!current.can('utilities.manage')) return <NoAccess title={t('util.service.edit')} t={t} />;
  const error = properties.error ?? services.error ?? categories.error;
  if (error) return <ErrorState error={error} />;
  if (!properties.data || !services.data || !categories.data) return <LoadingState />;
  const service = services.data.find((s) => s.id === id);
  if (!service) {
    return (
      <>
        <ScreenHeader title={t('util.service.edit')} back />
        <ErrorState messageKey="error.not_found" />
      </>
    );
  }
  const usable = properties.data.filter((p) => !p.archived || p.id === service.propertyId);
  return <ServiceForm key={service.id} original={service} initial={serviceStateFrom(service)} properties={usable} categories={categories.data} />;
}

export function NoAccess({ title, t }: { title: string; t: UT }) {
  return (
    <>
      <ScreenHeader title={title} back />
      <p role="alert" className="rounded-2xl bg-surface px-4 py-5 text-center text-ink-muted">
        {t('util.noManage')}
      </p>
    </>
  );
}

const FIELD_ERROR: Record<ServiceErrorCode, 'util.err.required' | 'util.err.tooLong'> = { required: 'util.err.required', too_long: 'util.err.tooLong' };

function ServiceForm({
  original,
  initial,
  properties,
  categories,
}: {
  original: UtilityService | null;
  initial: ServiceFormState;
  properties: Property[];
  categories: Category[];
}) {
  const { t } = useUt();
  const { haptic } = useShell();
  const navigate = useNavigate();
  const { household } = useCurrentHousehold();
  const hid = household.id;
  const goBack = useGoBack('/utilities');
  const [state, setState] = useState(initial);
  const [submitted, setSubmitted] = useState(false);
  const [confirmArchive, setConfirmArchive] = useState(false);
  const create = useCreateService(hid);
  const update = useUpdateService(hid);
  const set = (patch: Partial<ServiceFormState>) => setState((s) => ({ ...s, ...patch }));
  const currency = original?.currency ?? household.baseCurrency;
  const validation = validateServiceForm(state, currency);
  const errors = submitted ? validation.errors : { fields: {}, tiers: [] };
  const fieldError = (field: 'property' | 'name' | 'provider' | 'accountNumber') => {
    const code = errors.fields[field];
    return code ? t(FIELD_ERROR[code]) : null;
  };
  const metered = isMetered(state.unit);
  const unitLocked = !!original && original.status.lastReading !== null;
  const pending = create.isPending || update.isPending;
  const mutationError = original ? update.error : create.error;
  const title = original ? t('util.service.edit') : t('util.service.new');
  const validTiers = tiersFromDraft(state.tiers, currency).tiers;

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (pending) return;
    setSubmitted(true);
    if (!original) {
      const { body } = buildServiceCreateBody(state, currency);
      if (!body) return haptic('error');
      // Navigate on the server's answer itself, not after the lists refetch.
      void create.mutateAsync(body).then(
        (saved) => {
          haptic('success');
          void navigate(`/utilities/services/${saved.id}`, { replace: true });
        },
        () => haptic('error'),
      );
      return;
    }
    const { body } = buildServicePatch(original, state);
    if (!body) return haptic('error');
    if (Object.keys(body).length === 0) return goBack();
    void update.mutateAsync({ id: original.id, body }).then(
      () => {
        haptic('success');
        goBack();
      },
      () => haptic('error'),
    );
  };

  const expenseCategories = categories.filter((c) => c.kind === 'expense' && (!c.archived || c.id === state.categoryId));
  const categoryLabel = (c: Category) => {
    const parent = c.parentId !== null ? categories.find((p) => p.id === c.parentId) : undefined;
    return parent ? `${parent.name} · ${c.name}` : c.name;
  };

  return (
    <>
      <ScreenHeader title={title} back />
      <form onSubmit={onSubmit} noValidate aria-label={title} className="flex min-w-0 flex-col gap-5">
        {!original ? (
          <ChipGroup
            label={t('util.service.kind')}
            value={state.kind}
            onChange={(kind: UtilityKind) => {
              haptic('selection');
              setState((s) => switchKind(s, kind, categories, t(KINDS[kind].nameKey)));
            }}
            options={UTILITY_KINDS.map((k) => ({ value: k, label: t(KINDS[k].nameKey), icon: createElement(KINDS[k].icon, { size: 18, 'aria-hidden': true }) }))}
          />
        ) : null}

        {properties.length > 1 || !original ? (
          <SelectField label={t('util.service.property')} value={state.propertyId ?? ''} onChange={(e) => set({ propertyId: e.target.value ? Number(e.target.value) : null })}>
            {state.propertyId === null ? <option value="">{t('util.service.pickProperty')}</option> : null}
            {properties.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </SelectField>
        ) : null}
        {fieldError('property') ? (
          <p role="alert" className="-mt-3 px-1 text-[13px] text-danger">
            {fieldError('property')}
          </p>
        ) : null}

        <Field label={t('util.service.name')} value={state.name} onChange={(e) => set({ name: e.target.value, nameEdited: true })} maxLength={NAME_MAX} autoComplete="off" error={fieldError('name')} />
        <Field label={t('util.service.provider')} placeholder={t('util.service.providerPlaceholder')} value={state.provider} onChange={(e) => set({ provider: e.target.value })} maxLength={PROVIDER_MAX} autoComplete="off" error={fieldError('provider')} />
        <Field
          label={t('util.service.accountNumber')}
          hint={t('util.service.accountNumberHint')}
          value={state.accountNumber}
          onChange={(e) => set({ accountNumber: e.target.value })}
          maxLength={ACCOUNT_NUMBER_MAX}
          autoComplete="off"
          inputMode="text"
          error={fieldError('accountNumber')}
        />

        <div className="flex flex-col gap-1.5">
          <span className="px-1 text-[14px] font-medium text-ink">{t('util.service.unit')}</span>
          {unitLocked ? (
            <p className="rounded-xl bg-surface px-4 py-3 text-[14px] text-ink-muted">{t('util.service.unitLocked', { unit: t(UNIT_KEY[state.unit]) })}</p>
          ) : (
            <Segmented
              label={t('util.service.unit')}
              value={state.unit}
              onChange={(unit: UtilityUnit) =>
                set({
                  unit,
                  ...(unit === 'none' ? { tiers: [], readingDay: null, prepaid: false } : state.tiers.length === 0 ? { tiers: [{ upTo: '', price: '' }] } : {}),
                })
              }
              options={UNITS.map((u) => ({ value: u, label: t(u === 'none' ? 'util.unit.noneShort' : UNIT_KEY[u]) }))}
            />
          )}
        </div>

        {metered ? (
          <CheckRow checked={state.prepaid} onChange={(prepaid) => set({ prepaid })} label={t('util.service.prepaid')} hint={t('util.service.prepaidHint')} />
        ) : null}

        {metered ? (
          <TariffEditor tiers={state.tiers} onChange={(tiers) => set({ tiers })} unit={state.unit} currency={currency} errors={errors.tiers} valid={validTiers} />
        ) : null}

        <SelectField label={t('util.service.category')} value={state.categoryId ?? ''} onChange={(e) => set({ categoryId: e.target.value ? Number(e.target.value) : null })}>
          <option value="">{t('util.service.categoryAuto')}</option>
          {expenseCategories.map((c) => (
            <option key={c.id} value={c.id}>
              {categoryLabel(c)}
            </option>
          ))}
        </SelectField>

        <DayOfMonthSelect t={t} label={t('util.service.billingDay')} hint={t('util.service.billingDayHint')} value={state.billingDay} onChange={(billingDay) => set({ billingDay })} />
        {metered ? (
          <DayOfMonthSelect t={t} label={t('util.service.readingDay')} hint={t('util.service.readingDayHint')} value={state.readingDay} onChange={(readingDay) => set({ readingDay })} />
        ) : null}

        {mutationError ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(utilErrorKey(mutationError, 'service'))}
          </p>
        ) : null}

        {original ? (
          <Button variant={original.archived ? 'secondary' : 'danger'} block icon={<Archive size={18} aria-hidden="true" />} onClick={() => setConfirmArchive(true)}>
            {original.archived ? t('util.unarchive') : t('util.service.archive')}
          </Button>
        ) : null}

        <StickyActions>
          <Button type="submit" block loading={pending && !confirmArchive} className="min-h-12 text-[16px]">
            {t('common.save')}
          </Button>
        </StickyActions>
      </form>

      {original ? (
        <ConfirmDialog
          open={confirmArchive}
          title={original.archived ? t('util.service.unarchiveTitle', { name: original.name }) : t('util.service.archiveTitle', { name: original.name })}
          body={original.archived ? undefined : t('util.service.archiveBody')}
          confirmLabel={original.archived ? t('util.unarchive') : t('util.archive')}
          loading={update.isPending}
          error={confirmArchive && update.error ? t(utilErrorKey(update.error, 'service')) : null}
          onCancel={() => setConfirmArchive(false)}
          onConfirm={() =>
            void update.mutateAsync({ id: original.id, body: { archived: !original.archived } }).then(
              () => {
                haptic('success');
                setConfirmArchive(false);
                goBack();
              },
              () => haptic('error'),
            )
          }
        />
      ) : null}
    </>
  );
}
