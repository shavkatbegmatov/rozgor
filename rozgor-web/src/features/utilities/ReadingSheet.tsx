import { useState } from 'react';
import { Calculator, Trash } from 'lucide-react';
import type { MeterReading, UtilityService } from '../../api/types';
import { formatDay } from '../../lib/dateLabels';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { AmountInput } from '../../ui/controls';
import { Field } from '../../ui/Field';
import { ConfirmDialog, Sheet } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';
import { CheckRow, DayPicker } from '../transactions/formParts';
import { utilErrorKey } from './errors';
import { useUt, type UtilKey } from './i18n';
import { useDeleteReading, useSaveReading } from './mutations';
import { formatQty, UNIT_KEY } from './format';
import { QuantityInput } from './parts';
import {
  READING_NOTE_MAX,
  buildReadingBody,
  readingPreview,
  readingStateFrom,
  resetOffered,
  validateReading,
  type ReadingErrorCode,
  type ReadingFormState,
} from './readingForm';
import { toMilli } from './tariff';

const READING_ERROR: Record<ReadingErrorCode, UtilKey> = {
  required: 'util.reading.err.required',
  future: 'tx.err.future',
  duplicate: 'util.reading.err.duplicate',
  invalid: 'util.reading.err.invalid',
  too_precise: 'util.reading.err.tooPrecise',
  too_large: 'amount.err.tooLarge',
  lower: 'util.reading.err.lower',
  above_next: 'util.reading.err.aboveNext',
  too_long: 'util.err.noteLong',
};

/**
 * Record or correct a reading. While typing, it shows what the value means: consumption since the
 * previous reading, per day, and the expected cost by the tariff with its tiers — computed here,
 * exactly, as an estimate; the saved figures come from the server.
 */
export function ReadingSheet({
  service: s,
  readings,
  editing,
  today,
  onClose,
}: {
  service: UtilityService;
  readings: MeterReading[];
  editing: MeterReading | null;
  today: string;
  onClose: () => void;
}) {
  const { t } = useUt();
  const { haptic } = useShell();
  const { household } = useCurrentHousehold();
  const save = useSaveReading(household.id, s.id);
  const remove = useDeleteReading(household.id, s.id);
  const [state, setState] = useState<ReadingFormState>(() =>
    editing ? readingStateFrom(editing, s.currency) : { day: today, value: '', reset: false, balance: '', note: '' },
  );
  const [submitted, setSubmitted] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const ctx = { readings, editing, tariff: s.tariff, currency: s.currency, prepaid: s.prepaid, today };
  const { errors } = validateReading(state, ctx);
  const shown = submitted ? errors : errors.value === 'lower' || errors.value === 'above_next' || errors.day === 'duplicate' ? errors : {};
  const err = (field: keyof typeof errors) => (shown[field] ? t(READING_ERROR[shown[field]]) : null);
  const preview = readingPreview(state, ctx);
  const set = (patch: Partial<ReadingFormState>) => setState((x) => ({ ...x, ...patch }));
  const unit = t(UNIT_KEY[s.unit]);
  const title = editing ? t('util.reading.edit') : t('util.reading.add');

  const submit = () => {
    if (save.isPending) return;
    setSubmitted(true);
    const { body } = buildReadingBody(state, ctx);
    if (!body) return haptic('error');
    // Close on the server's answer itself, not after the lists refetch.
    void save.mutateAsync({ id: editing?.id ?? null, body }).then(
      () => {
        haptic('success');
        onClose();
      },
      () => haptic('error'),
    );
  };

  const previousValue = toMilli(preview.previous?.value);
  return (
    <>
      <Sheet
        open={!confirmDelete}
        title={title}
        onClose={onClose}
        footer={
          <div className="flex flex-col gap-2">
            <Button block loading={save.isPending} onClick={submit} className="min-h-12 text-[16px]">
              {t('common.save')}
            </Button>
            {editing ? (
              <Button variant="danger" block icon={<Trash size={18} aria-hidden="true" />} onClick={() => setConfirmDelete(true)}>
                {t('util.reading.delete')}
              </Button>
            ) : null}
          </div>
        }
      >
        <form
          className="flex flex-col gap-4"
          aria-label={title}
          noValidate
          onSubmit={(e) => {
            e.preventDefault();
            submit();
          }}
        >
          <DayPicker value={state.day} onChange={(day) => set({ day })} today={today} error={err('day')} />
          <QuantityInput
            label={t('util.reading.value')}
            value={state.value}
            onChange={(value) => set({ value })}
            unit={unit}
            large
            autoFocus={!editing}
            error={err('value')}
            hint={preview.previous && previousValue !== null ? t('util.reading.previous', { value: formatQty(t, previousValue, s.unit), date: formatDay(t, preview.previous.readingOn, today) }) : t('util.reading.first')}
          />
          {resetOffered(state, ctx) ? (
            <CheckRow checked={state.reset} onChange={(reset) => set({ reset })} label={t('util.reading.reset')} hint={t('util.reading.resetHint')} />
          ) : null}

          <Preview preview={preview} service={s} />

          {s.prepaid ? (
            <AmountInput
              label={t('util.reading.balance')}
              hint={t('util.reading.balanceHint')}
              value={state.balance}
              onChange={(balance) => set({ balance })}
              currency={s.currency}
              size="normal"
              allowNegative
              error={err('balance')}
            />
          ) : null}
          <Field label={t('tx.note')} value={state.note} onChange={(e) => set({ note: e.target.value })} maxLength={READING_NOTE_MAX} autoComplete="off" error={err('note')} />
          {editing?.hasPhoto ? <p className="text-[13px] text-ink-muted">{t('util.reading.hasPhoto')}</p> : null}
          {!editing ? <p className="text-[13px] text-ink-muted">{t('util.reading.photoHint')}</p> : null}
          {save.error ? (
            <p role="alert" className="text-[14px] text-danger">
              {t(utilErrorKey(save.error, 'reading'))}
            </p>
          ) : null}
        </form>
      </Sheet>
      {editing ? (
        <ConfirmDialog
          open={confirmDelete}
          title={t('util.reading.deleteTitle', { date: formatDay(t, editing.readingOn, today) })}
          body={t('util.reading.deleteBody')}
          confirmLabel={t('util.reading.delete')}
          loading={remove.isPending}
          error={remove.isError ? t(utilErrorKey(remove.error, 'reading')) : null}
          onCancel={() => setConfirmDelete(false)}
          onConfirm={() =>
            void remove.mutateAsync(editing.id).then(
              () => {
                haptic('success');
                onClose();
              },
              () => haptic('error'),
            )
          }
        />
      ) : null}
    </>
  );
}

