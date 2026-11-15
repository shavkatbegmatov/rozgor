import { useRef, useState, type FormEvent } from 'react';
import { useLocation, useNavigate, useParams, useSearchParams } from 'react-router';
import { Trash2, UserRound, X } from 'lucide-react';
import { useCounterparties } from '../../api/debts';
import { ApiError } from '../../api/errors';
import { useAccounts } from '../../api/ledger';
import type { Counterparty, Gift, GiftDirection } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { useGoBack } from '../../app/navigation';
import { minorToInput } from '../../lib/amount';
import { dayKey } from '../../lib/dates';
import { errorKey } from '../../lib/errorMessage';
import { setFlash } from '../../lib/flash';
import { useIdempotencyKey } from '../../lib/idempotency';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { AmountInput, ChipGroup, Segmented, SelectField } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { ConfirmDialog } from '../../ui/Sheet';
import { CheckRow } from '../transactions/formParts';
import { RecordFields } from '../transactions/RecordFields';
import { useCurrentHousehold } from '../households/current';
import { useCreateGift, useDeleteGift, useGift, useUpdateGift } from './api';
import { useGt } from './i18n';
import { NAME_MAX, NOTE_MAX, OCCASIONS, OCCASION_MAX, buildGiftCreate, buildGiftPatch, exactPerson, GIFT_REPLAYED, giftErrorKey, matchPeople, type GiftErrors, type GiftFormState } from './model';

function NoGiftAccess({ title }: { title: string }) {
  return (
    <>
      <ScreenHeader title={title} back />
      <ErrorState messageKey="error.forbidden" />
    </>
  );
}

export function NewGiftScreen() {
  const { t } = useGt();
  const [query] = useSearchParams();
  const current = useCurrentHousehold();
  const people = useCounterparties(current.household.id, current.can('ledger.read'));
  if (!current.can('tx.write')) return <NoGiftAccess title={t('gift.new')} />;
  if (people.isPending) return <LoadingState />;
  if (people.isError) return <ErrorState error={people.error} />;
  const preset = Number(query.get('counterpartyId'));
  const picked = people.data.find((c) => c.id === preset && !c.archived);
  const initial: GiftFormState = {
    direction: query.get('direction') === 'received' ? 'received' : 'given',
    counterpartyId: picked?.id ?? null,
    whoText: '',
    occasion: '',
    occurredOn: dayKey(new Date(), current.timezone),
    amount: '',
    currency: current.household.baseCurrency,
    note: '',
    record: false,
    accountId: null,
    categoryId: null,
  };
  // Another household selected: a fresh form (its people, its accounts).
  return <GiftForm key={current.household.id} original={null} initial={initial} people={people.data} />;
}


export function EditGiftScreen() {
  const { t } = useGt();
  const { giftId } = useParams();
  const id = Number(giftId);
  const current = useCurrentHousehold();
  const writable = current.can('tx.write');
  const valid = Number.isSafeInteger(id) && id > 0;
  const people = useCounterparties(current.household.id, writable);
  const one = useGift(current.household.id, id, writable && valid);
  const gift = one.data;
  if (!writable) return <NoGiftAccess title={t('gift.editTitle')} />;
  const missing = !valid || (one.error instanceof ApiError && one.error.status === 404);
  if (!missing && (people.isPending || one.isPending)) return <LoadingState />;
  if (!missing && (people.isError || one.isError)) return <ErrorState error={people.error ?? one.error} />;
  if (missing || !gift || !people.data) {
    return (
      <>
        <ScreenHeader title={t('gift.editTitle')} back />
        <ErrorState messageKey="error.not_found" />
      </>
    );
  }
  const initial: GiftFormState = {
    direction: gift.direction,
    counterpartyId: gift.counterpartyId,
    whoText: '',
    occasion: gift.occasion,
    occurredOn: gift.occurredOn,
    amount: minorToInput(gift.amountMinor, gift.currency),
    currency: gift.currency,
    note: gift.note,
    record: false,
    accountId: null,
    categoryId: null,
  };
  return <GiftForm key={`${current.household.id}:${gift.id}`} original={gift} initial={initial} people={people.data} />;
}

