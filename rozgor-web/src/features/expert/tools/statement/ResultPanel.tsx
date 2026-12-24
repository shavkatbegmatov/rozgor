/**
 * The review's outcome, beside the lists: what goes into the draft (each button one command, one
 * undo — «Saqlash» writes it), and what is written at once: the opening balance moved to the
 * statement's start (OpeningMove.tsx) and the durable checkpoints the statement's balances allow
 * (through the same create the reconciliation panel uses; never over an existing one).
 */
import { useMemo, useState } from 'react';
import { Send } from 'lucide-react';
import { ApiError } from '../../../../api/errors';
import { uuid } from '../../../../lib/uuid';
import { useCheckpointActions, useCheckpointList } from '../../data/useCheckpoints';
import { confirmNoticeText, newRowRequests } from '../../model/confirmations';
import { buildAddRows, topUndoId, type Proposal } from '../../model/draft';
import { newKey } from '../../model/types';
import { Btn, Checkbox } from '../../ui/primitives';
import { cx } from '../../ui/cx';
import { toggled, type StatementDoc } from './doc';
import { OpeningMove } from './OpeningMove';
import { Note, Section } from './parts';
import { buildStatementEdits, type EditSkip, type NewRowPlan } from './plan';
import { clipNote, monthStartsByDefault, proposeCheckpoints, type CheckpointProposal } from './checkpoints';
import type { Review } from './review';
import type { ParsedStatement } from './rows';
import { money, momentText, type LogEntry, type StatementHost } from './view';

/** Commands kept in the log (older ones drop off). */
const LOG_MAX = 6;
/** The panel is narrow and these labels are sentences: they wrap instead of running out of the button. */
const WIDE = 'w-full h-auto! min-h-8 py-1 whitespace-normal!';

function skippedText(t: StatementHost['t'], skipped: Partial<Record<EditSkip, number>>): string | null {
  const parts = (Object.entries(skipped) as [EditSkip, number][]).filter(([, n]) => n > 0).map(([reason, n]) => t(`expert.stmt.skip.${reason}`, { count: n }));
  return parts.length > 0 ? t('expert.stmt.result.skipped', { reasons: parts.join(', ') }) : null;
}

export function ResultPanel({
  host,
  doc,
  parsed,
  rv,
  plans,
  log,
  onLog,
  onPatch,
}: {
  host: StatementHost;
  doc: StatementDoc;
  parsed: ParsedStatement;
  rv: Review;
  plans: readonly NewRowPlan[];
  log: readonly LogEntry[];
  onLog: (update: (log: readonly LogEntry[]) => LogEntry[]) => void;
  onPatch: (p: Partial<StatementDoc>) => void;
}) {
  return (
    <>
      <OpeningMove key={doc.accountId} host={host} doc={doc} rv={rv} />
      <DraftActions host={host} doc={doc} rv={rv} plans={plans} log={log} onLog={onLog} onPatch={onPatch} />
      <CheckpointActions host={host} doc={doc} parsed={parsed} rv={rv} onPatch={onPatch} />
    </>
  );
}

// ── Into the draft ──────────────────────────────────────────────────────────

/** A sentence in a button's place when there is nothing to do (the same height: nothing jumps). */
function Calm({ children }: { children: string }) {
  return <p className="flex min-h-8 items-center rounded-lg bg-surface-muted/60 px-2.5 text-[0.8125rem] text-ink-muted">{children}</p>;
}

