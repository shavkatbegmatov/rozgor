/**
 * "Nazorat nuqtalari": the account's durable checkpoints — a balance the bank stated at a moment,
 * kept on the server. Each one judges its interval (from the previous checkpoint up to its instant):
 * the rows there must take the previous stated balance to this one. A checkpoint that adds up can be
 * marked as reconciled; from then on any change in its interval shows (the rows' marks, "Buzilgan"),
 * and the details name the rows. Every write goes to the server at once — the draft is not involved.
 */
import { useState, type ReactNode } from 'react';
// PencilLine, not Pencil: other screens share Pencil's chunk, and the workbench's route would then
// preload it from the initial bundle's dependency map.
import { CircleAlert, Flag, Info, PencilLine, Plus, Trash2 } from 'lucide-react';
import type { Account, AccountCheckpoint, AccountCheckpointCreate, AccountCheckpointUpdate } from '../../../api/types';
import { ApiError } from '../../../api/errors';
import { minorToInput, minorToNumber, parseAmount } from '../../../lib/amount';
import { errorKey, isRetryConflict } from '../../../lib/errorMessage';
import { formatMoney } from '../../../lib/money';
import { useCheckpointActions, useCheckpointDetail, useCheckpointList } from '../data/useCheckpoints';
import type { ExpertT } from '../i18n';
import { culprits, DETAIL_LIST_MAX, needsDetail, type CulpritsView } from '../model/checkpointCard';
import { checkpointAt, checkpointDayTime } from '../model/marks';
import { CheckpointBadge } from '../table/cells';
import type { FormatContext } from '../table/format';
import { checkpointWhen, signedMoney, whenText } from '../table/markText';
import { Dialog } from '../ui/Dialog';
import { Btn, IconButton, inputClass, labelClass } from '../ui/primitives';
import type { ToastTone } from '../ui/useToast';
import { cx } from '../ui/cx';

/** The contract's limits (reconcileAccountCheckpoint, createAccountCheckpoint): the refusal's `details.max` says it too. */
const RECONCILE_LIMIT = 20_000;
const CHECKPOINT_LIMIT = 500;
const MAX_NOTE = 200;
const thousands = (n: number) => n.toLocaleString('ru-RU');

/** What went wrong with a write, as the card shows it. */
type Problem = { kind: 'mismatch'; ledger: number; stated: number; diff: number } | { kind: 'retry'; run: () => void } | { kind: 'text'; text: string };

const detailNumber = (error: ApiError, key: string, fallback = 0) => (typeof error.details?.[key] === 'number' ? error.details[key] : fallback);

function problemOf(error: unknown, t: ExpertT, retry: () => void): Problem {
  if (error instanceof ApiError) {
    if (error.code === 'balance_mismatch') return { kind: 'mismatch', ledger: detailNumber(error, 'ledgerDeltaMinor'), stated: detailNumber(error, 'statedDeltaMinor'), diff: detailNumber(error, 'diffMinor') };
    if (error.code === 'limit_reached' && error.details?.limit === 'reconcile_transactions') return { kind: 'text', text: t('expert.cp.tooMany', { max: thousands(detailNumber(error, 'max', RECONCILE_LIMIT)) }) };
    if (error.code === 'limit_reached' && error.details?.limit === 'account_checkpoints') return { kind: 'text', text: t('expert.cp.limit', { max: detailNumber(error, 'max', CHECKPOINT_LIMIT) }) };
    if (error.code === 'checkpoint_exists') return { kind: 'text', text: t('expert.cp.exists') };
    if (error.code === 'archived') return { kind: 'text', text: t('expert.cp.archived') };
    if (error.code === 'validation_failed' && (error.details?.fields as Record<string, string> | undefined)?.at === 'out_of_range') return { kind: 'text', text: t('expert.cp.atRange') };
  }
  if (isRetryConflict(error)) return { kind: 'retry', run: retry };
  return { kind: 'text', text: t('expert.cp.failed', { reason: t(errorKey(error)) }) };
}

