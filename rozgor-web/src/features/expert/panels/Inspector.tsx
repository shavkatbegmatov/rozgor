/**
 * One row in detail: its values as editable fields (the same rules as the grid), what changed and what
 * it was, a conflict with a version saved elsewhere, the save error, its reconciliation marks, its
 * links, and the way to the full form for what this screen does not change.
 */
import { useState, type ReactNode } from 'react';
import { CircleCheck, ExternalLink, Lock, RotateCcw, Split, Trash2, TriangleAlert, CircleAlert, Undo2 } from 'lucide-react';
import type { Transaction, TransactionBalanceStatus } from '../../../api/types';
import { formatMoney } from '../../../lib/money';
import { dayKey } from '../../../lib/dates';
import { formatDay } from '../../../lib/dateLabels';
import { debtPartyName, transactionTitle, type Lookups } from '../../transactions/lookups';
import { direction } from '../model/arrange';
import type { ProjectedBalance } from '../model/balances';
import { FIELD_COLUMN } from '../model/columns';
import type { GridRow } from '../model/draft';
import type { Loss, RowMarks } from '../model/marks';
import { editableFields, isCrossCurrency, isFeeRow, isSealed, readOnlyReason } from '../model/rules';
import type { RowError } from '../model/saveErrors';
import { FIELD_PATCH, NEW_TYPES, PATCH_FIELDS, type EditField, type FieldValue, type NewType, type PatchField } from '../model/types';
import { cellText, statedBalanceText, type FormatContext } from '../table/format';
import { initialText, parseText } from '../table/fieldText';
import { StatusIcon } from '../table/cells';
import { checkpointWhen, confirmedText, onlyMoved } from '../table/markText';
import { STATUS_LABEL, rowStatus } from '../table/status';
import type { ExpertT } from '../i18n';
import { Combobox, type ChoiceItem } from '../ui/Combobox';
import { Btn, Choice, inputClass, labelClass } from '../ui/primitives';
import { cx } from '../ui/cx';

const FIELDS_BY_TYPE: Record<Transaction['type'], EditField[]> = {
  expense: ['date', 'time', 'amount', 'category', 'account', 'member', 'note'],
  income: ['date', 'time', 'amount', 'category', 'account', 'member', 'note'],
  transfer: ['date', 'time', 'amount', 'account', 'toAccount', 'toAmount', 'member', 'note'],
  opening: ['date', 'time', 'amount', 'account', 'note'],
  adjustment: ['date', 'time', 'amount', 'account', 'note'],
  debt_out: ['date', 'time', 'amount', 'account', 'member', 'note'],
  debt_in: ['date', 'time', 'amount', 'account', 'member', 'note'],
  debt_charge: ['date', 'time', 'amount', 'category', 'member', 'note'],
  debt_opening: ['date', 'time', 'amount', 'member', 'note'],
};

const PATCH_COLUMN: Record<PatchField, EditField> = {
  occurredAt: 'date',
  amountMinor: 'amount',
  toAmountMinor: 'toAmount',
  categoryId: 'category',
  accountId: 'account',
  toAccountId: 'toAccount',
  memberId: 'member',
  note: 'note',
  statedBalanceMinor: 'statedBalance',
};

export interface InspectorProps {
  t: ExpertT;
  row: GridRow;
  error: RowError | null;
  fmt: FormatContext;
  lookups: Lookups;
  myMemberId: number;
  today: string;
  locked: boolean;
  choicesFor: (row: GridRow, field: EditField) => readonly ChoiceItem[];
  onSet: (field: EditField, value: FieldValue) => string | null;
  onToggleDelete: () => void;
  onRevert: () => void;
  onKeepTheirs: () => void;
  onReapply: () => void;
  onJump: (id: number) => void;
  /** A new row's type (expense, income, transfer). */
  onSetType: (type: NewType) => void;
  /** "Boʻlish…": null when the row cannot be split. */
  onSplit: (() => void) | null;
  /** The row's reconciliation marks as the grid reads them. */
  marks: RowMarks;
  /** A checkpoint's instant, when the account's checkpoints are loaded. */
  checkpointAt: (accountId: number, checkpointId: number) => string | null;
  /** Projected balance for the grid's active/primary account on this row. */
  projectedBalance: ProjectedBalance | null;
  /** One-click verify/unverify for one account on a saved untouched row. */
  onVerifyBalance: ((accountId: number, verified: boolean) => Promise<void>) | null;
  /** Jump into Reconcile view for an account with a mismatch or broken mark. */
  onReconcile?: (accountId: number) => void;
}