function DraftActions({
  host,
  doc,
  rv,
  plans,
  log,
  onLog,
  onPatch,
}: {
  host: StatementHost;
  doc: StatementDoc;
  rv: Review;
  plans: readonly NewRowPlan[];
  log: readonly LogEntry[];
  onLog: (update: (log: readonly LogEntry[]) => LogEntry[]) => void;
  onPatch: (p: Partial<StatementDoc>) => void;
}) {
  const { t, lookups } = host;
  // While the period's rows load, the comparison is not ready: nothing may be added or changed by it.
  const busy = host.locked || host.loading;
  const ready = host.loading ? [] : plans.filter((p) => !doc.skipped.has(p.source));
  const missing = ready.filter((p) => p.from === null).length;
  const after = host.draftOps + ready.length;
  const top = topUndoId(host.draft);
  // Each transfer into another member's account asks them on Telegram once saved: a hundred card
  // moves would be a hundred requests, so that is said before the rows go into the draft.
  const asks = confirmNoticeText(t, newRowRequests(ready.map((p) => p.values), { myMemberId: host.myMemberId, account: lookups.account, member: lookups.member }));

  const record = (entry: Omit<LogEntry, 'seq' | 'undone'>) =>
    onLog((list) => [{ ...entry, seq: (list[0]?.seq ?? 0) + 1, undone: false }, ...list].slice(0, LOG_MAX));

  /** Applies one command and logs it (`none`: the sentence when nothing would change); its undo id. */
  const apply = (proposal: Proposal | null, done: string, none: string, skipped: string | null, extra?: { land?: string[]; restore?: LogEntry['restore'] }): number | null => {
    if (!proposal) {
      record({ text: none, skipped, undo: null });
      return null;
    }
    const id = host.onApply(proposal);
    if (id === null) {
      record({ text: t('expert.stmt.result.locked'), skipped: null, undo: null });
      return null;
    }
    if (extra?.land) host.onLand(extra.land);
    record({ text: done, skipped, undo: id, ...(extra?.restore ? { restore: extra.restore } : {}) });
    return id;
  };

  const addRows = () => {
    const rows = ready.map((p) => ({ values: p.values, clientId: uuid() }));
    const built = buildAddRows(host.draft, rows, 'paste');
    apply(built.proposal, t('expert.stmt.log.added', { count: rows.length }), t('expert.stmt.result.noneToAdd'), null, { land: rows.map((r) => newKey(r.clientId)) });
  };

  const alignTimes = () => {
    const built = buildStatementEdits(host.draft, rv.timeEdits, host.rulesCtx);
    apply(built.proposal, t('expert.stmt.log.time', { count: built.applied }), t('expert.stmt.log.timeNone'), skippedText(t, built.skipped));
  };

  const alignAmounts = () => {
    const built = buildStatementEdits(host.draft, rv.amountEdits, host.rulesCtx);
    // An edited pair becomes a match: its decision goes with it (and comes back with the undo), so a
    // stale "accept" never resurfaces on a pair the user has not looked at again.
    const edited = new Set(built.keys);
    const gone = new Map([...doc.decisions].filter(([k]) => edited.has(k.slice(k.indexOf('|') + 1))));
    const restore = gone.size > 0 ? { decisions: gone } : undefined;
    const id = apply(built.proposal, t('expert.stmt.log.amounts', { count: built.applied }), t('expert.stmt.log.amountsNone'), skippedText(t, built.skipped), { restore });
    if (id !== null && restore) onPatch({ decisions: new Map([...doc.decisions].filter(([k]) => !gone.has(k))) });
  };

  const undo = (entry: LogEntry) => {
    if (entry.undo === null || !host.onUndo(entry.undo)) return;
    onLog((list) => list.map((e) => (e.seq === entry.seq ? { ...e, undone: true } : e)));
    // Only what the command took away comes back: a pair decided since keeps its decision.
    if (entry.restore) onPatch({ decisions: new Map([...doc.decisions, ...entry.restore.decisions]) });
  };

  return (
    <Section title={t('expert.stmt.result.title')}>
      {host.locked ? <Note tone="warning">{t('expert.stmt.result.locked')}</Note> : null}

      <div className="space-y-1.5">
        {host.loading ? null : plans.length === 0 ? (
          <Calm>{t('expert.stmt.result.noneToAdd')}</Calm>
        ) : ready.length === 0 ? (
          <Calm>{t('expert.stmt.result.noneChosen')}</Calm>
        ) : (
          <Btn variant="primary" className={WIDE} disabled={busy || missing > 0} onClick={addRows}>
            {t('expert.stmt.result.add', { count: ready.length })}
          </Btn>
        )}
        {missing > 0 ? <Note tone="warning">{t('expert.stmt.result.missingCategory', { count: missing })}</Note> : null}
        {asks ? (
          <p className="flex gap-2 rounded-lg border border-accent/30 bg-accent-soft px-2.5 py-2 text-[0.8125rem]">
            <Send className="mt-0.5 size-3.5 shrink-0 text-accent" aria-hidden="true" />
            <span>
              {asks}
              <span className="mt-0.5 block text-ink-muted">{t('expert.confirm.hint')}</span>
            </span>
          </p>
        ) : null}
        {ready.length > 0 ? (
          <Note tone={after > host.maxOps ? 'warning' : 'muted'}>
            {t('expert.stmt.result.ops', { now: host.draftOps, after, max: host.maxOps })}
            {after > host.maxOps ? ` ${t('expert.stmt.result.opsOver')}` : ''}
          </Note>
        ) : null}
      </div>

      {!host.loading && rv.timeEdits.length > 0 ? (
        <div className="space-y-1.5">
          <Btn className={WIDE} disabled={busy} onClick={alignTimes}>
            {t('expert.stmt.result.time', { count: rv.timeEdits.length })}
          </Btn>
          <Note>{t('expert.stmt.result.timeWhy')}</Note>
        </div>
      ) : null}

      {!host.loading && rv.amountEdits.length > 0 ? (
        <Btn className={WIDE} disabled={busy} onClick={alignAmounts}>
          {t('expert.stmt.result.amounts', { count: rv.amountEdits.length })}
        </Btn>
      ) : null}

      {/* Every command of this dialog session, newest first: each keeps its count and its skips;
          only the latest command of the draft can be taken back from here. */}
      <div role="status" aria-live="polite">
        <ul aria-label={t('expert.stmt.log.title')} className="space-y-1.5">
          {log.map((entry) => (
            <li
              key={entry.seq}
              className={cx('flex flex-wrap items-center gap-x-2 gap-y-1 rounded-lg bg-surface-muted/60 px-2.5 py-2 text-[0.8125rem]', entry.undone && 'text-ink-muted')}
            >
              <span className={cx('min-w-0 flex-1', entry.undone && 'line-through')}>{entry.text}</span>
              {entry.undone ? <span className="text-xs">{t('expert.stmt.log.undone')}</span> : null}
              {!entry.undone && entry.undo !== null && entry.undo === top && !host.locked ? (
                <Btn size="sm" variant="ghost" onClick={() => undo(entry)}>
                  {t('expert.undo')}
                </Btn>
              ) : null}
              {entry.skipped ? <span className="w-full text-xs text-warning">{entry.skipped}</span> : null}
            </li>
          ))}
        </ul>
      </div>
      {host.draftOps > 0 ? <Note>{t('expert.stmt.result.save')}</Note> : null}
    </Section>
  );
}