export interface CheckpointsSectionProps {
  t: ExpertT;
  fmt: FormatContext;
  today: string;
  hid: number;
  account: Account;
  /** The day a new checkpoint starts with (the period's last day, never after today). */
  defaultDay: string;
  /** The checkpoint shown in detail (also picked from the grid's line). */
  picked: number | null;
  onPick: (id: number | null) => void;
  /** The row of this transaction is loaded (in the period). */
  loaded: (transactionId: number) => boolean;
  /** Pins the grid to these transactions (the loaded ones). */
  onShowRows: (label: string, transactionIds: readonly number[]) => void;
  /** Opens the checkpoint's interval as the period. */
  onGoto: (from: string | null, at: string) => void;
  onNotice: (text: string, tone: ToastTone) => void;
}

export function CheckpointsSection(p: CheckpointsSectionProps) {
  const { t, fmt, today, account } = p;
  const list = useCheckpointList(p.hid, account.id);
  const actions = useCheckpointActions(p.hid, account.id);
  const [form, setForm] = useState<{ edit: AccountCheckpoint | null } | null>(null);
  const [deleting, setDeleting] = useState<AccountCheckpoint | null>(null);
  const items = list.data ?? [];
  // Newest first: the latest checkpoint is the one being worked on.
  const shown = [...items].reverse();
  const picked = items.find((c) => c.id === p.picked) ?? null;
  const money = (v: number) => formatMoney(v, account.currency);

  let body: ReactNode;
  if (list.isPending) {
    body = (
      <p className="text-[0.8125rem] text-ink-muted" role="status">
        {t('expert.cp.loading')}
      </p>
    );
  } else if (list.isError && !list.data) {
    body = (
      <div role="alert" className="space-y-2 text-[0.8125rem]">
        <p className="flex gap-2 text-danger">
          <CircleAlert className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          {t('expert.cp.error')}
        </p>
        <Btn size="sm" onClick={() => void list.refetch()}>
          {t('common.retry')}
        </Btn>
      </div>
    );
  } else if (items.length === 0) {
    body = <p className="text-[0.8125rem] text-ink-muted">{t('expert.cp.empty')}</p>;
  } else {
    body = (
      <ol className="space-y-1" aria-label={t('expert.cp.title')}>
        {shown.map((c) => {
          const when = checkpointWhen(c.at, fmt, today);
          const status = t(`expert.cp.status.${c.status}`);
          const active = c.id === p.picked;
          return (
            <li key={c.id}>
              {/* Named by what it shows (date, balance, status): the list itself is labelled. */}
              <button
                type="button"
                aria-pressed={active}
                onClick={() => p.onPick(active ? null : c.id)}
                className={cx(
                  'flex w-full items-center gap-2 rounded-lg border px-2.5 py-1.5 text-left text-[0.8125rem] transition-colors',
                  active ? 'border-accent bg-selected' : 'border-line bg-surface hover:bg-hover',
                )}
              >
                <Flag className="size-3.5 shrink-0 text-accent" aria-hidden="true" />
                <span className="min-w-0 flex-1 truncate tabular" title={when}>
                  {when}
                </span>
                <span className="shrink-0 font-medium tabular">{money(c.balanceMinor)}</span>
                <CheckpointBadge status={c.status} label={status} />
              </button>
            </li>
          );
        })}
      </ol>
    );
  }

  return (
    <section className="space-y-3 border-b border-line p-4" aria-labelledby="cp-title">
      <div className="flex items-center justify-between gap-2">
        <h4 id="cp-title" className="text-sm font-semibold">
          {t('expert.cp.title')}
        </h4>
        <Btn size="sm" icon={<Plus className="size-3.5" aria-hidden="true" />} disabled={account.archived} onClick={() => setForm({ edit: null })}>
          {t('expert.cp.add')}
        </Btn>
      </div>
      <p className="text-[0.8125rem] text-ink-muted">{account.archived ? t('expert.cp.archived') : t('expert.cp.hint')}</p>
      {body}
      {picked ? (
        <CheckpointCard
          key={picked.id}
          {...p}
          checkpoint={picked}
          previous={items[items.indexOf(picked) - 1] ?? null}
          actions={actions}
          onEdit={() => setForm({ edit: picked })}
          onDelete={() => setDeleting(picked)}
        />
      ) : null}
      <Guide t={t} />
      {form ? (
        <CheckpointForm
          t={t}
          fmt={fmt}
          account={account}
          edit={form.edit}
          defaultDay={p.defaultDay}
          onClose={() => setForm(null)}
          onSubmit={async (body) => {
            const before = form.edit;
            const saved = before ? await actions.update(before.id, changedOnly(before, body)) : await actions.create(body);
            setForm(null);
            p.onPick(saved.id);
            if (before?.reconciledAt && saved.reconciledAt === null) p.onNotice(t('expert.cp.withdrawn'), 'info');
            else p.onNotice(t(before ? 'expert.cp.updated' : 'expert.cp.created'), 'success');
          }}
        />
      ) : null}
      <Dialog
        open={deleting !== null}
        title={t('expert.cp.deleteTitle')}
        onClose={() => setDeleting(null)}
        closeLabel={t('expert.dismiss')}
        footer={
          <>
            <Btn onClick={() => setDeleting(null)}>{t('common.cancel')}</Btn>
            <Btn
              variant="danger"
              data-autofocus
              onClick={() => {
                const target = deleting;
                setDeleting(null);
                if (!target) return;
                actions.remove(target.id).then(
                  () => {
                    if (p.picked === target.id) p.onPick(null);
                    p.onNotice(t('expert.cp.deleted'), 'success');
                  },
                  (error: unknown) => p.onNotice(t('expert.cp.failed', { reason: t(errorKey(error)) }), 'error'),
                );
              }}
            >
              {t('expert.cp.delete')}
            </Btn>
          </>
        }
      >
        {deleting ? <p className="text-sm">{t('expert.cp.deleteBody', { date: checkpointWhen(deleting.at, fmt, today) })}</p> : null}
      </Dialog>
    </section>
  );
}

