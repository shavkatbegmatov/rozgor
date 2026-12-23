/**
 * "Bank koʻchirmasi": the dialog. Three steps — the source (account and file or text), the columns,
 * the review — over one StatementDoc kept in memory (data/statementMemory.ts), so closing the dialog
 * (Escape, the close button) loses nothing. The dialog renders and dispatches: reading is in
 * ../files, every decision in the pure modules beside it, and every change to the draft goes back to
 * the workbench as one command. Lazy: this module, the readers and the statement model are one chunk.
 */
import { useEffect, useMemo, useState } from 'react';
import { Check } from 'lucide-react';
import { readStatement, writeStatement } from '../../data/statementMemory';
import { useStatementRules } from '../../data/useStatementRules';
import { Dialog } from '../../ui/Dialog';
import { cx } from '../../ui/cx';
import type { TableSheet } from '../files/readTable';
import { ColumnsStep } from './ColumnsStep';
import { newDoc, sheetFor, withSheet, type StatementDoc, type Step } from './doc';
import { ReviewStep } from './ReviewStep';
import { parseStatement } from './rows';
import { SourceStep } from './SourceStep';
import type { LogEntry, StatementHost } from './view';

const STEPS: readonly Step[] = ['source', 'columns', 'review'];

export default function StatementDialog(host: StatementHost) {
  const { t, userId, hid, timezone, lookups } = host;
  const [doc, setDoc] = useState<StatementDoc | null>(() => readStatement(userId, hid)?.doc ?? null);
  // The source step over a statement already open ("Boshqa fayl"): the statement stays until replaced.
  const [choosing, setChoosing] = useState(doc === null);
  // "Now" for the future-date check, fixed while the dialog is open (a row never flips under the user).
  const [now] = useState(() => new Date());
  // What this dialog session did to the draft (its own undo per command); gone when it closes.
  const [log, setLog] = useState<readonly LogEntry[]>([]);
  // The saved note rules start loading while the file is chosen: the review plans its rows with them.
  useStatementRules(hid);

  // Only an active account takes a statement; one archived meanwhile sends the user back to step 1.
  const found = doc ? lookups.account(doc.accountId) : undefined;
  const account = found && !found.archived ? found : undefined;
  const step: Step = choosing || !doc || !account ? 'source' : doc.step;
  const sheet = doc?.sheets[doc.sheet];
  const headerRow = doc?.headerRow ?? null;
  const mapping = doc?.mapping;
  const dayOrder = doc?.dayOrder ?? null;
  const sign = doc?.sign ?? 'negativeExpense';
  const edits = doc?.edits;
  const excluded = doc?.excluded;
  const flipped = doc?.flipped;
  const typeWords = doc?.typeWords;
  // The parse depends on the settings only: decisions taken in the review do not re-read the table.
  const parsed = useMemo(
    () =>
      sheet && account && mapping && edits && excluded && flipped && typeWords
        ? parseStatement(sheet.rows, { headerRow, mapping, dayOrder, sign, edits, excluded, flipped, typeWords }, { currency: account.currency, timezone, now })
        : null,
    [sheet, account, timezone, now, headerRow, mapping, dayOrder, sign, edits, excluded, flipped, typeWords],
  );

  // Memory follows the doc, with the row count the tools list shows.
  useEffect(() => {
    if (doc) writeStatement(userId, hid, { doc, rows: parsed?.rows.length ?? 0 });
  }, [doc, parsed, userId, hid]);

  const patch = (p: Partial<StatementDoc>) => setDoc((d) => (d ? { ...d, ...p } : d));
  const touch = (p: Partial<StatementDoc>) => setDoc((d) => (d ? { ...d, ...p, touched: true } : d));

  const open = (name: string, sheets: TableSheet[], accountId: number) => {
    setDoc(newDoc(name, sheets, { id: accountId, cardLast4: lookups.account(accountId)?.cardLast4 }, doc?.defaults ?? { expense: null, income: null }));
    setChoosing(false);
  };
  /**
   * The same table for another account: what was decided against the old account's rows goes. A bank
   * bot's chat has a sheet per card: the new account's own card opens (its columns, from the start).
   */
  const reassign = (accountId: number) => {
    if (doc && accountId !== doc.accountId) {
      const next = { ...doc, accountId, rejected: new Set<string>(), decisions: new Map(), touched: false };
      const own = sheet?.chat ? sheetFor(doc.sheets, lookups.account(accountId)?.cardLast4) : doc.sheet;
      setDoc(own === doc.sheet ? next : { ...withSheet(next, own), step: 'columns' });
    }
    setChoosing(false);
  };

  const reachable = (s: Step) => s === 'source' || (doc !== null && account !== undefined && (s === 'columns' || doc.step === 'review'));
  const goto = (target: Step) => {
    if (target === 'source') return setChoosing(true);
    setChoosing(false);
    patch({ step: target });
  };

  return (
    <Dialog open size="xl" title={t('expert.stmt.title')} onClose={host.onClose} closeLabel={t('expert.dismiss')} backdropCloses={false}>
      <div className="flex min-h-full flex-col gap-4">
        <ol aria-label={t('expert.stmt.steps')} className="flex flex-wrap items-center gap-2 text-[0.8125rem]">
          {STEPS.map((s, i) => {
            const current = s === step;
            const done = STEPS.indexOf(step) > i;
            return (
              <li key={s} className="flex items-center gap-2">
                {i > 0 ? <span className="h-px w-6 bg-line" aria-hidden="true" /> : null}
                <button
                  type="button"
                  aria-current={current ? 'step' : undefined}
                  disabled={current || !reachable(s)}
                  onClick={() => goto(s)}
                  className={cx(
                    'inline-flex h-7 items-center gap-1.5 rounded-full px-2.5 whitespace-nowrap transition-colors disabled:cursor-default',
                    current ? 'bg-accent-soft font-medium text-ink' : 'text-ink-muted enabled:hover:bg-hover enabled:hover:text-ink',
                  )}
                >
                  <span
                    className={cx(
                      'inline-flex size-5 items-center justify-center rounded-full text-xs tabular',
                      current ? 'bg-accent text-accent-ink' : done ? 'bg-surface-muted text-positive' : 'bg-surface-muted text-ink-muted',
                    )}
                    aria-hidden="true"
                  >
                    {done ? <Check className="size-3" /> : i + 1}
                  </span>
                  {t(`expert.stmt.step.${s}`)}
                </button>
              </li>
            );
          })}
        </ol>

        {step === 'source' || !doc || !parsed ? (
          <SourceStep host={host} doc={doc} accountUsable={account !== undefined} onOpen={open} onReassign={reassign} />
        ) : step === 'columns' ? (
          <ColumnsStep host={host} doc={doc} parsed={parsed} onPatch={patch} onNext={() => patch({ step: 'review' })} onBack={() => setChoosing(true)} />
        ) : (
          <ReviewStep host={host} doc={doc} parsed={parsed} log={log} onLog={setLog} onPatch={patch} onTouch={touch} onBack={() => patch({ step: 'columns' })} />
        )}
      </div>
    </Dialog>
  );
}
