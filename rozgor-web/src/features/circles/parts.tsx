import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import { Archive, CircleX, Clock, EyeOff, Pencil } from 'lucide-react';
import { ScreenHeader } from '../../app/layout';
import { ErrorState } from '../../ui/ErrorState';
import { useAccounts } from '../../api/ledger';
import type { Circle, GapRecord, PotEntry, PotRecord } from '../../api/types';
import { useT } from '../../i18n/context';
import { iconButton } from '../../app/navigation';
import { formatDay } from '../../lib/dateLabels';
import { dayKey } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { SelectField } from '../../ui/controls';
import { ConfirmDialog } from '../../ui/Sheet';
import { CheckRow } from '../transactions/formParts';
import { RecordFields } from '../transactions/RecordFields';
import { useConfirmPotEntry, useGap } from './api';
import { circleErrorKey } from './errors';
import { useCt, type CT } from './i18n';
import { entryTitle, labelOf } from './model';

/** An archived circle: read-only, said once at the top. */
export function ArchivedBanner({ t }: { t: CT }) {
  return (
    <p role="status" className="mb-4 flex items-start gap-2 rounded-xl bg-surface px-4 py-3 text-[14px] text-ink-muted">
      <Archive size={18} className="mt-0.5 shrink-0" aria-hidden="true" />
      {t('circle.archivedBanner')}
    </p>
  );
}

/** A route id that cannot exist (or a 404): "not found" at once, never an endless spinner. */
export function NotFoundScreen({ title }: { title: string }) {
  return (
    <>
      <ScreenHeader title={title} back />
      <ErrorState messageKey="error.not_found" />
    </>
  );
}

/** "What the other households see" — shown where a circle is created and where someone is invited. */
export function PrivacyNote({ t, children }: { t: CT; children?: ReactNode }) {
  return (
    <section aria-label={t('circle.privacy.title')} className="flex gap-3 rounded-2xl bg-accent-soft px-4 py-3 text-[14px] text-ink">
      <EyeOff size={20} className="mt-0.5 shrink-0 text-accent" aria-hidden="true" />
      <div className="flex flex-col gap-1">
        <p className="font-medium">{t('circle.privacy.title')}</p>
        {children ?? (
          <>
            <p>{t('circle.privacy.body')}</p>
            <p className="text-ink-muted">{t('circle.privacy.members')}</p>
          </>
        )}
      </div>
    </section>
  );
}

// ── Entries ────────────────────────────────────────────────────────────────

export function StatusBadge({ t, status }: { t: CT; status: PotEntry['confirmStatus'] }) {
  if (status === 'none') return null;
  if (status === 'pending')
    return (
      <span className="inline-flex items-center gap-1 rounded-full bg-surface-muted px-2 py-0.5 text-[12px] font-medium text-ink-muted">
        <Clock size={12} aria-hidden="true" />
        {t('entry.status.pending')}
      </span>
    );
  if (status === 'rejected')
    return (
      <span className="inline-flex items-center gap-1 rounded-full bg-danger/10 px-2 py-0.5 text-[12px] font-medium text-danger">
        <CircleX size={12} aria-hidden="true" />
        {t('entry.status.rejected')}
      </span>
    );
  return <span className="inline-flex rounded-full bg-accent-soft px-2 py-0.5 text-[12px] font-medium text-accent">{t('entry.status.confirmed')}</span>;
}

