/**
 * "Hisobni solishtirish": the account's balances over the period (the grid shows its rows in time
 * order with "Qoldiq"), the durable checkpoints kept on the server ("Nazorat nuqtalari") and the
 * opening balance, a quick comparison with the bank's statement kept in this window only ("Tezkor
 * solishtirish": the first interval where a difference appears, with the rows likely behind it), and
 * "Farqni toʻgʻrilash". The checkpoints, the opening balance and the correction write at once (the
 * latter two only with an empty draft); everything else stays in the draft.
 */
import { useState } from 'react';
import { CircleAlert, CircleCheck, X } from 'lucide-react';
import type { Account } from '../../../api/types';
import { dayKey } from '../../../lib/dates';
import { formatDay } from '../../../lib/dateLabels';
import { parseAmount } from '../../../lib/amount';
import { formatMoney } from '../../../lib/money';
import type { GridRow } from '../model/draft';
import type { RowKey } from '../model/types';
import { cellText, type FormatContext } from '../table/format';
import type { ExpertT } from '../i18n';
import { Dialog } from '../ui/Dialog';
import { Btn, IconButton, inputClass, labelClass } from '../ui/primitives';
import { cx } from '../ui/cx';
import { Back } from './DuplicatesView';
import type { CheckpointResult, Discrepancy, Reconciliation } from './reconcile';
import { CheckpointsSection, type CheckpointsSectionProps } from './CheckpointsSection';
import { OpeningBalance } from './OpeningBalance';

export type StatementState = { kind: 'loading' } | { kind: 'error'; tooLong: boolean; retry: () => void } | { kind: 'ready'; rec: Reconciliation };

/** What "Farqni toʻgʻrilash" will send: the balance it was computed from, and the balance it sets. */
export interface AdjustAsk {
  expected: bigint;
  target: bigint;
  /** Asked again because the account moved after the first confirmation (409 balance_changed). */
  changed: boolean;
}