function GiftForm({ original, initial, people }: { original: Gift | null; initial: GiftFormState; people: readonly Counterparty[] }) {
  const { t } = useGt();
  const { haptic } = useShell();
  const navigate = useNavigate();
  const { key: locationKey } = useLocation();
  const current = useCurrentHousehold();
  const hid = current.household.id;
  const goBack = useGoBack('/gifts');
  const idem = useIdempotencyKey();
  const accounts = useAccounts(hid);
  const create = useCreateGift(hid);
  const update = useUpdateGift(hid);
  const remove = useDeleteGift(hid);
  const [state, setState] = useState(initial);
  const [submitted, setSubmitted] = useState(false);
  const [deleting, setDeleting] = useState(false);
  // One request per tap; and a `clientId` so that a lost answer never writes a second gift.
  const busy = useRef(false);
  const set = (patch: Partial<GiftFormState>) => setState((s) => ({ ...s, ...patch }));
  const result = original ? buildGiftPatch(original, state, people) : buildGiftCreate(state, people);
  const shown: GiftErrors = submitted ? result.errors : {};
  const title = original ? t('gift.editTitle') : t('gift.new');
  const currencies = [...new Set([state.currency, current.household.baseCurrency, ...(accounts.data ?? []).filter((a) => !a.archived).map((a) => a.currency)])];
  const mutationError = original ? update.error : create.error;
  const given = state.direction === 'given';

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (busy.current) return;
    setSubmitted(true);
    if (!result.body) return haptic('error');
    if (original && Object.keys(result.body).length === 0) return goBack();
    busy.current = true;
    const fail = (error: unknown) => {
      busy.current = false;
      // 409: the key was used for a different gift — the next attempt is a new request.
      if (error instanceof ApiError && error.code === 'conflict') idem.reset();
      haptic('error');
    };
    if (original) {
      void update.mutateAsync({ id: original.id, body: result.body }).then(() => {
        haptic('success');
        goBack();
      }, fail);
      return;
    }
    const body = { ...result.body, clientId: idem.keyFor(result.body) };
    void create.mutateAsync(body).then(({ gift, replayed }) => {
      idem.reset();
      haptic('success');
      // Saved earlier (200): say what was actually saved, never the form's values.
      if (replayed) {
        const name = people.find((c) => c.id === gift.counterpartyId)?.name ?? state.whoText.trim();
        setFlash(GIFT_REPLAYED, { name, amount: formatMoney(gift.amountMinor, gift.currency) });
      }
      // Back where the user came from; opened directly (a bot link), to that person's page.
      if (locationKey !== 'default') void navigate(-1);
      else void navigate(`/gifts/people/${gift.counterpartyId}`, { replace: true });
    }, fail);
  };

  const onDelete = () => {
    if (!original || busy.current) return;
    busy.current = true;
    void remove.mutateAsync(original.id).then(
      () => {
        haptic('success');
        setDeleting(false);
        goBack();
      },
      () => {
        busy.current = false;
        haptic('error');
      },
    );
  };

  return (
    <>
      <ScreenHeader title={title} back />
      <form onSubmit={onSubmit} noValidate aria-label={title} className="flex min-w-0 flex-col gap-5">
        <Segmented<GiftDirection>
          label={t('gift.field.direction')}
          value={state.direction}
          onChange={(direction) => set({ direction, categoryId: null })}
          options={[
            { value: 'given', label: t('gift.direction.given') },
            { value: 'received', label: t('gift.direction.received') },
          ]}
        />

        <WhoPicker
          people={people}
          counterpartyId={state.counterpartyId}
          text={state.whoText}
          onPick={(counterpartyId) => set({ counterpartyId, whoText: '' })}
          onText={(whoText) => set({ whoText })}
          error={shown.who ? t('gift.err.who') : null}
        />

        <div className="flex flex-col gap-2">
          <Field
            label={t('gift.field.occasion')}
            placeholder={t('gift.field.occasionPlaceholder')}
            value={state.occasion}
            maxLength={OCCASION_MAX}
            autoComplete="off"
            onChange={(e) => set({ occasion: e.target.value })}
            error={shown.occasion ? t('gift.err.occasion') : null}
          />
          <ChipGroup
            label={t('gift.field.occasionChips')}
            labelHidden
            value={OCCASIONS.find((k) => t(k) === state.occasion) ?? null}
            onChange={(key) => set({ occasion: t(key) })}
            options={OCCASIONS.map((k) => ({ value: k, label: t(k) }))}
          />
        </div>

        <AmountInput label={t('gift.field.amount')} value={state.amount} onChange={(amount) => set({ amount })} currency={state.currency} error={shown.amount ? t('gift.err.amount') : null} />

        <div className={currencies.length > 1 ? 'grid grid-cols-2 gap-3' : ''}>
          {currencies.length > 1 ? (
            <SelectField label={t('gift.field.currency')} value={state.currency} onChange={(e) => set({ currency: e.target.value, accountId: null })}>
              {currencies.map((c) => (
                <option key={c} value={c}>
                  {c}
                </option>
              ))}
            </SelectField>
          ) : null}
          <Field label={t('gift.field.date')} type="date" value={state.occurredOn} onChange={(e) => set({ occurredOn: e.target.value })} />
        </div>

        <Field label={t('gift.field.note')} value={state.note} maxLength={NOTE_MAX} autoComplete="off" onChange={(e) => set({ note: e.target.value })} />

        {!original ? (
          <div className="flex flex-col gap-3">
            <CheckRow checked={state.record} onChange={(record) => set({ record })} label={t(given ? 'gift.record.given' : 'gift.record.received')} hint={t('gift.record.hint')} />
            {state.record ? (
              <RecordFields
                hid={hid}
                currency={state.currency}
                kind={given ? 'expense' : 'income'}
                preferred={given ? ['celebrations', 'gifts'] : ['gift_income']}
                value={{ accountId: state.accountId, categoryId: state.categoryId }}
                onChange={(next) => set(next)}
                error={shown.record ? t('gift.err.record') : null}
              />
            ) : null}
          </div>
        ) : original.transactionId !== null ? (
          <p className="px-1 text-[13px] text-ink-muted">{t('gift.linked')}</p>
        ) : null}

        {mutationError ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(giftErrorKey(mutationError))}
          </p>
        ) : null}

        {original ? (
          <Button variant="danger" block icon={<Trash2 size={18} aria-hidden="true" />} onClick={() => setDeleting(true)}>
            {t('gift.delete')}
          </Button>
        ) : null}

        <StickyActions>
          <Button type="submit" block loading={create.isPending || update.isPending} className="min-h-12 text-[16px]">
            {t('common.save')}
          </Button>
        </StickyActions>
      </form>
      <ConfirmDialog
        open={deleting}
        title={t('gift.delete.title')}
        body={t('gift.delete.body')}
        confirmLabel={t('gift.delete')}
        loading={remove.isPending}
        error={remove.error ? t(errorKey(remove.error)) : null}
        onCancel={() => {
          remove.reset();
          setDeleting(false);
        }}
        onConfirm={onDelete}
      />
    </>
  );
}