// ── Checkpoints ─────────────────────────────────────────────────────────────

type WriteResult = 'done' | 'already' | 'limit' | 'failed';

/** An account holds at most this many checkpoints (the server says so with `limit_reached`). */
const MAX_CHECKPOINTS = 500;

function CheckpointActions({ host, doc, parsed, rv, onPatch }: { host: StatementHost; doc: StatementDoc; parsed: ParsedStatement; rv: Review; onPatch: (p: Partial<StatementDoc>) => void }) {
  const { t, timezone } = host;
  const account = host.lookups.account(doc.accountId);
  const usable = rv.chain.present && rv.chain.usable && rv.inPeriod.length > 0;
  const inside = useMemo(() => new Set(rv.inPeriod.map((r) => r.source)), [rv.inPeriod]);
  const breaks = rv.chain.breaks.filter((b) => inside.has(b.source)).length;
  const list = useCheckpointList(host.hid, doc.accountId);
  const actions = useCheckpointActions(host.hid, doc.accountId);
  const [now] = useState(() => host.rulesCtx.now());
  const monthStarts = doc.monthStarts ?? monthStartsByDefault(rv.inPeriod);
  const proposals = useMemo(
    () =>
      usable && list.data
        ? proposeCheckpoints({ rows: rv.inPeriod, live: rv.live, chain: rv.chain, timed: parsed.timed, monthStarts, timezone, now, existing: list.data })
        : [],
    [usable, list.data, rv.inPeriod, rv.live, rv.chain, parsed.timed, monthStarts, timezone, now],
  );
  const [off, setOff] = useState<ReadonlySet<string>>(new Set());
  const [phase, setPhase] = useState<'idle' | 'confirm' | 'writing' | 'done'>('idle');
  const [results, setResults] = useState<ReadonlyMap<string, WriteResult>>(new Map());
  // Written (or found there) is final; a refusal may be tried again.
  const settled = (p: CheckpointProposal) => p.status !== 'new' || results.get(p.at) === 'done' || results.get(p.at) === 'already';
  const pending = proposals.filter((p) => !settled(p));
  const chosen = pending.filter((p) => !off.has(p.at));

  const write = async () => {
    setPhase('writing');
    const note = clipNote(t('expert.stmt.cp.note', { file: doc.name || t('expert.tools.stmt.pasted') }));
    const out = new Map(results);
    let stop = false;
    for (const p of chosen) {
      if (stop) {
        out.set(p.at, 'failed');
        continue;
      }
      try {
        await actions.create({ at: p.at, balanceMinor: Number(p.balance), note });
        out.set(p.at, 'done');
      } catch (e) {
        const code = e instanceof ApiError ? e.code : null;
        if (code === 'checkpoint_exists') out.set(p.at, 'already');
        else if (code === 'limit_reached') {
          out.set(p.at, 'limit');
          stop = true;
        } else out.set(p.at, 'failed');
      }
      setResults(new Map(out));
    }
    setResults(out);
    setPhase('done');
  };

  if (!account) return null;
  const currency = account.currency;
  const done = [...results.values()].filter((r) => r === 'done' || r === 'already').length;
  const failed = [...results.values()].filter((r) => r === 'limit' || r === 'failed').length;

  return (
    <Section title={t('expert.stmt.cp.title')}>
      {!usable ? (
        <Note>{t('expert.stmt.cp.unavailable')}</Note>
      ) : (
        <>
          <Note>{t('expert.stmt.cp.intro')}</Note>
          {breaks > 0 ? <Note tone="warning">{t('expert.stmt.cp.breaks', { count: breaks })}</Note> : null}
          {rv.timeEdits.length > 0 ? <Note tone="warning">{t('expert.stmt.cp.timeFirst')}</Note> : null}
          <label className="flex items-center gap-2 text-[0.8125rem]">
            <Checkbox checked={monthStarts} disabled={phase === 'writing'} onChange={(e) => onPatch({ monthStarts: e.target.checked })} />
            {t('expert.stmt.cp.months')}
          </label>
          {list.isPending ? (
            <Note>{t('expert.stmt.cmp.loading')}</Note>
          ) : list.isError ? (
            <Note tone="danger">{t('expert.stmt.cp.failed')}</Note>
          ) : (
            <ul className="divide-y divide-line rounded-lg border border-line text-[0.8125rem]">
              {proposals.map((p) => (
                <ProposalRow
                  key={p.at}
                  host={host}
                  proposal={p}
                  currency={currency}
                  timezone={timezone}
                  checked={!settled(p) && !off.has(p.at)}
                  disabled={settled(p) || phase === 'writing'}
                  result={results.get(p.at)}
                  onToggle={(on) => setOff((s) => toggled(s, p.at, !on))}
                />
              ))}
            </ul>
          )}

          <div role="status" aria-live="polite" className="space-y-1.5">
            {phase === 'writing' ? <Note>{t('expert.stmt.cp.writing')}</Note> : null}
            {phase === 'done' ? <Note tone={failed > 0 ? 'warning' : 'positive'}>{t('expert.stmt.cp.summary', { done, failed })}</Note> : null}
            {phase === 'done' && host.draftOps > 0 ? <Note>{t('expert.stmt.cp.draftNote')}</Note> : null}
          </div>

          {phase === 'confirm' ? (
            <div className="space-y-2 rounded-lg border border-line p-2.5">
              <p className="text-[0.8125rem]">{t('expert.stmt.cp.confirm')}</p>
              <div className="flex flex-wrap gap-2">
                <Btn variant="primary" size="sm" data-autofocus onClick={() => void write()}>
                  {t('expert.stmt.cp.yes')}
                </Btn>
                <Btn size="sm" onClick={() => setPhase('idle')}>
                  {t('common.cancel')}
                </Btn>
              </div>
            </div>
          ) : list.isPending || list.isError || proposals.length === 0 ? null : pending.length === 0 ? (
            <Calm>{t('expert.stmt.cp.allWritten')}</Calm>
          ) : chosen.length === 0 ? (
            <Calm>{t('expert.stmt.cp.noneChosen')}</Calm>
          ) : (
            <Btn className="w-full" disabled={phase === 'writing'} onClick={() => setPhase('confirm')}>
              {t('expert.stmt.cp.write', { count: chosen.length })}
            </Btn>
          )}
        </>
      )}
      <Btn variant="ghost" className="w-full" onClick={() => host.onReconcile(doc.accountId)}>
        {t('expert.stmt.cp.open')}
      </Btn>
    </Section>
  );
}