// ── One checkpoint in detail ────────────────────────────────────────────────

function CheckpointCard({
  t,
  fmt,
  today,
  hid,
  account,
  checkpoint: c,
  previous,
  actions,
  loaded,
  onShowRows,
  onGoto,
  onNotice,
  onEdit,
  onDelete,
}: CheckpointsSectionProps & {
  checkpoint: AccountCheckpoint;
  previous: AccountCheckpoint | null;
  actions: ReturnType<typeof useCheckpointActions>;
  onEdit: () => void;
  onDelete: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<Problem | null>(null);
  const iv = c.interval;
  // The detail names the rows; it is read when there are any to name.
  const named = needsDetail(c);
  const detail = useCheckpointDetail(hid, account.id, c.id, named);
  const money = (v: number) => formatMoney(v, account.currency);
  const signed = (v: number) => signedMoney(v, account.currency);
  const when = checkpointWhen(c.at, fmt, today);
  // A finer checkpoint added inside a reconciled interval: its rows carry the old checkpoint's marks.
  // It adds up — one click moves the marks here. Guidance, not an alarm.
  const split = c.status === 'balanced' && iv.marks.moved > 0 && iv.marks.unmarked === 0;

  const run = (step: () => Promise<AccountCheckpoint>, done: (after: AccountCheckpoint) => string) => {
    const go = () => {
      setBusy(true);
      setProblem(null);
      step().then(
        (after) => {
          setBusy(false);
          onNotice(done(after), 'success');
        },
        (error: unknown) => {
          setBusy(false);
          setProblem(problemOf(error, t, go));
        },
      );
    };
    go();
  };
  const reconcile = () => run(() => actions.reconcile(c.id), (after) => t('expert.cp.reconciled', { count: after.interval.marks.ok }));
  const unreconcile = () => run(() => actions.unreconcile(c.id), () => t('expert.cp.unreconciled'));
  const canReconcile = c.status === 'balanced' || (c.status === 'broken' && iv.diffMinor === 0);

  return (
    <div className="space-y-3 rounded-xl border border-line bg-surface-muted p-3 text-[0.8125rem]">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <p className="font-semibold tabular">{when}</p>
          {c.note ? <p className="mt-0.5 break-words text-ink-muted">{c.note}</p> : null}
        </div>
        <CheckpointBadge status={c.status} label={t(`expert.cp.status.${c.status}`)} />
      </div>

      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5">
        <dt className="text-ink-muted">{t('expert.cp.stated')}</dt>
        <dd className="text-right font-medium tabular">{money(c.balanceMinor)}</dd>
        <dt className="text-ink-muted">{t('expert.cp.ledger')}</dt>
        <dd className="text-right font-medium tabular">{money(c.ledgerBalanceMinor)}</dd>
        {iv.diffMinor !== 0 ? (
          <>
            <dt className="text-ink-muted">{t('expert.cp.diff')}</dt>
            <dd className="text-right font-semibold text-danger tabular">{signed(iv.diffMinor)}</dd>
          </>
        ) : null}
      </dl>
      <p className="text-xs text-ink-muted tabular">
        {t('expert.range', { from: previous ? checkpointWhen(previous.at, fmt, today) : t('expert.cp.fromStart'), to: when })}
        <br />
        {t('expert.cp.interval', { count: iv.count, in: signed(iv.inMinor), out: signed(iv.outMinor), ledger: signed(iv.ledgerDeltaMinor), stated: signed(iv.statedDeltaMinor) })}
      </p>
      {c.diffMinor !== iv.diffMinor ? <p className="text-xs text-ink-muted tabular">{t('expert.cp.whole', { diff: signed(c.diffMinor) })}</p> : null}

      {split ? (
        <p className="flex gap-2 rounded-lg bg-accent-soft p-2.5 text-ink">
          <Info className="mt-0.5 size-4 shrink-0 text-accent" aria-hidden="true" />
          {t('expert.cp.split', { count: iv.marks.moved })}
        </p>
      ) : c.status === 'open' ? (
        <p className="text-ink-muted">{t('expert.cp.openHint')}</p>
      ) : c.status === 'broken' ? (
        <p className="text-danger">{t('expert.cp.brokenHint')}</p>
      ) : null}
      {c.reconciledAt && c.reconciledBy !== null ? (
        <p className="text-xs text-ink-muted">{t('expert.cp.reconciledBy', { name: fmt.member(c.reconciledBy)?.displayName ?? '…', date: whenText(c.reconciledAt, fmt, today) })}</p>
      ) : null}

      {named && detail.data ? (
        <Culprits t={t} fmt={fmt} today={today} account={account} view={culprits(c, detail.data)} split={split} loaded={loaded} when={when} onShowRows={onShowRows} />
      ) : null}

      {problem ? (
        <div role="alert" className="space-y-2 rounded-lg border border-danger/30 bg-danger-soft p-2.5 text-danger">
          <p>
            {problem.kind === 'mismatch'
              ? t('expert.cp.mismatch', { ledger: signed(problem.ledger), stated: signed(problem.stated), diff: signed(problem.diff) })
              : problem.kind === 'retry'
                ? t('expert.cp.retry')
                : problem.text}
          </p>
          {problem.kind === 'retry' ? (
            <Btn size="sm" onClick={problem.run}>
              {t('common.retry')}
            </Btn>
          ) : null}
        </div>
      ) : null}

      <div className="flex flex-wrap gap-2">
        {canReconcile ? (
          <Btn size="sm" variant="primary" disabled={busy} onClick={reconcile}>
            {t(c.status === 'broken' ? 'expert.cp.rereconcile' : 'expert.cp.reconcile')}
          </Btn>
        ) : null}
        {c.reconciledAt ? (
          <Btn size="sm" disabled={busy} onClick={unreconcile}>
            {t('expert.cp.unreconcile')}
          </Btn>
        ) : null}
        {/* The name is the visible label, said outright: some tools take a `title` for the name. The
            explanation is the description (tooltip). */}
        <Btn size="sm" aria-label={t('expert.cp.goto')} title={t('expert.cp.gotoHint')} onClick={() => onGoto(previous?.at ?? null, c.at)}>
          {t('expert.cp.goto')}
        </Btn>
        <span className="ml-auto flex gap-1">
          <IconButton label={t('expert.cp.edit')} className="size-7" onClick={onEdit} disabled={busy}>
            <PencilLine className="size-3.5" aria-hidden="true" />
          </IconButton>
          <IconButton label={t('expert.cp.delete')} tone="danger" className="size-7" onClick={onDelete} disabled={busy}>
            <Trash2 className="size-3.5" aria-hidden="true" />
          </IconButton>
        </span>
      </div>
    </div>
  );
}

/**
 * What changed in the interval since it was checked, and the rows no checkpoint has confirmed — a
 * short list (`culprits`); the grid shows them all. Rows the boundary moved past are only counted.
 */
function Culprits({
  t,
  fmt,
  today,
  account,
  view,
  split,
  loaded,
  when,
  onShowRows,
}: {
  t: ExpertT;
  fmt: FormatContext;
  today: string;
  account: Account;
  view: CulpritsView;
  /** The card already says the boundary moved (the split guidance): no second count. */
  split: boolean;
  loaded: (transactionId: number) => boolean;
  when: string;
  onShowRows: (label: string, transactionIds: readonly number[]) => void;
}) {
  const signed = (v: number) => signedMoney(v, account.currency);
  const { ids } = view;
  const away = ids.filter((id) => !loaded(id)).length;
  const label = t('expert.cp.pinned', { date: when });
  return (
    <div className="space-y-2">
      {view.listed.length > 0 ? (
        <div>
          <p className={labelClass}>{t('expert.cp.changes')}</p>
          <ul className="space-y-1.5">
            {view.listed.map((ch, i) => {
              const confirmed = `${signed(ch.confirmedAmountMinor)}, ${whenText(ch.confirmedOccurredAt, fmt, today)}`;
              // An equal time is not repeated: "hozir" then names only the amount.
              const sameTime = ch.currentOccurredAt !== null && Date.parse(ch.currentOccurredAt) === Date.parse(ch.confirmedOccurredAt);
              const current =
                ch.currentAmountMinor === null ? null : sameTime ? signed(ch.currentAmountMinor) : `${signed(ch.currentAmountMinor)}, ${whenText(ch.currentOccurredAt!, fmt, today)}`;
              const text = (
                <>
                  <span className="font-medium">{t(`expert.cp.change.${ch.state}`)}</span>
                  {' · '}
                  {t('expert.cp.confirmed', { value: confirmed })}
                  {current !== null ? ` · ${t('expert.cp.current', { value: current })}` : null}
                </>
              );
              return (
                <li key={`${ch.transactionId ?? 'x'}-${i}`} className="tabular">
                  {ch.transactionId !== null && loaded(ch.transactionId) ? (
                    <button type="button" className="text-left text-link hover:underline" onClick={() => onShowRows(label, [ch.transactionId!])}>
                      {text}
                    </button>
                  ) : (
                    <span>{text}</span>
                  )}
                </li>
              );
            })}
          </ul>
          {view.more > 0 ? <p className="mt-1 text-ink-muted">{t('expert.cp.more', { count: view.more })}</p> : null}
        </div>
      ) : null}
      {view.boundary > 0 && !split ? <p className="text-ink-muted">{t('expert.cp.boundary', { count: view.boundary })}</p> : null}
      {view.changesTruncated ? <p className="text-xs text-ink-muted">{t('expert.cp.truncated', { max: DETAIL_LIST_MAX })}</p> : null}
      {view.unmarked !== null ? (
        <p>
          {t('expert.cp.unmarked', { count: view.unmarked })}
          {view.unmarkedTruncated ? ` · ${t('expert.cp.truncated', { max: DETAIL_LIST_MAX })}` : null}
        </p>
      ) : null}
      {ids.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2">
          {ids.length > away ? (
            <Btn size="sm" onClick={() => onShowRows(label, ids)}>
              {t('expert.cp.showRows')}
            </Btn>
          ) : null}
          {away > 0 ? <span className="text-xs text-ink-muted">{t('expert.cp.notLoaded', { count: away })}</span> : null}
        </div>
      ) : null}
    </div>
  );
}