function Preview({ preview, service: s }: { preview: ReturnType<typeof readingPreview>; service: UtilityService }) {
  const { t } = useUt();
  if (preview.consumptionMilli === null) return null;
  return (
    <section aria-label={t('util.preview.title')} className="flex flex-col gap-1 rounded-xl bg-surface px-4 py-3">
      <p className="flex items-center gap-2 text-[13px] text-ink-muted">
        <Calculator size={16} aria-hidden="true" />
        {t('util.preview.title')}
      </p>
      <p className="font-semibold tabular">
        {preview.days !== null ? t('util.preview.used', { value: formatQty(t, preview.consumptionMilli, s.unit), days: preview.days }) : t('util.preview.usedNoDays', { value: formatQty(t, preview.consumptionMilli, s.unit) })}
      </p>
      {preview.dailyMilli !== null ? <p className="text-[14px] text-ink-muted tabular">{t('util.reading.perDay', { value: formatQty(t, preview.dailyMilli, s.unit, 2) })}</p> : null}
      {preview.cost ? (
        <>
          <p className="mt-1 font-semibold tabular">{t('util.preview.cost', { amount: formatMoney(preview.cost.totalMinor, s.currency) })}</p>
          {preview.cost.lines.length > 1 ? (
            <ul className="flex flex-col gap-0.5 text-[13px] text-ink-muted tabular">
              {preview.cost.lines.map((l) => (
                <li key={l.index}>
                  {t('util.preview.line', { qty: formatQty(t, l.quantityMilli, s.unit), price: formatMoney(l.priceMinor, s.currency), cost: formatMoney(l.costMinor, s.currency) })}
                </li>
              ))}
            </ul>
          ) : null}
          <p className="text-[12px] text-ink-muted">{t('util.preview.estimate')}</p>
        </>
      ) : s.tariff.length === 0 ? (
        <p className="text-[13px] text-ink-muted">{t('util.preview.noTariff')}</p>
      ) : null}
    </section>
  );
}
