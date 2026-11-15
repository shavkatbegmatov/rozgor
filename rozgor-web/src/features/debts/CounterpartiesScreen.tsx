import { useState, type FormEvent } from 'react';
import { useSearchParams } from 'react-router';
import { Archive, ArchiveRestore, ChevronRight } from 'lucide-react';
import { useCounterparties, useUpdateCounterparty } from '../../api/debts';
import type { Counterparty, CounterpartyKind } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import type { MessageKey } from '../../i18n';
import { useT } from '../../i18n/context';
import { errorKey } from '../../lib/errorMessage';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { Segmented } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { Row, Section } from '../../ui/Section';
import { Sheet } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';
import {
  COUNTERPARTY_KIND_KEY,
  buildCounterpartyUpdate,
  counterpartyForm,
  sortForManagement,
  type CounterpartyErrors,
  type CounterpartyField,
  type CounterpartyForm,
} from './model';
import { DebtIcon } from './parts';

const KINDS: readonly CounterpartyKind[] = ['person', 'shop', 'bank', 'other'];

const rowClass =
  'relative flex min-h-16 w-full items-center gap-3 px-4 py-2.5 text-left hover:bg-surface-muted active:bg-surface-muted ' +
  "[&+&]:before:absolute [&+&]:before:top-0 [&+&]:before:right-0 [&+&]:before:left-16 [&+&]:before:h-px [&+&]:before:bg-line [&+&]:before:content-['']";

/** People, shops and banks the household has debts with: rename, change details, archive. */
export function CounterpartiesScreen() {
  const { t } = useT();
  const current = useCurrentHousehold();
  const canWrite = current.can('tx.write');
  const list = useCounterparties(current.household.id);
  const [params, setParams] = useSearchParams();
  const editId = Number(params.get('edit'));
  const editing = canWrite ? list.data?.find((c) => c.id === editId) : undefined;
  const open = (id: number) => setParams({ edit: String(id) }, { replace: true });
  const close = () => setParams({}, { replace: true });

  return (
    <>
      <ScreenHeader title={t('cp.title')} back />
      {list.isPending ? <LoadingState /> : null}
      {list.isError ? <ErrorState error={list.error} onRetry={() => void list.refetch()} /> : null}
      {list.isSuccess && list.data.length === 0 ? <p className="px-6 py-10 text-center text-ink-muted">{t('cp.empty')}</p> : null}
      {list.isSuccess && list.data.length > 0 ? (
        <Section footer={t('cp.hint')}>
          {sortForManagement(list.data).map((c) => {
            const content = (
              <>
                <DebtIcon kind={c.kind} />
                <span className="min-w-0 flex-1">
                  <span className="flex flex-wrap items-center gap-x-1.5 gap-y-0.5">
                    <span className="min-w-0 truncate">{c.name}</span>
                    {c.archived ? (
                      <span className="inline-flex shrink-0 items-center rounded-md bg-surface-muted px-1.5 py-0.5 text-[11px] font-medium text-ink-muted">
                        {t('cp.archived')}
                      </span>
                    ) : null}
                  </span>
                  <span className="block truncate text-[13px] text-ink-muted">
                    {[t(COUNTERPARTY_KIND_KEY[c.kind]), c.phone, c.note].filter(Boolean).join(' · ')}
                  </span>
                </span>
              </>
            );
            return canWrite ? (
              <button key={c.id} type="button" className={rowClass} onClick={() => open(c.id)}>
                {content}
                <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
              </button>
            ) : (
              <Row key={c.id}>{content}</Row>
            );
          })}
        </Section>
      ) : null}
      {!canWrite ? <p className="px-1 text-[14px] text-ink-muted">{t('debt.readOnly')}</p> : null}
      {/* Keyed by id: opening another one starts from its own values. */}
      {editing ? <CounterpartySheet key={editing.id} counterparty={editing} onClose={close} /> : null}
    </>
  );
}

const ERROR: Record<CounterpartyField, Partial<Record<NonNullable<CounterpartyErrors[CounterpartyField]>, MessageKey>>> = {
  name: { required: 'debt.err.nameRequired', too_long: 'debt.err.nameTooLong' },
  phone: { invalid: 'debt.err.phone' },
  note: { too_long: 'cp.err.noteTooLong' },
};

function CounterpartySheet({ counterparty, onClose }: { counterparty: Counterparty; onClose: () => void }) {
  const { t } = useT();
  const { haptic } = useShell();
  const { household } = useCurrentHousehold();
  const update = useUpdateCounterparty(household.id);
  const [form, setForm] = useState<CounterpartyForm>(() => counterpartyForm(counterparty));
  const [submitted, setSubmitted] = useState(false);
  const set = (patch: Partial<CounterpartyForm>) => setForm((f) => ({ ...f, ...patch }));
  const errors = submitted ? buildCounterpartyUpdate(counterparty, form).errors : {};
  const err = (field: CounterpartyField) => {
    const code = errors[field];
    const key = code ? ERROR[field][code] : undefined;
    return key ? t(key) : null;
  };

  // mutateAsync: closing does not wait for (or depend on) the background refresh.
  const save = (body: Parameters<typeof update.mutateAsync>[0]['body']) =>
    void update.mutateAsync({ id: counterparty.id, body }).then(
      () => {
        haptic('success');
        onClose();
      },
      () => haptic('error'),
    );

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (update.isPending) return;
    setSubmitted(true);
    const { body, changed } = buildCounterpartyUpdate(counterparty, form);
    if (!body) return haptic('error');
    if (!changed) return onClose();
    save(body);
  };

  return (
    <Sheet
      open
      title={t('cp.editTitle')}
      onClose={onClose}
      footer={
        <Button type="submit" form="counterparty-form" block loading={update.isPending && update.variables?.body.archived === undefined} className="min-h-12 text-[16px]">
          {t('common.save')}
        </Button>
      }
    >
      <form id="counterparty-form" onSubmit={onSubmit} noValidate aria-label={t('cp.editTitle')} className="flex min-w-0 flex-col gap-4">
        <Field label={t('debt.cpName')} value={form.name} maxLength={80} autoComplete="off" onChange={(e) => set({ name: e.target.value })} error={err('name')} />
        <Segmented label={t('debt.cpKind')} value={form.kind} onChange={(kind) => set({ kind })} options={KINDS.map((k) => ({ value: k, label: t(COUNTERPARTY_KIND_KEY[k]) }))} />
        <Field
          label={t('debt.cpPhone')}
          hint={t('debt.cpPhoneHint')}
          type="tel"
          inputMode="tel"
          autoComplete="off"
          maxLength={20}
          value={form.phone}
          onChange={(e) => set({ phone: e.target.value })}
          error={err('phone')}
        />
        <Field label={t('cp.note')} value={form.note} maxLength={300} autoComplete="off" onChange={(e) => set({ note: e.target.value })} error={err('note')} />

        <div className="flex flex-col gap-1.5 border-t border-line pt-4">
          <Button
            variant="secondary"
            block
            loading={update.isPending && update.variables?.body.archived !== undefined}
            disabled={update.isPending}
            icon={counterparty.archived ? <ArchiveRestore size={18} aria-hidden="true" /> : <Archive size={18} aria-hidden="true" />}
            onClick={() => save({ kind: counterparty.kind, archived: !counterparty.archived })}
          >
            {t(counterparty.archived ? 'cp.restore' : 'cp.archive')}
          </Button>
          <p className="px-1 text-[13px] text-ink-muted">{t('cp.archiveHint')}</p>
        </div>

        {update.error ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(errorKey(update.error))}
          </p>
        ) : null}
      </form>
    </Sheet>
  );
}
