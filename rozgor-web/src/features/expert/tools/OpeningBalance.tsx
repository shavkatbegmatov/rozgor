/**
 * "Boshlangʻich qoldiq": the account's opening balance — the row every balance starts from. Entering
 * a past period usually begins by moving it to the period's start with the bank's balance there.
 * Written at once through the batch (`type: opening` create, or an update of the row with its
 * `updatedAt`), and only with an empty draft: the grid's rows and the draft must not drift apart.
 */
import { useState } from 'react';
import { Flag } from 'lucide-react';
import type { Account, Transaction } from '../../../api/types';
import { ApiError } from '../../../api/errors';
import { minorToInput, minorToNumber, parseAmount } from '../../../lib/amount';
import { dayKey, timeOfDay } from '../../../lib/dates';
import { errorKey } from '../../../lib/errorMessage';
import { formatMoney } from '../../../lib/money';
import { uuid } from '../../../lib/uuid';
import { useCheckpointActions, useOpening } from '../data/useCheckpoints';
import type { ExpertT } from '../i18n';
import { dayTimeAt } from '../model/marks';
import type { FormatContext } from '../table/format';
import { signedMoney, whenText } from '../table/markText';
import { Dialog } from '../ui/Dialog';
import { Btn, inputClass, labelClass } from '../ui/primitives';
import type { ToastTone } from '../ui/useToast';
import { cx } from '../ui/cx';

export function OpeningBalance({
  t,
  fmt,
  today,
  hid,
  account,
  draftEmpty,
  defaultDay,
  onNotice,
}: {
  t: ExpertT;
  fmt: FormatContext;
  today: string;
  hid: number;
  account: Account;
  draftEmpty: boolean;
  /** A new opening balance's day (the period's first). */
  defaultDay: string;
  onNotice: (text: string, tone: ToastTone) => void;
}) {
  const opening = useOpening(hid, account.id);
  const actions = useCheckpointActions(hid, account.id);
  const [open, setOpen] = useState(false);
  const row = opening.data ?? null;
  return (
    <section className="space-y-2 border-b border-line p-4" aria-labelledby="opening-title">
      <h4 id="opening-title" className="text-sm font-semibold">
        {t('expert.opening.title')}
      </h4>
      {opening.isPending ? null : row ? (
        <p className="flex items-center gap-2 text-[0.8125rem] tabular">
          <Flag className="size-3.5 shrink-0 text-ink-muted" aria-hidden="true" />
          <span className="font-medium">{signedMoney(row.amountMinor, account.currency)}</span>
          <span className="text-ink-muted">{whenText(row.occurredAt, fmt, today)}</span>
        </p>
      ) : (
        <p className="text-[0.8125rem] text-ink-muted">{t('expert.opening.none')}</p>
      )}
      <Btn size="sm" disabled={!draftEmpty || opening.isPending || account.archived} onClick={() => setOpen(true)}>
        {t(row ? 'expert.opening.change' : 'expert.opening.add')}
      </Btn>
      {!draftEmpty ? <p className="text-xs text-ink-muted">{t('expert.rec.adjustNeedsEmpty')}</p> : null}
      {open ? (
        <OpeningForm
          t={t}
          fmt={fmt}
          account={account}
          row={row}
          defaultDay={defaultDay}
          onClose={() => setOpen(false)}
          onSubmit={async (amountMinor, occurredAt) => {
            try {
              await actions.opening(
                row
                  ? { op: 'update', id: row.id, expectedUpdatedAt: row.updatedAt, patch: { amountMinor, occurredAt } }
                  : { op: 'create', transaction: { type: 'opening', accountId: account.id, amountMinor, occurredAt, clientId: uuid() } },
              );
              setOpen(false);
              onNotice(t('expert.opening.done'), 'success');
              return null;
            } catch (error) {
              if (error instanceof ApiError && error.status === 409 && error.code === 'transaction_changed') {
                setOpen(false);
                onNotice(t('expert.opening.changed'), 'error');
                return null;
              }
              if (error instanceof ApiError && (error.details?.fields as Record<string, string> | undefined)?.accountId === 'opening_exists') {
                setOpen(false);
                onNotice(t('expert.opening.exists'), 'error');
                return null;
              }
              return t('expert.cp.failed', { reason: t(errorKey(error)) });
            }
          }}
        />
      ) : null}
    </section>
  );
}