/** One entry of a pot: who, what, when, its status; edit for its author, decide for its receiver. */
export function EntryItem({
  circle,
  circleId,
  potId,
  entry,
  readOnly,
  timezone,
}: {
  circle: Circle;
  circleId: number;
  potId: number;
  entry: PotEntry;
  /** A closed pot or an archived circle: no editing (deciding a pending transfer stays possible). */
  readOnly: boolean;
  timezone: string;
}) {
  const { t } = useCt();
  const title = entryTitle(t, circle, entry);
  const today = dayKey(new Date(), timezone);
  const rejected = entry.confirmStatus === 'rejected';
  const editable = entry.canEdit && !readOnly;
  return (
    <li className="flex flex-col gap-2 px-4 py-3 [&+&]:border-t [&+&]:border-line" data-status={entry.confirmStatus}>
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <p className={`truncate font-medium ${rejected ? 'text-ink-muted line-through decoration-1' : ''}`}>{title}</p>
          <p className="truncate text-[13px] text-ink-muted">
            {[formatDay(t, entry.occurredOn, today), t('entry.by', { name: entry.createdByName })].join(' · ')}
          </p>
          {entry.note ? <p className="truncate text-[13px] text-ink-muted italic">{entry.note}</p> : null}
        </div>
        <span className={`shrink-0 font-semibold tabular whitespace-nowrap ${rejected ? 'text-ink-muted line-through decoration-1' : ''}`}>{formatMoney(entry.amountMinor, entry.currency)}</span>
        {editable ? (
          <Link to={`/circles/${circleId}/pots/${potId}/entries/${entry.id}`} className={`-mr-2 -mt-2 ${iconButton}`} aria-label={t('entry.edit', { title })}>
            <Pencil size={18} aria-hidden="true" />
          </Link>
        ) : null}
      </div>
      {entry.confirmStatus !== 'none' ? (
        <div>
          <StatusBadge t={t} status={entry.confirmStatus} />
        </div>
      ) : null}
      {rejected && entry.canEdit ? <p className="text-[13px] text-danger">{t('entry.rejectedMine', { to: labelOf(circle, entry.toHouseholdId, t) })}</p> : null}
      {entry.confirmStatus === 'pending' && !entry.canConfirm && entry.canEdit ? (
        <p className="text-[13px] text-ink-muted">{t('entry.pendingOther', { to: labelOf(circle, entry.toHouseholdId, t) })}</p>
      ) : null}
      {entry.canConfirm ? (
        <EntryConfirm circleId={circleId} potId={potId} entry={entry} title={title} fromLabel={labelOf(circle, entry.fromHouseholdId, t)} toLabel={labelOf(circle, entry.toHouseholdId, t)} />
      ) : null}
    </li>
  );
}

/**
 * The account of household `hid` a gap payment is recorded from (paying) or into (receiving), as a
 * transfer through the household's gap account (contract: GapRecord): its active accounts in the
 * gap's currency but this gap's own gap accounts (`ledgerAccounts`; the server refuses any gap
 * account). Picks the first once the list arrives; the user's own choice is kept after that.
 */