export function Inspector(p: InspectorProps) {
  const { t, row, fmt } = p;
  const tx = row.tx;
  const status = rowStatus(row, !!p.error, p.myMemberId);
  const d = direction(tx, fmt);
  const sealed = isSealed(tx, p.myMemberId);
  const gone = row.deleted || row.cascade;
  const editable = new Set(gone || p.locked ? [] : editableFields(tx, p.myMemberId));
  const title = transactionTitle(tx, p.lookups, (key, params) => t(key, params));
  // The received amount is a field of its own only between currencies; otherwise it is the amount.
  const fields = FIELDS_BY_TYPE[tx.type].filter((f) => f !== 'toAmount' || isCrossCurrency(tx));

  return (
    <div className="space-y-4 p-4">
      <div>
        <div className="flex items-center gap-2 text-xs text-ink-muted">
          <span className="rounded-md bg-surface-muted px-1.5 py-0.5 font-medium">{t(`tx.type.${tx.type}`)}</span>
          {status ? (
            <span className="inline-flex items-center gap-1">
              <StatusIcon status={status} label={t(STATUS_LABEL[status])} />
              <span aria-hidden="true">{t(STATUS_LABEL[status])}</span>
            </span>
          ) : null}
        </div>
        <p className={cx('mt-2 text-2xl font-semibold tracking-tight tabular', d === 'in' && 'text-positive', gone && 'text-ink-muted line-through')}>{cellText('amount', tx, fmt)}</p>
        <p className="mt-0.5 truncate text-sm">{title}</p>
        <p className="text-xs text-ink-muted tabular">
          {formatDay(t, dayKey(tx.occurredAt, fmt.timezone), p.today)} · {cellText('time', tx, fmt)}
        </p>
      </div>

      {row.isNew && !p.locked ? (
        <div>
          <span className={labelClass}>{t('expert.col.type')}</span>
          <Choice label={t('expert.col.type')} value={tx.type as NewType} options={NEW_TYPES.map((type) => ({ value: type, label: t(`tx.type.${type}`) }))} onChange={p.onSetType} />
        </div>
      ) : null}

      {row.conflict && row.entry?.kind === 'server' ? <ConflictBlock {...p} /> : null}

      {p.error ? (
        <div role="alert" className="flex gap-2.5 rounded-xl border border-danger/30 bg-danger-soft p-3 text-sm text-danger">
          <CircleAlert className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          <p>{t(p.error.message)}</p>
        </div>
      ) : null}

      {sealed ? (
        <p className="flex gap-2 rounded-xl bg-surface-muted p-3 text-[0.8125rem] text-ink-muted">
          <Lock className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          {t('expert.readonly.sealed')}
        </p>
      ) : null}

      <div className="space-y-3">
        {fields.map((field) => (
          <Field
            key={field}
            {...p}
            field={field}
            editable={editable.has(field)}
            changed={row.changed.has(FIELD_PATCH[field])}
            invalid={p.error?.field === field}
          />
        ))}
      </div>

      <BalancesSection {...p} />

      {p.marks.kind !== 'none' ? <Marks {...p} /> : null}

      <Meta {...p} />

      <div className="flex flex-wrap gap-2 border-t border-line pt-4">
        {row.id !== null ? (
          <a href={`/tx/${row.id}`} target="_blank" rel="noopener" className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-line px-3 text-sm font-medium hover:bg-hover" title={t('expert.inspect.openFormHint')}>
            <ExternalLink className="size-4" aria-hidden="true" />
            {t('expert.inspect.openForm')}
          </a>
        ) : null}
        {row.entry ? (
          <Btn icon={<Undo2 className="size-4" aria-hidden="true" />} onClick={p.onRevert} disabled={p.locked}>
            {t('expert.inspect.revert')}
          </Btn>
        ) : null}
        {p.onSplit ? (
          <Btn icon={<Split className="size-4" aria-hidden="true" />} onClick={p.onSplit} disabled={p.locked}>
            {t('expert.tools.split.open')}
          </Btn>
        ) : null}
        {!sealed && !row.cascade ? (
          <Btn variant={row.deleted ? 'secondary' : 'danger'} icon={row.deleted ? <RotateCcw className="size-4" aria-hidden="true" /> : <Trash2 className="size-4" aria-hidden="true" />} onClick={p.onToggleDelete} disabled={p.locked}>
            {row.deleted ? t('expert.inspect.restore') : t('expert.inspect.delete')}
          </Btn>
        ) : null}
      </div>
    </div>
  );
}