function OpeningForm({
  t,
  fmt,
  account,
  row,
  defaultDay,
  onClose,
  onSubmit,
}: {
  t: ExpertT;
  fmt: FormatContext;
  account: Account;
  row: Transaction | null;
  defaultDay: string;
  onClose: () => void;
  /** Writes; the error to show, or null when done. */
  onSubmit: (amountMinor: number, occurredAt: string) => Promise<string | null>;
}) {
  const [amount, setAmount] = useState(row ? minorToInput(row.amountMinor, account.currency) : '');
  const [day, setDay] = useState(row ? dayKey(row.occurredAt, fmt.timezone) : defaultDay);
  const startTime = row ? timeOfDay(row.occurredAt, fmt.timezone) : '';
  const [time, setTime] = useState(startTime === '00:00' ? '' : startTime);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const parsed = parseAmount(amount, account.currency, { allowNegative: true });
  const next = parsed.ok ? parsed.minor : null;
  // The current balance moves by exactly the change of the opening amount.
  const preview = next !== null ? BigInt(account.balanceMinor) + next - BigInt(row?.amountMinor ?? 0) : null;
  const money = (v: bigint | number) => formatMoney(v, account.currency);

  const submit = async () => {
    if (next === null) return setError(t('expert.cp.badBalance'));
    if (next === 0n) return setError(t('expert.opening.zero'));
    // Without a time: the day's start, before the account's first row that day.
    const at = dayTimeAt(day, time, fmt.timezone, 'start');
    if (!at) return setError(t(time.trim() ? 'expert.cp.badTime' : 'expert.cp.badDay'));
    setBusy(true);
    setError(null);
    const problem = await onSubmit(minorToNumber(next), at);
    setBusy(false);
    setError(problem);
  };

  return (
    <Dialog
      open
      title={t('expert.opening.title')}
      onClose={onClose}
      closeLabel={t('expert.dismiss')}
      backdropCloses={false}
      initialFocus="#opening-amount"
      footer={
        <>
          <Btn onClick={onClose}>{t('common.cancel')}</Btn>
          <Btn variant="primary" type="submit" form="opening-form" disabled={busy || !amount.trim()}>
            {t('expert.opening.apply')}
          </Btn>
        </>
      }
    >
      <form
        id="opening-form"
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        <div>
          <label className={labelClass} htmlFor="opening-amount">
            {`${t('expert.opening.amount')}, ${account.currency}`}
          </label>
          <input
            id="opening-amount"
            className={cx(inputClass, 'text-right tabular')}
            inputMode="decimal"
            autoComplete="off"
            value={amount}
            onChange={(e) => {
              setAmount(e.target.value);
              setError(null);
            }}
          />
        </div>
        <div className="grid grid-cols-2 gap-3">
          <div>
            <label className={labelClass} htmlFor="opening-day">
              {t('expert.cp.day')}
            </label>
            <input id="opening-day" type="date" className={cx(inputClass, 'tabular')} value={day} onChange={(e) => setDay(e.target.value)} />
          </div>
          <div>
            <label className={labelClass} htmlFor="opening-time">
              {t('expert.cp.time')}
            </label>
            <input id="opening-time" type="time" className={cx(inputClass, 'tabular')} value={time} onChange={(e) => setTime(e.target.value)} />
          </div>
        </div>
        <p className="-mt-1 text-xs text-ink-muted">{t('expert.opening.timeHint')}</p>
        {preview !== null ? (
          <p className="rounded-lg bg-surface-muted px-3 py-2 text-sm font-medium tabular" aria-live="polite">
            {t('expert.opening.preview', { from: money(account.balanceMinor), to: money(preview) })}
          </p>
        ) : null}
        {row && row.reconciled.length > 0 ? <p className="rounded-lg bg-warning-soft px-3 py-2 text-[0.8125rem]">{t('expert.opening.marked')}</p> : null}
        <p className="text-xs text-ink-muted">{t('expert.opening.now')}</p>
        {error ? (
          <p role="alert" className="text-[0.8125rem] text-danger">
            {error}
          </p>
        ) : null}
      </form>
    </Dialog>
  );
}