// ── Add / edit ──────────────────────────────────────────────────────────────

function CheckpointForm({
  t,
  fmt,
  account,
  edit,
  defaultDay,
  onClose,
  onSubmit,
}: {
  t: ExpertT;
  fmt: FormatContext;
  account: Account;
  edit: AccountCheckpoint | null;
  defaultDay: string;
  onClose: () => void;
  /** The form's values (an edit sends only what changed). */
  onSubmit: (body: AccountCheckpointCreate) => Promise<void>;
}) {
  const start = edit ? checkpointDayTime(edit.at, fmt.timezone) : { day: defaultDay, time: null };
  const [day, setDay] = useState(start.day);
  const [time, setTime] = useState(start.time ?? '');
  const [balance, setBalance] = useState(edit ? minorToInput(edit.balanceMinor, account.currency) : '');
  const [note, setNote] = useState(edit?.note ?? '');
  const [error, setError] = useState<{ field: 'day' | 'time' | 'balance' | null; text: string } | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = () => {
    const at = checkpointAt(day, time, fmt.timezone);
    if (!at) return setError(time.trim() && checkpointAt(day, null, fmt.timezone) ? { field: 'time', text: t('expert.cp.badTime') } : { field: 'day', text: t('expert.cp.badDay') });
    // A balance can be negative (a card in overdraft).
    const parsed = parseAmount(balance, account.currency, { allowNegative: true });
    if (!parsed.ok) return setError({ field: 'balance', text: t('expert.cp.badBalance') });
    setBusy(true);
    setError(null);
    onSubmit({ at, balanceMinor: minorToNumber(parsed.minor), note: note.trim() }).catch((e: unknown) => {
      setBusy(false);
      const problem = problemOf(e, t, submit);
      setError({ field: e instanceof ApiError && (e.code === 'checkpoint_exists' || (e.details?.fields as Record<string, string> | undefined)?.at) ? 'day' : null, text: problem.kind === 'text' ? problem.text : t('expert.cp.retry') });
    });
  };

  const field = (id: string, label: string, input: ReactNode, hint?: string) => (
    <div>
      <label className={labelClass} htmlFor={id}>
        {label}
      </label>
      {input}
      {hint ? <p className="mt-1 text-xs text-ink-muted">{hint}</p> : null}
    </div>
  );
  const invalid = (f: 'day' | 'time' | 'balance') => (error?.field === f ? true : undefined);
  return (
    <Dialog
      open
      title={t(edit ? 'expert.cp.editTitle' : 'expert.cp.addTitle')}
      onClose={onClose}
      closeLabel={t('expert.dismiss')}
      backdropCloses={false}
      initialFocus={edit ? '#cp-balance' : '#cp-day'}
      footer={
        <>
          <Btn onClick={onClose}>{t('common.cancel')}</Btn>
          <Btn variant="primary" type="submit" form="cp-form" disabled={busy || !balance.trim() || !day}>
            {t('common.save')}
          </Btn>
        </>
      }
    >
      <form
        id="cp-form"
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <div className="grid grid-cols-2 gap-3">
          {field('cp-day', t('expert.cp.day'), <input id="cp-day" type="date" className={cx(inputClass, 'tabular', invalid('day') && 'border-danger')} value={day} aria-invalid={invalid('day')} onChange={(e) => setDay(e.target.value)} />)}
          {field('cp-time', t('expert.cp.time'), <input id="cp-time" type="time" className={cx(inputClass, 'tabular', invalid('time') && 'border-danger')} value={time} aria-invalid={invalid('time')} onChange={(e) => setTime(e.target.value)} />)}
        </div>
        <p className="-mt-1 text-xs text-ink-muted">{t('expert.cp.timeHint')}</p>
        {field(
          'cp-balance',
          `${t('expert.cp.balance')}, ${account.currency}`,
          <input
            id="cp-balance"
            className={cx(inputClass, 'text-right tabular', invalid('balance') && 'border-danger')}
            inputMode="decimal"
            autoComplete="off"
            value={balance}
            aria-invalid={invalid('balance')}
            onChange={(e) => setBalance(e.target.value)}
          />,
        )}
        {field('cp-note', t('expert.cp.note'), <input id="cp-note" className={inputClass} maxLength={MAX_NOTE} value={note} onChange={(e) => setNote(e.target.value)} />)}
        {error ? (
          <p role="alert" className="text-[0.8125rem] text-danger">
            {error.text}
          </p>
        ) : null}
      </form>
    </Dialog>
  );
}

/** An edit sends only what changed: an unchanged instant and balance keep the reconciliation. */
function changedOnly(before: AccountCheckpoint, body: AccountCheckpointCreate): AccountCheckpointUpdate {
  const out: AccountCheckpointUpdate = {};
  if (Date.parse(body.at) !== Date.parse(before.at)) out.at = body.at;
  if (body.balanceMinor !== before.balanceMinor) out.balanceMinor = body.balanceMinor;
  if (body.note !== undefined && body.note !== before.note) out.note = body.note;
  // Nothing changed: the note as it is (an empty PATCH is refused).
  return Object.keys(out).length > 0 ? out : { note: before.note };
}

/** A short plain-language path for entering a past period. */
function Guide({ t }: { t: ExpertT }) {
  return (
    <details className="rounded-lg border border-line bg-surface p-2.5 text-[0.8125rem]">
      <summary className="cursor-pointer font-medium">{t('expert.cp.guide')}</summary>
      <ol className="mt-2 list-decimal space-y-1 pl-5 text-ink-muted">
        {(['1', '2', '3', '4'] as const).map((n) => (
          <li key={n}>{t(`expert.cp.guide.${n}`)}</li>
        ))}
      </ol>
    </details>
  );
}