function Field(p: InspectorProps & { field: EditField; editable: boolean; changed: boolean; invalid: boolean }) {
  const { t, row, field, fmt } = p;
  const label = t(`expert.col.${field}`);
  const previous = p.changed && row.saved ? (field === 'statedBalance' ? statedBalanceText(row.saved) : cellText(FIELD_COLUMN[field], row.saved, fmt)) : null;
  const reason = p.editable ? null : readOnlyReason(row.tx, field, p.myMemberId);
  let control: ReactNode;
  if (!p.editable) {
    const value = field === 'statedBalance' ? statedBalanceText(row.tx) : cellText(FIELD_COLUMN[field], row.tx, fmt);
    control = (
      <p className="flex min-h-8 items-center gap-1.5 text-sm text-ink-muted" title={reason ? t(`expert.readonly.${reason}`) : undefined}>
        <span className="min-w-0 truncate">{value || '—'}</span>
        {reason ? <Lock className="size-3.5 shrink-0" aria-hidden="true" /> : null}
      </p>
    );
  } else if (field === 'category' || field === 'account' || field === 'toAccount' || field === 'member') {
    const value = field === 'category' ? row.tx.categoryId : field === 'account' ? row.tx.accountId : field === 'toAccount' ? row.tx.toAccountId : row.tx.memberId;
    control = <ChoiceField key={`${row.key}-${field}`} {...p} label={label} value={value} />;
  } else {
    control = <TextField key={`${row.key}-${field}-${initialText(row.tx, field, fmt.timezone)}`} {...p} label={label} />;
  }
  return (
    <div className={cx(p.changed && 'rounded-lg bg-changed-soft p-2 -m-2')}>
      <span className={labelClass}>{label}</span>
      {control}
      {previous !== null ? <p className="mt-1 text-xs text-ink-muted">{t('expert.was', { value: previous || t('expert.empty') })}</p> : null}
    </div>
  );
}

function TextField(p: InspectorProps & { field: EditField; label: string; invalid: boolean }) {
  const { t, row, field, fmt } = p;
  const initial = initialText(row.tx, field, fmt.timezone);
  const [text, setText] = useState(initial);
  const [error, setError] = useState<string | null>(null);
  const commit = () => {
    if (text === initial) return;
    const parsed = parseText(row.tx, field, text, fmt.timezone, t);
    if (!parsed.ok) return setError(parsed.error);
    const result = p.onSet(field, parsed.value);
    setError(result);
  };
  const common = {
    'aria-label': p.label,
    'aria-invalid': error || p.invalid ? true : undefined,
    value: text,
    onChange: (e: { target: { value: string } }) => {
      setText(e.target.value);
      setError(null);
    },
    onBlur: commit,
  };
  return (
    <>
      {field === 'note' ? (
        <textarea
          {...common}
          rows={3}
          maxLength={500}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) commit();
            if (e.key === 'Escape') setText(initial);
          }}
          className={cx(inputClass, 'h-auto resize-y py-1.5 leading-snug', (error || p.invalid) && 'border-danger')}
        />
      ) : (
        <input
          {...common}
          inputMode={field === 'amount' || field === 'toAmount' ? 'decimal' : undefined}
          onKeyDown={(e) => {
            if (e.key === 'Enter') commit();
            if (e.key === 'Escape') setText(initial);
          }}
          className={cx(inputClass, 'tabular', (field === 'amount' || field === 'toAmount') && 'text-right', (error || p.invalid) && 'border-danger')}
        />
      )}
      {error ? (
        <p role="alert" className="mt-1 text-xs text-danger">
          {error}
        </p>
      ) : null}
    </>
  );
}

function ChoiceField(p: InspectorProps & { field: EditField; label: string; value: number | null; invalid: boolean }) {
  const [error, setError] = useState<string | null>(null);
  return (
    <>
      <Combobox
        label={p.label}
        items={p.choicesFor(p.row, p.field)}
        value={p.value}
        noMatches={p.t('expert.grid.noMatches')}
        pickOne={p.t('expert.combo.pickOne')}
        invalid={!!error || p.invalid}
        onPick={(v) => setError(p.onSet(p.field, v))}
      />
      {error ? (
        <p role="alert" className="mt-1 text-xs text-danger">
          {error}
        </p>
      ) : null}
    </>
  );
}

