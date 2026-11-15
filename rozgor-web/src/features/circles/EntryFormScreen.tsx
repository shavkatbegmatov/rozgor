import { useRef, useState, type FormEvent } from 'react';
import { useParams, useSearchParams } from 'react-router';
import { Trash2 } from 'lucide-react';
import type { Circle, PotDetail, PotEntry } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { useGoBack } from '../../app/navigation';
import { minorToInput } from '../../lib/amount';
import { dayKey } from '../../lib/dates';
import { setFlash } from '../../lib/flash';
import { useIdempotencyKey } from '../../lib/idempotency';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { AmountInput, ChipGroup, Segmented } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { ConfirmDialog } from '../../ui/Sheet';
import { CheckRow } from '../transactions/formParts';
import { useCurrentHousehold } from '../households/current';
import { ApiError } from '../../api/errors';
import { useCircle, useCreatePotEntry, useDeletePotEntry, usePot, usePotEntry, useUpdatePotEntry } from './api';
import { NoCircleAccess } from './CirclesScreen';
import { circleErrorKey } from './errors';
import { useCt } from './i18n';
import { ENTRY_REPLAYED, NOTE_MAX, buildEntryCreate, buildEntryPatch, canUseCircles, defaultActing, entryPrefill, entryTitle, isId, labelOf, myPotHouseholds, type EntryErrors, type EntryFormState } from './model';
import { NotFoundScreen } from './parts';
import { RecordFields } from '../transactions/RecordFields';

function useCirclePot() {
  const { circleId, potId } = useParams();
  const cid = Number(circleId);
  const pid = Number(potId);
  const current = useCurrentHousehold();
  const allowed = canUseCircles(current.me.households);
  const valid = isId(cid) && isId(pid);
  const circle = useCircle(allowed && valid ? cid : 0);
  const pot = usePot(cid, allowed && valid ? pid : 0);
  return { allowed, valid, circle, pot, cid, pid };
}

/** Why nothing can be written here: the archived circle, or the closed pot. */
function ReadOnlyPot({ title, archived }: { title: string; archived: boolean }) {
  const { t } = useCt();
  return (
    <>
      <ScreenHeader title={title} back />
      <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-ink-muted">
        {t(archived ? 'circle.err.archived' : 'pot.err.closed')}
      </p>
    </>
  );
}

/** For a counterpart in a transfer: the fund's keeper first (contributions go there), then the circle order. */
function defaultReceiver(pot: PotDetail, fromId: number | null): number | null {
  if (pot.kind === 'fund' && pot.custodianHouseholdId !== null && pot.custodianHouseholdId !== fromId) return pot.custodianHouseholdId;
  return null;
}

export function NewEntryScreen() {
  const { t } = useCt();
  const [query] = useSearchParams();
  const current = useCurrentHousehold();
  const { allowed, valid, circle, pot } = useCirclePot();
  const titleFor = (kind: string | null) => t(kind === 'transfer' ? 'entry.newTransfer' : 'entry.newExpense');
  if (!allowed) return <NoCircleAccess title={titleFor(query.get('kind'))} />;
  if (!valid) return <NotFoundScreen title={titleFor(query.get('kind'))} />;
  if (circle.isPending || pot.isPending) return <LoadingState />;
  if (circle.isError || pot.isError) return <ErrorState error={circle.error ?? pot.error} />;
  if (circle.data.archived || pot.data.closed) return <ReadOnlyPot title={titleFor(query.get('kind'))} archived={circle.data.archived} />;
  const mine = myPotHouseholds(circle.data, pot.data.members);
  if (mine.length === 0) return <NoCircleAccess title={titleFor(query.get('kind'))} />;
  const prefill = entryPrefill(
    query,
    mine.map((h) => h.householdId),
    pot.data.members.map((m) => m.householdId),
  );
  const fromId = prefill.fromId ?? defaultActing(mine, current.household.id);
  const initial: EntryFormState = {
    kind: prefill.kind ?? 'expense',
    fromId,
    toId: prefill.toId ?? defaultReceiver(pot.data, fromId),
    amount: prefill.amountMinor !== undefined ? minorToInput(prefill.amountMinor, pot.data.currency) : '',
    occurredOn: dayKey(new Date(), current.timezone),
    note: '',
    record: false,
    accountId: null,
    categoryId: null,
  };
  return <EntryForm circle={circle.data} pot={pot.data} original={null} initial={initial} />;
}

