/**
 * «Oʻz kartalaringiz orasidagi oʻtkazmalar»: the new rows whose other side is on another card of the same
 * chat (ownMoves.ts). It says how many there are and with which accounts; the button marks them all as
 * transfers — ordinary picks of those rows, shown and changed in the list like any other.
 */
import type { StatementDoc } from './doc';
import { dropOwn } from './freshGroups';
import { markMoves, type MoveOffer, type OwnMoves } from './ownMoves';
import { Btn } from '../../ui/primitives';
import { Note } from './parts';
import { signedMoney, type StatementHost } from './view';

export function OwnMovesBar({
  host,
  doc,
  own,
  offer,
  currency,
  onTouch,
}: {
  host: StatementHost;
  doc: StatementDoc;
  own: OwnMoves;
  offer: MoveOffer;
  currency: string;
  onTouch: (p: Partial<StatementDoc>) => void;
}) {
  const { t } = host;
  const { pending, marked, accounts } = offer;
  if (accounts.length === 0 && own.written.size === 0 && own.unclaimed.length === 0) return null;
  // Marked by a row's own pick: only those can be taken back here (a note pick or a rule has its own way).
  const picked = marked.filter((source) => doc.rowPicks.has(source));
  return (
    <section className="space-y-2 rounded-lg border border-line p-2.5" aria-label={t('expert.stmt.moves.title')}>
      <h4 className="text-[0.8125rem] font-semibold">{t('expert.stmt.moves.title')}</h4>
      {accounts.length > 0 ? (
        <>
          <Note>{t('expert.stmt.moves.found', { count: pending.length + marked.length })}</Note>
          <ul className="space-y-0.5 text-[0.8125rem] tabular">
            {accounts.map((a) => (
              <li key={a.accountId} className="flex flex-wrap gap-x-3">
                <span className="font-medium">{host.accountName(a.accountId)}</span>
                <span className="text-ink-muted">{t('expert.stmt.fresh.groupRows', { count: a.count })}</span>
                {a.out !== 0n ? <span>{signedMoney(a.out, currency)}</span> : null}
                {a.in !== 0n ? <span>{signedMoney(a.in, currency)}</span> : null}
              </li>
            ))}
          </ul>
          {marked.length > 0 ? <Note tone="positive">{t('expert.stmt.moves.marked', { count: marked.length })}</Note> : null}
          <div className="flex flex-wrap items-center gap-2">
            {pending.length > 0 ? (
              <Btn size="sm" variant="primary" onClick={() => onTouch({ rowPicks: markMoves(doc.rowPicks, own.moves, pending) })}>
                {t('expert.stmt.moves.mark', { count: pending.length })}
              </Btn>
            ) : null}
            {picked.length > 0 ? (
              <Btn size="sm" variant="ghost" onClick={() => onTouch({ rowPicks: dropOwn(doc.rowPicks, picked) })}>
                {t('expert.stmt.moves.unmark', { count: picked.length })}
              </Btn>
            ) : null}
          </div>
          {marked.length > 0 ? <Note>{t('expert.stmt.moves.next')}</Note> : null}
        </>
      ) : null}
      {own.written.size > 0 ? <Note tone="warning">{t('expert.stmt.moves.written', { count: own.written.size })}</Note> : null}
      {own.unclaimed.map((u) => (
        <Note key={u.card} tone="warning">
          {t('expert.stmt.moves.unclaimed', { card: u.card, count: u.count })}
        </Note>
      ))}
    </section>
  );
}