function ConflictBlock(p: InspectorProps) {
  const { t, row, fmt } = p;
  const entry = row.entry;
  if (!entry || entry.kind !== 'server' || !row.saved) return null;
  const mine = PATCH_FIELDS.filter((f) => entry.patch[f] !== undefined);
  return (
    <div className="rounded-xl border border-warning/40 bg-warning-soft p-3 text-sm">
      <p className="flex items-center gap-2 font-semibold">
        <TriangleAlert className="size-4 shrink-0 text-warning" aria-hidden="true" />
        {t('expert.inspect.conflict.title')}
      </p>
      <p className="mt-1 text-[0.8125rem] text-ink-muted">{t('expert.inspect.conflict.body')}</p>
      {entry.deleted ? <p className="mt-2 text-[0.8125rem]">{t('expert.inspect.conflict.deleted')}</p> : null}
      {mine.length > 0 ? (
        <table className="mt-2 w-full text-[0.8125rem]">
          <thead>
            <tr className="text-left text-xs text-ink-muted">
              <th className="py-1 pr-2 font-medium" />
              <th className="py-1 pr-2 font-medium">{t('expert.inspect.theirs')}</th>
              <th className="py-1 font-medium">{t('expert.inspect.yours')}</th>
            </tr>
          </thead>
          <tbody>
            {mine.map((f) => {
              const col = PATCH_COLUMN[f];
              return (
                <tr key={f} className="border-t border-warning/20 align-top">
                  <th scope="row" className="py-1 pr-2 text-left font-medium text-ink-muted">
                    {t(`expert.col.${col}`)}
                  </th>
                  <td className="py-1 pr-2 break-words">{(f === 'statedBalanceMinor' ? statedBalanceText(row.saved!) : cellText(FIELD_COLUMN[col], row.saved!, fmt)) || '—'}</td>
                  <td className="py-1 font-medium break-words">{(f === 'statedBalanceMinor' ? statedBalanceText(row.tx) : cellText(FIELD_COLUMN[col], row.tx, fmt)) || '—'}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      ) : null}
      <div className="mt-3 flex flex-wrap gap-2">
        <Btn size="sm" onClick={p.onKeepTheirs} disabled={p.locked}>
          {t('expert.inspect.keepTheirs')}
        </Btn>
        <Btn size="sm" variant="primary" onClick={p.onReapply} disabled={p.locked}>
          {t('expert.inspect.reapply')}
        </Btn>
      </div>
    </div>
  );
}

const BAL_PILL_TONE: Record<TransactionBalanceStatus, string> = {
  auto: 'bg-surface-muted text-ink-muted',
  matched: 'bg-kind-income-soft text-positive',
  verified: 'bg-kind-income-soft text-positive',
  mismatch: 'bg-warning-soft text-warning',
  broken: 'bg-danger-soft text-danger',
};

function BalancesSection(p: InspectorProps) {
  const { t, row, fmt, projectedBalance, myMemberId, locked, today } = p;
  const tx = row.tx;
  const gone = row.deleted || row.cascade;
  const sealed = isSealed(tx, myMemberId);
  const items: ProjectedBalance[] = [];
  for (const b of tx.balances) {
    if (projectedBalance && projectedBalance.accountId === b.accountId) {
      items.push(projectedBalance);
    } else {
      items.push({
        accountId: b.accountId,
        currency: b.currency,
        value: BigInt(b.balanceAfterMinor),
        projected: false,
        status: b.status,
        statedBalanceMinor: b.statedBalanceMinor !== null ? BigInt(b.statedBalanceMinor) : null,
        statedSource: b.statedSource,
        diffMinor: b.diffMinor !== null ? BigInt(b.diffMinor) : null,
        verifiedAt: b.verifiedAt,
        verifiedBalanceMinor: b.verifiedBalanceMinor !== null ? BigInt(b.verifiedBalanceMinor) : null,
        verifiedVia: b.verifiedVia,
        extraAccounts: 0,
      });
    }
  }
  if (projectedBalance && !items.some((x) => x.accountId === projectedBalance.accountId)) {
    items.unshift(projectedBalance);
  }
  if (items.length === 0) return null;
  const canEditStated = !gone && !locked && editableFields(tx, myMemberId).includes('statedBalance');

  return (
    <div className="space-y-2">
      <p className={labelClass}>{t('expert.bal.title')}</p>
      {items.map((item) => {
        const acc = fmt.account(item.accountId);
        const cur = item.currency || acc?.currency || tx.currency;
        const signed = (n: bigint) => (n > 0n ? `+${formatMoney(n, cur)}` : `−${formatMoney(-n, cur)}`);
        const isPrimary = item.accountId === tx.accountId;
        const statedMismatch = item.statedBalanceMinor !== null && item.statedBalanceMinor !== item.value;
        const verLocked = row.isNew || row.changed.size > 0 || gone || locked || statedMismatch || !p.onVerifyBalance;
        return (
          <BalanceCard
            key={`${item.accountId}-${isPrimary ? initialText(row.tx, 'statedBalance', fmt.timezone) : ''}`}
            t={t}
            row={row}
            fmt={fmt}
            today={today}
            accountName={acc?.name ?? '…'}
            currency={cur}
            item={item}
            signedDiff={item.diffMinor !== null && item.diffMinor !== 0n ? signed(item.diffMinor) : null}
            editableStated={isPrimary && canEditStated && !sealed}
            verifyDisabled={verLocked}
            onSetStated={(v) => p.onSet('statedBalance', v)}
            onVerify={!statedMismatch && p.onVerifyBalance ? (verified) => p.onVerifyBalance!(item.accountId, verified) : null}
            onReconcile={p.onReconcile ? () => p.onReconcile!(item.accountId) : null}
          />
        );
      })}
    </div>
  );
}

function BalanceCard({
  t,
  row,
  fmt,
  today,
  accountName,
  currency,
  item,
  signedDiff,
  editableStated,
  verifyDisabled,
  onSetStated,
  onVerify,
  onReconcile,
}: {
  t: ExpertT;
  row: GridRow;
  fmt: FormatContext;
  today: string;
  accountName: string;
  currency: string;
  item: ProjectedBalance;
  signedDiff: string | null;
  editableStated: boolean;
  verifyDisabled: boolean;
  onSetStated: (value: FieldValue) => string | null;
  onVerify: ((verified: boolean) => Promise<void>) | null;
  onReconcile: (() => void) | null;
}) {
  const initial = editableStated ? initialText(row.tx, 'statedBalance', fmt.timezone) : '';
  const [statedText, setStatedText] = useState(initial);
  const [statedErr, setStatedErr] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const commitStated = () => {
    if (statedText === initial) return;
    const parsed = parseText(row.tx, 'statedBalance', statedText, fmt.timezone, t);
    if (!parsed.ok) return setStatedErr(parsed.error);
    setStatedErr(onSetStated(parsed.value));
  };

  return (
    <div className="space-y-2 rounded-xl border border-line bg-surface-muted/50 p-3 text-[0.8125rem]">
      <div className="flex items-center justify-between gap-2">
        <span className="min-w-0 truncate font-medium">{accountName}</span>
        <span className={cx('inline-flex h-5 shrink-0 items-center rounded-md px-1.5 text-[0.6875rem] font-medium whitespace-nowrap', BAL_PILL_TONE[item.status])}>
          {t(`expert.bal.${item.status}`)}
        </span>
      </div>
      <div className="flex items-baseline justify-between gap-2">
        <span className="text-xs text-ink-muted">{t('expert.bal.ledger')}</span>
        <span className={cx('font-semibold tabular', item.value < 0n && !fmt.account(item.accountId)?.allowNegative ? 'text-danger' : item.projected && 'text-ink-muted italic')} title={item.projected ? t('expert.bal.projected') : undefined}>
          {item.projected ? `≈ ${formatMoney(item.value, currency)}` : formatMoney(item.value, currency)}
        </span>
      </div>
      {item.value < 0n && !fmt.account(item.accountId)?.allowNegative ? (
        <div className="flex flex-col gap-1 rounded-lg bg-danger-soft px-2.5 py-1.5 text-xs text-danger">
          <span>{t('expert.bal.negativeHint')}</span>
          {onReconcile ? (
            <button type="button" onClick={onReconcile} className="self-start font-medium underline">
              {t('expert.bal.reconcileLink')}
            </button>
          ) : null}
        </div>
      ) : null}
      {editableStated ? (
        <div className="space-y-1">
          <div className="flex items-center justify-between gap-2">
            <span className="text-xs text-ink-muted">
              {t('expert.bal.stated')}
              {item.statedSource ? ` · ${t(`expert.bal.source.${item.statedSource}`)}` : ''}
            </span>
            {item.statedBalanceMinor !== null ? (
              <button
                type="button"
                className="text-xs text-link hover:underline"
                onClick={() => {
                  setStatedText('');
                  setStatedErr(onSetStated(''));
                }}
              >
                {t('expert.bal.clearStated')}
              </button>
            ) : null}
          </div>
          <input
            aria-label={t('expert.bal.stated')}
            aria-invalid={statedErr ? true : undefined}
            inputMode="decimal"
            placeholder={t('expert.bal.statedPlaceholder')}
            value={statedText}
            onChange={(e) => {
              setStatedText(e.target.value);
              setStatedErr(null);
            }}
            onBlur={commitStated}
            onKeyDown={(e) => {
              if (e.key === 'Enter') commitStated();
              if (e.key === 'Escape') setStatedText(initial);
            }}
            className={cx(inputClass, 'h-7 text-right text-xs tabular', statedErr && 'border-danger')}
          />
          {statedErr ? (
            <p role="alert" className="text-xs text-danger">
              {statedErr}
            </p>
          ) : null}
        </div>
      ) : item.statedBalanceMinor !== null ? (
        <div className="flex items-baseline justify-between gap-2">
          <span className="text-xs text-ink-muted">
            {t('expert.bal.stated')}
            {item.statedSource ? ` · ${t(`expert.bal.source.${item.statedSource}`)}` : ''}
          </span>
          <span className="font-medium tabular">{formatMoney(item.statedBalanceMinor, currency)}</span>
        </div>
      ) : null}
      {signedDiff ? (
        <div className={cx('flex items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-xs', item.status === 'broken' ? 'bg-danger-soft text-danger' : 'bg-warning-soft text-warning')}>
          <span className="font-medium tabular">{t('expert.bal.diff', { diff: signedDiff })}</span>
          {onReconcile ? (
            <button type="button" onClick={onReconcile} className="shrink-0 font-medium underline">
              {t('expert.bal.reconcileLink')}
            </button>
          ) : null}
        </div>
      ) : item.status === 'broken' ? (
        <p className="text-xs text-danger">{t('expert.bal.brokenHint')}</p>
      ) : null}
      {item.verifiedAt ? (
        <p className="text-xs text-ink-muted tabular">{t('expert.bal.verifiedAt', { date: formatDay(t, dayKey(item.verifiedAt, fmt.timezone), today) })}</p>
      ) : null}
      {onVerify ? (
        <div className="flex items-center justify-between gap-2 pt-0.5">
          <Btn
            size="sm"
            disabled={verifyDisabled || busy}
            icon={<CircleCheck className="size-3.5" aria-hidden="true" />}
            onClick={() => {
              setBusy(true);
              void onVerify(item.status !== 'verified').finally(() => setBusy(false));
            }}
          >
            {item.status === 'verified' ? t('expert.bal.unverify') : item.status === 'broken' ? t('expert.bal.reverify') : t('expert.bal.verify')}
          </Btn>
          {row.isNew || row.changed.size > 0 ? <span className="text-[0.7rem] text-ink-muted">{t('expert.bal.verifyUnsaved')}</span> : null}
        </div>
      ) : null}
    </div>
  );
}

/** Each account's mark: how it stands (or will, once saved), what was confirmed and by which checkpoint. */
function Marks({ t, fmt, today, marks, checkpointAt }: InspectorProps) {
  if (marks.kind === 'none') return null;
  const why = new Map<number, Loss>();
  if (marks.kind === 'broken') for (const b of marks.broken) why.set(b.mark.accountId, b.why);
  if (marks.kind === 'warn') for (const l of marks.losses) why.set(l.mark.accountId, l.why);
  const name = (id: number) => fmt.account(id)?.name ?? '…';
  return (
    <div>
      <p className={labelClass}>{t('expert.inspect.marks')}</p>
      <ul className="space-y-2 text-[0.8125rem]">
        {marks.marks.map((m) => {
          const loss = why.get(m.accountId) ?? null;
          const at = checkpointAt(m.accountId, m.checkpointId);
          return (
            <li key={m.accountId} className="flex gap-2">
              {loss === null ? (
                <CircleCheck className="mt-0.5 size-4 shrink-0 text-positive" aria-hidden="true" />
              ) : (
                <TriangleAlert className={cx('mt-0.5 size-4 shrink-0', marks.kind === 'warn' ? 'text-warning' : loss === 'moved' ? 'text-ink-muted' : 'text-danger')} aria-hidden="true" />
              )}
              <div className="min-w-0">
                <p className="font-medium">{t('expert.mark.item', { account: name(m.accountId), state: t(`expert.mark.state.${loss ?? 'ok'}`) })}</p>
                <p className="text-xs text-ink-muted tabular">{confirmedText(m, fmt, today)}</p>
                {at ? <p className="text-xs text-ink-muted tabular">{t('expert.inspect.mark.at', { date: checkpointWhen(at, fmt, today) })}</p> : null}
              </div>
            </li>
          );
        })}
      </ul>
      {marks.kind === 'partial' ? <p className="mt-2 text-xs text-ink-muted">{t('expert.mark.partial', { account: marks.missing.map(name).join(', ') })}</p> : null}
      {marks.kind === 'broken' ? <p className={cx('mt-2 text-xs', onlyMoved(marks) ? 'text-ink-muted' : 'text-danger')}>{t(onlyMoved(marks) ? 'expert.mark.movedOnly' : 'expert.mark.broken')}</p> : null}
      {marks.kind === 'warn' ? (
        <div className="mt-2 space-y-1 rounded-lg bg-warning-soft px-3 py-2 text-[0.8125rem]">
          {marks.losses.length > 0 ? <p>{t('expert.inspect.mark.lose')}</p> : null}
          {marks.enters.map((id) => (
            <p key={id}>{t('expert.inspect.mark.enters', { account: name(id) })}</p>
          ))}
        </div>
      ) : null}
    </div>
  );
}

function Meta({ t, row, fmt, lookups, onJump, today }: InspectorProps) {
  const tx = row.tx;
  const lines: ReactNode[] = [];
  if (!row.isNew) {
    lines.push(<li key="created">{t('expert.inspect.created', { name: lookups.member(tx.createdBy)?.displayName ?? '…', date: cellText('createdAt', tx, fmt) })}</li>);
    if (tx.updatedAt !== tx.createdAt) lines.push(<li key="updated">{t('expert.inspect.updated', { date: cellText('updatedAt', tx, fmt) })}</li>);
  }
  lines.push(<li key="source">{t('expert.inspect.source', { source: t(`expert.source.${tx.source}`) })}</li>);
  if (tx.debtId !== null) lines.push(<li key="debt">{t('expert.inspect.debt', { name: debtPartyName(lookups.debt(tx.debtId), lookups) })}</li>);
  if (isFeeRow(tx) && tx.relatedId !== null) {
    const parent = tx.relatedId;
    lines.push(
      <li key="fee">
        {t('expert.inspect.fee')} ·{' '}
        <button type="button" className="font-medium text-link hover:underline" onClick={() => onJump(parent)}>
          {t('expert.inspect.feeParent')}
        </button>
      </li>,
    );
  }
  if (tx.confirmStatus === 'pending') lines.push(<li key="pending">{t('expert.inspect.pending', { name: lookups.member(tx.confirmMemberId)?.displayName ?? '…' })}</li>);
  if (tx.confirmStatus === 'rejected') lines.push(<li key="rejected">{t('expert.inspect.rejected', { name: lookups.member(tx.confirmMemberId)?.displayName ?? '…' })}</li>);
  if (tx.secret && tx.secretUntil) lines.push(<li key="secret">{t('expert.inspect.secretUntil', { date: formatDay(t, tx.secretUntil, today) })}</li>);
  if (tx.recurringRuleId !== null) lines.push(<li key="recurring">{t('expert.inspect.recurring')}</li>);
  if (tx.utilityServiceId !== null) lines.push(<li key="utility">{t('expert.inspect.utility')}</li>);
  if (tx.receiptUrl) {
    lines.push(
      <li key="receipt">
        <a href={tx.receiptUrl} target="_blank" rel="noopener noreferrer" className="font-medium text-link hover:underline">
          {t('expert.inspect.receipt')}
        </a>
      </li>,
    );
  }
  return (
    <div>
      <p className={labelClass}>{t('expert.inspect.links')}</p>
      <ul className="space-y-1 text-[0.8125rem] text-ink-muted">{lines}</ul>
    </div>
  );
}