export function ReconcileView({
  t,
  fmt,
  today,
  hid,
  periodFrom,
  periodTo,
  picked,
  onPick,
  loaded,
  onShowRows,
  onGoto,
  onNotice,
  account,
  accountLabel,
  state,
  results,
  first,
  rowByKey,
  cursorRow,
  reachesNow,
  draftEmpty,
  adjustTarget,
  adjusting,
  ask,
  onAsk,
  onCancelAsk,
  onCheckpoint,
  onRemoveCheckpoint,
  onNarrow,
  onJump,
  onRefresh,
  onAdjust,
  onClose,
}: Pick<CheckpointsSectionProps, 'hid' | 'picked' | 'onPick' | 'loaded' | 'onShowRows' | 'onGoto' | 'onNotice'> & {
  t: ExpertT;
  fmt: FormatContext;
  today: string;
  /** The period's days (a new checkpoint starts at its end, a new opening balance at its start). */
  periodFrom: string;
  periodTo: string;
  account: Account;
  /** The account's name with its owner ("Naqd pul · Jasur"): several wallets share a name. */
  accountLabel: string;
  state: StatementState;
  results: readonly CheckpointResult[];
  first: Discrepancy | null;
  rowByKey: ReadonlyMap<RowKey, GridRow>;
  cursorRow: GridRow | null;
  reachesNow: boolean;
  draftEmpty: boolean;
  adjustTarget: bigint | null;
  /** Busy: refreshing before asking, or sending the correction. */
  adjusting: boolean;
  /** The confirmation, with the numbers it was computed from (null: closed). */
  ask: AdjustAsk | null;
  /** "Farqni toʻgʻrilash": the screen reads everything again, then asks. */
  onAsk: () => void;
  onCancelAsk: () => void;
  onCheckpoint: (key: RowKey, bank: bigint) => void;
  onRemoveCheckpoint: (key: RowKey) => void;
  onNarrow: (keys: readonly RowKey[]) => void;
  onJump: (key: RowKey) => void;
  onRefresh: () => void;
  onAdjust: () => void;
  onClose: () => void;
}) {
  const money = (v: bigint | number) => formatMoney(v, account.currency);
  const rowParts = (key: RowKey) => {
    const row = rowByKey.get(key);
    if (!row) return null;
    return { date: `${formatDay(t, dayKey(row.tx.occurredAt, fmt.timezone), today)} ${cellText('time', row.tx, fmt)}`, amount: cellText('amount', row.tx, fmt) };
  };
  /** "Qator: 1-oktabr 08:57, −176 625 soʻm" — the checkpoint input's caption. */
  const rowLabel = (key: RowKey) => {
    const parts = rowParts(key);
    return parts ? t('expert.rec.row', parts) : '…';
  };
  /** The same without the caption word, for ranges and lists. */
  const rowShort = (key: RowKey) => {
    const parts = rowParts(key);
    return parts ? `${parts.date}, ${parts.amount}` : '…';
  };

  let head;
  let tail = null;
  if (state.kind === 'loading') {
    head = (
      <p className="p-4 text-sm text-ink-muted" role="status">
        {t('expert.rec.loading')}
      </p>
    );
  } else if (state.kind === 'error') {
    head = (
      <div className="space-y-2 p-4 text-sm" role="alert">
        <p className="flex gap-2 text-danger">
          <CircleAlert className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          {state.tooLong ? t('expert.rec.tooLong') : t('expert.rec.error')}
        </p>
        {state.tooLong ? null : (
          <Btn size="sm" onClick={state.retry}>
            {t('common.retry')}
          </Btn>
        )}
      </div>
    );
  } else {
    const r = state.rec;
    // The saved state against the current balance: a statement read before a save is projected; the
    // draft's own changes are not saved yet, so they are left out of this comparison.
    const closingShown = r.stale && !r.draftTouches ? (r.projectedClosing ?? r.closing) : r.closing;
    const inAccount = cursorRow !== null && r.order.includes(cursorRow.key);
    const adjustReason = !draftEmpty ? t('expert.rec.adjustNeedsEmpty') : !reachesNow ? t('expert.rec.adjustNeedsNow') : adjustTarget === null ? t('expert.rec.adjustNeedsCheckpoint') : null;
    head = (
      <>
        <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 border-b border-line p-4 text-[0.8125rem]">
          <dt className="text-ink-muted">{t('expert.rec.opening')}</dt>
          <dd className="text-right font-medium tabular">{money(r.opening)}</dd>
          <dt className="text-ink-muted">{t('expert.rec.closing')}</dt>
          <dd className="text-right font-medium tabular">{money(r.closing)}</dd>
          {r.projectedClosing !== null ? (
            <>
              <dt className="text-ink-muted" title={t('expert.rec.projectedHint')}>
                {t('expert.rec.projected')}
              </dt>
              <dd className="text-right text-ink-muted italic tabular" title={t('expert.rec.projectedHint')}>
                {`≈ ${money(r.projectedClosing)}`}
              </dd>
            </>
          ) : null}
          <dt className="text-ink-muted">{t('expert.rec.current')}</dt>
          <dd className="text-right font-medium tabular">{money(account.balanceMinor)}</dd>
          <dd className="col-span-2 mt-1 flex gap-1.5 text-xs text-ink-muted">
            {!reachesNow ? (
              t('expert.rec.notNow')
            ) : BigInt(account.balanceMinor) === closingShown ? (
              <>
                <CircleCheck className="size-3.5 shrink-0 text-positive" aria-hidden="true" />
                {t('expert.rec.matches')}
              </>
            ) : (
              t('expert.rec.mismatch', { amount: money(BigInt(account.balanceMinor) - closingShown) })
            )}
          </dd>
        </dl>
        {r.unmatched > 0 ? (
          <div className="flex items-start gap-2 border-b border-line bg-warning-soft px-4 py-2.5 text-[0.8125rem]">
            <p className="flex-1">{t('expert.rec.unmatched', { count: r.unmatched })}</p>
            <Btn size="sm" onClick={onRefresh}>
              {t('expert.rec.refresh')}
            </Btn>
          </div>
        ) : null}
        {r.order.length === 0 ? <p className="border-b border-line p-4 text-sm text-ink-muted">{t('expert.rec.noRows')}</p> : null}
      </>
    );
    tail = (
      <>
        {/* In this window only: drawn apart from the durable checkpoints above (dashed, muted). */}
        <section className="m-4 space-y-3 rounded-xl border border-dashed border-line p-3" aria-labelledby="rec-quick">
          <h4 id="rec-quick" className="text-sm font-semibold text-ink-muted">
            {t('expert.rec.checkpoints')}
          </h4>
          <p className="text-[0.8125rem] text-ink-muted">{t('expert.rec.checkpointHint')}</p>
          {cursorRow && inAccount ? (
            <CheckpointInput
              key={cursorRow.key}
              t={t}
              label={rowLabel(cursorRow.key)}
              currency={account.currency}
              placeholder={r.balances.get(cursorRow.key) ? money(r.balances.get(cursorRow.key)!.value) : ''}
              onSubmit={(bank) => onCheckpoint(cursorRow.key, bank)}
            />
          ) : (
            <p className="text-xs text-ink-muted">{cursorRow ? t('expert.rec.notInAccount') : t('expert.rec.pickRow')}</p>
          )}
          {results.length > 0 ? (
            <table className="w-full text-[0.8125rem]">
              <thead className="text-xs text-ink-muted">
                <tr>
                  <th scope="col" className="pb-1 text-left font-medium">
                    {t('expert.col.date')}
                  </th>
                  <th scope="col" className="pb-1 text-right font-medium">
                    {t('expert.rec.col.bank')}
                  </th>
                  <th scope="col" className="pb-1 text-right font-medium">
                    {t('expert.rec.col.diff')}
                  </th>
                  <th scope="col" className="w-0" />
                </tr>
              </thead>
              <tbody>
                {results.map((cp) => {
                  const row = rowByKey.get(cp.key);
                  return (
                    <tr key={cp.key} className="border-t border-line/70">
                      <td className="py-1">
                        <button type="button" className="text-left text-link hover:underline tabular" onClick={() => onJump(cp.key)}>
                          {row ? `${formatDay(t, dayKey(row.tx.occurredAt, fmt.timezone), today)} ${cellText('time', row.tx, fmt)}` : '…'}
                        </button>
                      </td>
                      <td className="py-1 text-right tabular" title={cp.app !== null ? `${t('expert.rec.col.app')}: ${money(cp.app)}` : undefined}>
                        {money(cp.bank)}
                      </td>
                      <td className={cx('py-1 text-right font-medium tabular', cp.diff === 0n ? 'text-positive' : 'text-danger')}>
                        {cp.diff === null ? '—' : cp.diff === 0n ? '=' : `${cp.diff > 0n ? '+' : ''}${money(cp.diff)}`}
                      </td>
                      <td className="py-0.5 pl-1">
                        <IconButton label={t('expert.rec.remove')} onClick={() => onRemoveCheckpoint(cp.key)} className="size-6">
                          <X className="size-3.5" aria-hidden="true" />
                        </IconButton>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          ) : null}
          {results.length > 0 && !first && results.every((c) => c.diff === 0n) ? (
            <p className="flex items-center gap-1.5 text-[0.8125rem] text-positive">
              <CircleCheck className="size-4" aria-hidden="true" />
              {t('expert.rec.allEqual')}
            </p>
          ) : null}
          {first ? (
            <div className="space-y-2 rounded-xl border border-danger/30 bg-danger-soft p-3 text-[0.8125rem]">
              <p className="font-medium text-danger">
                {t('expert.rec.firstDiff', { amount: `${money(first.amount < 0n ? -first.amount : first.amount)}, ${first.amount > 0n ? t('expert.rec.bankMore') : t('expert.rec.bankLess')}`, count: first.keys.length })}
              </p>
              <p className="text-xs text-ink-muted tabular">
                {t('expert.range', { from: first.after ? rowShort(first.after) : t('expert.rec.periodStart'), to: rowShort(first.upTo) })}
              </p>
              <Btn size="sm" onClick={() => onNarrow(first.keys)}>
                {t('expert.rec.narrow')}
              </Btn>
              {first.hints.length > 0 ? (
                <div>
                  <p className={labelClass}>{t('expert.rec.hints')}</p>
                  <ul className="space-y-1">
                    {first.hints.map((h) => (
                      <li key={h.key}>
                        <button type="button" className="text-left text-link hover:underline" onClick={() => onJump(h.key)}>
                          {rowShort(h.key)}
                        </button>
                        {`: ${t(h.kind === 'equal' ? 'expert.rec.hint.equal' : 'expert.rec.hint.half')}`}
                      </li>
                    ))}
                  </ul>
                </div>
              ) : null}
            </div>
          ) : null}
        </section>

        <section className="space-y-2 p-4">
          <h4 className="text-sm font-semibold">{t('expert.rec.adjust')}</h4>
          <p className="text-[0.8125rem] text-ink-muted">{t('expert.rec.adjustHint')}</p>
          <Btn size="sm" variant="primary" onClick={onAsk} disabled={adjustReason !== null || adjusting}>
            {t('expert.rec.adjust')}
          </Btn>
          {adjustReason ? <p className="text-xs text-ink-muted">{adjustReason}</p> : null}
        </section>
      </>
    );
  }

  return (
    <div className="flex min-h-full flex-col">
      <Back t={t} onBack={onClose} title={`${t('expert.tools.rec.title')}: ${accountLabel}`} />
      {head}
      <CheckpointsSection
        t={t}
        fmt={fmt}
        today={today}
        hid={hid}
        account={account}
        defaultDay={periodTo < today ? periodTo : today}
        picked={picked}
        onPick={onPick}
        loaded={loaded}
        onShowRows={onShowRows}
        onGoto={onGoto}
        onNotice={onNotice}
      />
      <OpeningBalance t={t} fmt={fmt} today={today} hid={hid} account={account} draftEmpty={draftEmpty} defaultDay={periodFrom} onNotice={onNotice} />
      {tail}
      <Dialog
        open={ask !== null}
        title={t('expert.rec.adjust.title')}
        onClose={onCancelAsk}
        closeLabel={t('expert.dismiss')}
        footer={
          <>
            <Btn onClick={onCancelAsk}>{t('common.cancel')}</Btn>
            <Btn variant="primary" data-autofocus disabled={adjusting} onClick={onAdjust}>
              {t('expert.rec.adjust.ok')}
            </Btn>
          </>
        }
      >
        {ask ? (
          <>
            {ask.changed ? <p className="mb-2 rounded-lg bg-warning-soft px-3 py-2 text-[0.8125rem]">{t('expert.rec.adjust.changed')}</p> : null}
            <p>
              {t('expert.rec.adjust.body', {
                account: accountLabel,
                from: money(ask.expected),
                to: money(ask.target),
                amount: `${ask.target - ask.expected > 0n ? '+' : ''}${money(ask.target - ask.expected)}`,
              })}
            </p>
          </>
        ) : null}
      </Dialog>
    </div>
  );
}

function CheckpointInput({ t, label, currency, placeholder, onSubmit }: { t: ExpertT; label: string; currency: string; placeholder: string; onSubmit: (bank: bigint) => void }) {
  const [text, setText] = useState('');
  const [error, setError] = useState(false);
  const submit = () => {
    // A balance can be negative (a card in overdraft).
    const parsed = parseAmount(text, currency, { allowNegative: true });
    if (!parsed.ok) return setError(true);
    onSubmit(parsed.minor);
    setText('');
    setError(false);
  };
  return (
    <form
      className="space-y-1.5 rounded-xl bg-surface-muted p-2.5"
      onSubmit={(e) => {
        e.preventDefault();
        submit();
      }}
    >
      <p className="text-xs text-ink-muted tabular">{label}</p>
      <label className={labelClass} htmlFor="rec-bank">
        {t('expert.rec.bankBalance')}
      </label>
      <div className="flex gap-2">
        <input
          id="rec-bank"
          className={cx(inputClass, 'tabular', error && 'border-danger')}
          inputMode="decimal"
          autoComplete="off"
          value={text}
          placeholder={placeholder}
          aria-invalid={error || undefined}
          onChange={(e) => {
            setText(e.target.value);
            setError(false);
          }}
        />
        <Btn size="md" type="submit" disabled={!text.trim()}>
          {t('expert.rec.mark')}
        </Btn>
      </div>
      {error ? <p className="text-xs text-danger">{t('expert.import.err.invalid')}</p> : null}
    </form>
  );
}