function ProposalRow({
  host,
  proposal: p,
  currency,
  timezone,
  checked,
  disabled,
  result,
  onToggle,
}: {
  host: StatementHost;
  proposal: CheckpointProposal;
  currency: string;
  timezone: string;
  checked: boolean;
  disabled: boolean;
  result: WriteResult | undefined;
  onToggle: (on: boolean) => void;
}) {
  const { t } = host;
  const when = momentText(Date.parse(p.at), timezone);
  const state =
    result === 'done'
      ? t('expert.stmt.cp.done')
      : result === 'already'
        ? t('expert.stmt.cp.already')
        : result === 'limit'
          ? t('expert.stmt.cp.limit', { max: MAX_CHECKPOINTS })
          : result === 'failed'
            ? t('expert.stmt.cp.failed')
            : p.status === 'exists'
              ? t('expert.stmt.cp.exists')
              : p.status === 'conflict'
                ? t('expert.stmt.cp.conflict', { amount: money(p.existing!.balanceMinor, currency) })
                : null;
  const bad = result === 'limit' || result === 'failed' || (!result && p.status === 'conflict');
  return (
    <li>
      <label className={cx('flex items-start gap-2 px-2.5 py-1.5', disabled ? 'cursor-default' : 'cursor-pointer')}>
        <Checkbox className="mt-0.5" checked={checked} disabled={disabled} onChange={(e) => onToggle(e.target.checked)} />
        <span className="min-w-0 flex-1 space-y-0.5">
          <span className="block">{t(`expert.stmt.cp.kind.${p.kind}`)}</span>
          <span className="flex flex-wrap justify-between gap-x-2 text-xs tabular">
            <span className="text-ink-muted">{when}</span>
            <span className="font-medium">{money(p.balance, currency)}</span>
          </span>
          {state ? <span className={cx('block text-xs', bad ? 'text-danger' : result ? 'text-positive' : 'text-ink-muted')}>{state}</span> : null}
        </span>
      </label>
    </li>
  );
}