export function EditEntryScreen() {
  const { t } = useCt();
  const { entryId } = useParams();
  const id = Number(entryId);
  const { allowed, valid, circle, pot, cid, pid } = useCirclePot();
  const one = usePotEntry(cid, pid, id, allowed && valid && isId(id));
  if (!allowed) return <NoCircleAccess title={t('entry.editTitle')} />;
  const missing = !valid || !isId(id) || (one.error instanceof ApiError && one.error.status === 404);
  if (missing) return <NotFoundScreen title={t('entry.editTitle')} />;
  if (circle.isPending || pot.isPending || one.isPending) return <LoadingState />;
  if (circle.isError || pot.isError || one.isError) return <ErrorState error={circle.error ?? pot.error ?? one.error} />;
  const entry = one.data;
  if (circle.data.archived || pot.data.closed) return <ReadOnlyPot title={t('entry.editTitle')} archived={circle.data.archived} />;
  if (!entry.canEdit) return <NoCircleAccess title={t('entry.editTitle')} />;
  const initial: EntryFormState = {
    kind: entry.kind,
    fromId: entry.fromHouseholdId,
    toId: entry.toHouseholdId,
    amount: minorToInput(entry.amountMinor, entry.currency),
    occurredOn: entry.occurredOn,
    note: entry.note,
    record: false,
    accountId: null,
    categoryId: null,
  };
  return <EntryForm key={entry.id} circle={circle.data} pot={pot.data} original={entry} initial={initial} />;
}

