/**
 * The account's opening balance against the statement (opening.ts): shown first in the result, and
 * only when it stands in the wrong place — rows added before it would move the current balance.
 * Written at once after a confirmation, as in the reconciliation panel, and never over a change of
 * that row waiting in the draft.
 */
import { useMemo, useState } from 'react';
import { dayKey } from '../../../../lib/dates';
import { errorKey } from '../../../../lib/errorMessage';
import { uuid } from '../../../../lib/uuid';
import { openingMoved, useCheckpointActions, useOpening, useRowsBefore, type OpeningOperation } from '../../data/useCheckpoints';
import { serverKey } from '../../model/types';
import { Btn } from '../../ui/primitives';
import { accountRows, draftDelta } from '../reconcile';
import type { StatementDoc } from './doc';
import { checkOpening, openingMayMove, openingStart, type OpeningCheck } from './opening';
import { Note, Section } from './parts';
import type { Review } from './review';
import { dayText, money, type StatementHost } from './view';

type Plan = Extract<OpeningCheck, { state: 'plan' }>;

const LABEL = { create: 'expert.opening.add', update: 'expert.stmt.op.move', delete: 'expert.stmt.op.remove' } as const;

export function OpeningMove({ host, doc, rv }: { host: StatementHost; doc: StatementDoc; rv: Review }) {
  const { t, timezone } = host;
  const accountId = doc.accountId;
  const account = host.lookups.account(accountId);
  const opening = useOpening(host.hid, accountId);
  const actions = useCheckpointActions(host.hid, accountId);
  const current = opening.data ?? null;
  const start = useMemo(() => (opening.data !== undefined && openingMayMove(rv.inPeriod, opening.data) ? openingStart(rv.inPeriod, timezone) : null), [opening.data, rv.inPeriod, timezone]);
  const before = useRowsBefore(host.hid, accountId, start);
  const [phase, setPhase] = useState<'idle' | 'confirm' | 'writing'>('idle');
  const [said, setSaid] = useState<{ text: string; tone: 'positive' | 'danger'; plan?: Plan } | null>(null);

  // A row the draft adds before the start counts too: it is in the ledger as soon as it is saved. (The
  // opening balance itself is never one: with a start to look before, it stands after it.)
  const drafted = useMemo(
    () => start !== null && accountRows(host.rows, accountId).some((r) => !r.deleted && !r.cascade && draftDelta(r, accountId) !== 0n && Date.parse(r.tx.occurredAt) < Date.parse(start)),
    [start, host.rows, accountId],
  );
  const check = useMemo<OpeningCheck>(
    () =>
      opening.data === undefined || before.data === undefined
        ? { state: 'none' }
        : checkOpening({ inPeriod: rv.inPeriod, live: rv.live, chain: rv.chain, timezone, current: opening.data, earlier: before.data || drafted }),
    [opening.data, before.data, drafted, rv.inPeriod, rv.live, rv.chain, timezone],
  );

  if (!account || host.loading) return null;
  if (opening.isError || before.isError) {
    return (
      <Section title={t('expert.opening.title')}>
        <Note tone="warning">{t('expert.stmt.op.unread')}</Note>
      </Section>
    );
  }
  // Just written: the row is being read again, and the same move is not offered meanwhile.
  const settled = check.state === 'plan' && said?.plan?.at === check.at && said.plan.amount === check.amount;
  const plan = check.state === 'plan' && !settled ? check : null;
  if (!plan && !said && (check.state === 'none' || settled)) return null;

  const day = (iso: string) => dayText(dayKey(iso, timezone));
  const inDraft = current !== null && host.draft.entries.has(serverKey(current.id));

  const write = async (p: Plan) => {
    setPhase('writing');
    setSaid(null);
    const amountMinor = Number(p.amount);
    const operation: OpeningOperation =
      current === null
        ? { op: 'create', transaction: { type: 'opening', accountId, amountMinor, occurredAt: p.at, clientId: uuid() } }
        : p.op === 'delete'
          ? { op: 'delete', id: current.id, expectedUpdatedAt: current.updatedAt }
          : { op: 'update', id: current.id, expectedUpdatedAt: current.updatedAt, patch: { amountMinor, occurredAt: p.at } };
    try {
      await actions.opening(operation);
      setSaid({ text: t(p.op === 'delete' ? 'expert.stmt.op.removed' : 'expert.opening.done'), tone: 'positive', plan: p });
    } catch (error) {
      const moved = openingMoved(error);
      setSaid({ text: moved ? t(`expert.opening.${moved}`) : t('expert.cp.failed', { reason: t(errorKey(error)) }), tone: 'danger' });
    }
    setPhase('idle');
  };

  return (
    <Section title={t('expert.opening.title')}>
      {check.state === 'earlier' || check.state === 'unknown' ? (
        <>
          <Note tone="warning">{t(`expert.stmt.op.${check.state}`, { date: start ? day(start) : '' })}</Note>
          <Btn size="sm" variant="ghost" onClick={() => host.onReconcile(accountId)}>
            {t('expert.stmt.cp.open')}
          </Btn>
        </>
      ) : null}
      {plan ? (
        <>
          <Note tone="warning">{current ? t('expert.stmt.op.why', { date: day(current.occurredAt) }) : t('expert.stmt.op.whyNone')}</Note>
          <dl className="grid grid-cols-[auto_1fr_auto] gap-x-3 gap-y-1 rounded-lg bg-surface-muted/60 px-2.5 py-2 text-[0.8125rem] tabular">
            {current ? (
              <>
                <dt className="text-ink-muted">{t('expert.stmt.op.from')}</dt>
                <dd className="text-ink-muted">{day(current.occurredAt)}</dd>
                <dd className="text-right">{money(current.amountMinor, account.currency)}</dd>
              </>
            ) : null}
            <dt className="text-ink-muted">{t('expert.stmt.op.to')}</dt>
            <dd className="text-ink-muted">{day(plan.at)}</dd>
            <dd className="text-right font-medium">{money(plan.amount, account.currency)}</dd>
          </dl>
          {plan.op === 'delete' ? <Note>{t('expert.stmt.op.zero')}</Note> : null}
          {plan.hole && current ? <Note tone="warning">{t('expert.stmt.op.hole', { date: day(current.occurredAt) })}</Note> : null}
          {rv.fresh.length > 0 || host.draftOps > 0 ? <Note>{t('expert.stmt.op.interim')}</Note> : null}
          {inDraft ? <Note tone="warning">{t('expert.stmt.op.inDraft')}</Note> : null}
          {phase === 'confirm' ? (
            <div className="space-y-2 rounded-lg border border-line p-2.5">
              <p className="text-[0.8125rem]">{t('expert.opening.now')}</p>
              {current && current.reconciled.length > 0 ? <Note tone="warning">{t('expert.opening.marked')}</Note> : null}
              <div className="flex flex-wrap gap-2">
                <Btn variant="primary" size="sm" data-autofocus disabled={host.locked || inDraft} onClick={() => void write(plan)}>
                  {t('expert.opening.apply')}
                </Btn>
                <Btn size="sm" onClick={() => setPhase('idle')}>
                  {t('common.cancel')}
                </Btn>
              </div>
            </div>
          ) : (
            <Btn className="w-full h-auto! min-h-8 py-1 whitespace-normal!" disabled={phase === 'writing' || host.locked || inDraft} onClick={() => setPhase('confirm')}>
              {t(LABEL[plan.op])}
            </Btn>
          )}
        </>
      ) : null}
      <div role="status" aria-live="polite">
        {said ? <Note tone={said.tone}>{said.text}</Note> : null}
      </div>
    </Section>
  );
}