/**
 * "Kim": pick a person from the household's counterparties, or type a new name — created with the
 * gift (contract: GiftInput.counterparty). Typing an existing name picks that person.
 */
function WhoPicker({
  people,
  counterpartyId,
  text,
  onPick,
  onText,
  error,
}: {
  people: readonly Counterparty[];
  counterpartyId: number | null;
  text: string;
  onPick: (id: number | null) => void;
  onText: (text: string) => void;
  error: string | null;
}) {
  const { t } = useGt();
  const picked = counterpartyId === null ? undefined : people.find((c) => c.id === counterpartyId);
  if (picked) {
    return (
      <div className="flex flex-col gap-1.5">
        <span className="text-[14px] font-medium text-ink">{t('gift.field.who')}</span>
        <div className="flex min-h-12 items-center gap-3 rounded-xl border border-accent bg-accent-soft px-3.5">
          <UserRound size={18} className="shrink-0 text-accent" aria-hidden="true" />
          <span className="min-w-0 flex-1 truncate font-medium" data-testid="gift-who">
            {picked.name}
          </span>
          <button type="button" className="-mr-2 inline-flex size-11 items-center justify-center rounded-full text-ink-muted" onClick={() => onPick(null)} aria-label={t('gift.field.whoChange')}>
            <X size={18} aria-hidden="true" />
          </button>
        </div>
      </div>
    );
  }
  const active = people.filter((c) => !c.archived);
  const suggestions = text.trim() ? matchPeople(active, text).slice(0, 6) : [...active].sort((a, b) => a.name.localeCompare(b.name)).slice(0, 6);
  const exact = exactPerson(active, text);
  const isNew = text.trim().length > 0 && !exact;
  return (
    <div className="flex flex-col gap-2">
      <Field label={t('gift.field.who')} placeholder={t('gift.field.whoPlaceholder')} hint={isNew ? t('gift.field.whoNewNote') : t('gift.field.whoHint')} value={text} maxLength={NAME_MAX} autoComplete="off" onChange={(e) => onText(e.target.value)} error={error} />
      {suggestions.length > 0 ? (
        <ChipGroup
          label={t('gift.field.whoSuggestions')}
          labelHidden
          value={null}
          onChange={(id: number) => onPick(id)}
          options={suggestions.map((c) => ({ value: c.id, label: c.name }))}
        />
      ) : null}
      {isNew ? <p className="px-1 text-[13px] font-medium text-link">{t('gift.field.whoNew', { name: text.trim() })}</p> : null}
    </div>
  );
}