function EntryForm({ circle, pot, original, initial }: { circle: Circle; pot: PotDetail; original: PotEntry | null; initial: EntryFormState }) {
  const { t } = useCt();
  const { haptic } = useShell();
  const potPath = `/circles/${circle.id}/pots/${pot.id}`;
  const goBack = useGoBack(potPath);
  const create = useCreatePotEntry(circle.id, pot.id);
  const update = useUpdatePotEntry(circle.id, pot.id);
  const remove = useDeletePotEntry(circle.id, pot.id);
  const [state, setState] = useState(initial);
  const [submitted, setSubmitted] = useState(false);
  const [deleting, setDeleting] = useState(false);
  // The key stays while the request is the same (a lost answer never writes twice); an edited
  // form after a failure is a new request with a new key.
  const idem = useIdempotencyKey();
  const busy = useRef(false);
  const set = (patch: Partial<EntryFormState>) => setState((s) => ({ ...s, ...patch }));
  const mine = myPotHouseholds(circle, pot.members);
  const members = circle.households.filter((h) => h.active && pot.members.some((m) => m.householdId === h.householdId));
  const receivers = members.filter((h) => h.householdId !== state.fromId);
  const result = original ? buildEntryPatch(original, state) : buildEntryCreate(state, pot.currency, '');
  const shown: EntryErrors = submitted ? result.errors : {};
  const transfer = state.kind === 'transfer';
  const title = original ? t('entry.editTitle') : t(transfer ? 'entry.newTransfer' : 'entry.newExpense');
  const mutationError = original ? update.error : create.error;
  const fromLabel = labelOf(circle, state.fromId, t);

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (busy.current) return;
    setSubmitted(true);
    if (!result.body) return haptic('error');
    if (original && Object.keys(result.body).length === 0) return goBack();
    busy.current = true;
    const fail = () => {
      busy.current = false;
      haptic('error');
    };
    if (original) {
      void update.mutateAsync({ id: original.id, body: result.body }).then(() => {
        haptic('success');
        goBack();
      }, fail);
      return;
    }
    const { clientId: _blank, ...request } = buildEntryCreate(state, pot.currency, '').body!;
    void create.mutateAsync({ ...request, clientId: idem.keyFor(request) }).then(({ entry, replayed }) => {
      idem.reset();
      haptic('success');
      // Saved before (200): the pot screen says what was actually saved, not the form's values.
      if (replayed) setFlash(ENTRY_REPLAYED, { potId: pot.id, title: entryTitle(t, circle, entry), amount: formatMoney(entry.amountMinor, entry.currency) });
      // Back in history (the pot screen it came from), not a second copy of it.
      goBack();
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
      <ScreenHeader title={title} subtitle={pot.title} back />
      <form onSubmit={onSubmit} noValidate aria-label={title} className="flex min-w-0 flex-col gap-5">
        {!original ? (
          <div className="flex flex-col gap-1.5">
            <Segmented
              label={t('entry.field.kind')}
              value={state.kind}
              onChange={(kind) => set({ kind, toId: kind === 'transfer' ? (state.toId ?? defaultReceiver(pot, state.fromId)) : state.toId })}
              options={[
                { value: 'expense', label: t('entry.kind.expense') },
                { value: 'transfer', label: t('entry.kind.transfer') },
              ]}
            />
            <p className="px-1 text-[13px] text-ink-muted">{t(transfer ? 'entry.kind.transferHint' : 'entry.kind.expenseHint')}</p>
          </div>
        ) : null}

        {!original && mine.length > 1 ? (
          <ChipGroup
            label={t('entry.field.from')}
            value={state.fromId}
            onChange={(fromId) => set({ fromId, toId: state.toId === fromId ? null : state.toId, accountId: null, categoryId: null })}
            options={mine.map((h) => ({ value: h.householdId, label: h.label }))}
          />
        ) : null}

        {transfer ? (
          <div className="flex flex-col gap-1">
            <ChipGroup label={t('entry.field.to')} value={state.toId} onChange={(toId) => set({ toId })} options={receivers.map((h) => ({ value: h.householdId, label: h.label }))} />
            {shown.to ? (
              <p role="alert" className="px-1 text-[13px] text-danger">
                {t('entry.err.to')}
              </p>
            ) : null}
            {pot.kind === 'fund' && pot.custodianHouseholdId !== null ? <p className="px-1 text-[13px] text-ink-muted">{t('entry.fundHint', { label: labelOf(circle, pot.custodianHouseholdId, t) })}</p> : null}
          </div>
        ) : null}

        <AmountInput
          label={t('entry.field.amount')}
          value={state.amount}
          onChange={(amount) => set({ amount })}
          currency={pot.currency}
          autoFocus={!original && !state.amount}
          error={shown.amount ? t('entry.err.amount') : null}
        />

        <Field label={t('entry.field.date')} type="date" value={state.occurredOn} onChange={(e) => set({ occurredOn: e.target.value })} />
        <Field
          label={t('entry.field.note')}
          placeholder={t('entry.field.notePlaceholder')}
          value={state.note}
          maxLength={NOTE_MAX}
          autoComplete="off"
          onChange={(e) => set({ note: e.target.value })}
          error={shown.note ? t('entry.err.note') : null}
        />

        {!original && state.fromId !== null ? (
          <div className="flex flex-col gap-3">
            <CheckRow checked={state.record} onChange={(record) => set({ record })} label={t('entry.record')} hint={t('entry.recordHint', { label: fromLabel })} />
            {state.record ? (
              <RecordFields
                hid={state.fromId}
                currency={pot.currency}
                kind="expense"
                preferred={pot.kind === 'event' ? ['celebrations', 'other'] : ['other']}
                value={{ accountId: state.accountId, categoryId: state.categoryId }}
                onChange={(next) => set(next)}
                error={shown.record ? t('entry.err.record') : null}
              />
            ) : null}
          </div>
        ) : null}

        {transfer && state.toId !== null ? <p className="px-1 text-[13px] text-ink-muted">{t('entry.transferHint', { to: labelOf(circle, state.toId, t) })}</p> : null}
        {original ? (
          <div className="flex flex-col gap-1 px-1 text-[13px] text-ink-muted">
            {original.kind === 'transfer' ? <p>{t('entry.editAskAgain')}</p> : null}
            <p>{t('entry.editHint')}</p>
          </div>
        ) : null}

        {mutationError ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(circleErrorKey(mutationError, 'entry'))}
          </p>
        ) : null}

        {original ? (
          <Button variant="danger" block icon={<Trash2 size={18} aria-hidden="true" />} onClick={() => setDeleting(true)}>
            {t('entry.delete')}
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
        title={t('entry.delete.title')}
        body={t('entry.delete.body')}
        confirmLabel={t('entry.delete')}
        loading={remove.isPending}
        error={remove.error ? t(circleErrorKey(remove.error, 'entry')) : null}
        onCancel={() => {
          remove.reset();
          setDeleting(false);
        }}
        onConfirm={onDelete}
      />
    </>
  );
}