export function GapAccountField({
  circleId,
  gapId,
  hid,
  currency,
  incoming,
  value,
  onChange,
  error,
}: {
  circleId: number;
  gapId: number;
  hid: number;
  currency: string;
  incoming: boolean;
  value: number | null;
  onChange: (next: number | null) => void;
  error?: string | null;
}) {
  const { t } = useT();
  const accounts = useAccounts(hid);
  // The gap screen has it already; Home asks once "also record" is ticked.
  const gap = useGap(circleId, gapId);
  const ready = accounts.isSuccess && gap.isSuccess;
  const exclude = new Set((gap.data?.ledgerAccounts ?? []).map((a) => a.accountId));
  const pickable = (accounts.data ?? []).filter((a) => !a.archived && a.currency === currency && !exclude.has(a.id));

  useEffect(() => {
    if (!ready) return;
    const next = value !== null && pickable.some((a) => a.id === value) ? value : (pickable[0]?.id ?? null);
    if (next !== value) onChange(next);
    // Only when the lists, the household or the currency change.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ready, accounts.data, gap.data, hid, currency]);

  if (!ready) return <p className="px-1 text-[13px] text-ink-muted">{t('common.loading')}</p>;
  if (pickable.length === 0) return <p className="px-1 text-[13px] text-danger">{t('record.noAccounts', { currency })}</p>;
  return (
    <div className="flex flex-col gap-3">
      <SelectField
        label={incoming ? t('record.accountIn') : t('record.account')}
        value={value ?? ''}
        onChange={(e) => onChange(e.target.value ? Number(e.target.value) : null)}
      >
        <option value="">{t('record.pick')}</option>
        {pickable.map((a) => (
          <option key={a.id} value={a.id}>
            {`${a.name} · ${formatMoney(a.balanceMinor, a.currency)}`}
          </option>
        ))}
      </SelectField>
      {error ? (
        <p role="alert" className="px-1 text-[13px] text-danger">
          {error}
        </p>
      ) : null}
    </div>
  );
}

/**
 * Tasdiqlash / Rad etish for a transfer to one of my households, with the optional "also record it
 * in my household": a pot's as an income (that household's account and category), a gap payment's
 * as a transfer from the household's gap account to an account it picks. Rejecting asks first.
 */
export function EntryConfirm({
  circleId,
  potId,
  entry,
  title: entryName,
  fromLabel,
  toLabel,
  gap,
  onDecidedElsewhere,
}: {
  circleId: number;
  potId: number;
  /** The transfer as shown (a gap's payment row carries just these). */
  entry: Pick<PotEntry, 'id' | 'updatedAt' | 'amountMinor' | 'currency' | 'toHouseholdId'>;
  /** What the entry is called on screen ("Akamlar → Biz"), for the buttons' names. */
  title: string;
  fromLabel: string;
  toLabel: string;
  /**
   * A gap's payment (`potId` is the gap's): the pot received is not an income, so "also record"
   * is a transfer out of the household's gap account (`gapRecord`, contract: confirmPotEntry).
   */
  gap?: boolean;
  /** A parent that outlives this item (Home) explains a 409 itself. */
  onDecidedElsewhere?: () => void;
}) {
  const { t } = useCt();
  const { haptic } = useShell();
  const confirm = useConfirmPotEntry(circleId, potId);
  const [asking, setAsking] = useState(false);
  const [record, setRecord] = useState(false);
  const [pick, setPick] = useState<{ accountId: number | null; categoryId: number | null }>({ accountId: null, categoryId: null });
  const [gapPick, setGapPick] = useState<number | null>(null);
  const [missing, setMissing] = useState(false);
  const title = `${entryName}, ${formatMoney(entry.amountMinor, entry.currency)}`;
  const receiver = toLabel;

  // One request however fast the taps: `isPending` only updates after a render.
  const busy = useRef(false);
  const decide = (accept: boolean) => {
    if (busy.current) return;
    let body: PotRecord | undefined;
    let gapBody: GapRecord | undefined;
    if (accept && record) {
      if (gap ? gapPick === null : pick.accountId === null || pick.categoryId === null) {
        setMissing(true);
        haptic('error');
        return;
      }
      if (gap) gapBody = { accountId: gapPick! };
      else body = { accountId: pick.accountId!, categoryId: pick.categoryId! };
    }
    busy.current = true;
    // Released only on failure: once decided, the item goes away with the refetch.
    void confirm.mutateAsync({ id: entry.id, accept, updatedAt: entry.updatedAt, record: body, gapRecord: gapBody }).then(
      () => {
        haptic(accept ? 'success' : 'warning');
        setAsking(false);
      },
      (error: unknown) => {
        busy.current = false;
        haptic('error');
        if (circleErrorKey(error, 'confirm') === 'entry.err.changed') {
          setAsking(false);
          onDecidedElsewhere?.();
        }
      },
    );
  };
  const key = confirm.error ? circleErrorKey(confirm.error, 'confirm') : null;
  const failure = key && !(key === 'entry.err.changed' && onDecidedElsewhere) ? t(key) : null;

  return (
    <div className="flex flex-col gap-2">
      {gap ? (
        <CheckRow checked={record} onChange={setRecord} label={t('gap.record.receive')} hint={t('gap.record.receiveHint')} />
      ) : (
        <CheckRow checked={record} onChange={setRecord} label={t('entry.confirm.record')} hint={t('entry.confirm.recordHint', { label: receiver })} />
      )}
      {record && gap && entry.toHouseholdId !== null ? (
        <GapAccountField
          circleId={circleId}
          gapId={potId}
          hid={entry.toHouseholdId}
          currency={entry.currency}
          incoming
          value={gapPick}
          onChange={(next) => {
            setGapPick(next);
            setMissing(false);
          }}
          error={missing ? t('gap.err.recordAccount') : null}
        />
      ) : null}
      {record && !gap && entry.toHouseholdId !== null ? (
        <RecordFields
          hid={entry.toHouseholdId}
          currency={entry.currency}
          kind="income"
          preferred={['other_income']}
          value={pick}
          onChange={(next) => {
            setPick(next);
            setMissing(false);
          }}
          error={missing ? t('entry.err.record') : null}
        />
      ) : null}
      <div className="flex gap-2">
        <Button className="flex-1" loading={confirm.isPending && confirm.variables?.accept === true} disabled={confirm.isPending} onClick={() => decide(true)} aria-label={t('confirm.acceptLabel', { title })}>
          {t('confirm.accept')}
        </Button>
        <Button variant="danger" className="flex-1" disabled={confirm.isPending} onClick={() => setAsking(true)} aria-label={t('confirm.rejectLabel', { title })}>
          {t('confirm.reject')}
        </Button>
      </div>
      {failure && !asking ? (
        <p role="alert" className="text-[13px] text-danger">
          {failure}
        </p>
      ) : null}
      <ConfirmDialog
        open={asking}
        title={t('entry.reject.title')}
        body={t('entry.reject.body', { from: fromLabel })}
        confirmLabel={t('confirm.reject')}
        loading={confirm.isPending}
        error={asking ? failure : null}
        onCancel={() => setAsking(false)}
        onConfirm={() => decide(false)}
      />
    </div>
  );
}
