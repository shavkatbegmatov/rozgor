/**
 * "Vositalar": the tools of the workbench, each with a sentence on what it does. Every tool stages
 * its result in the draft as one command (one undo); no transaction reaches the server before
 * "Saqlash". Three things are written at once, each after its own explicit action that says so:
 * "Farqni toʻgʻrilash" in the reconciliation (a correction), a statement's checkpoints, and a rule
 * made in "Muntazam toʻlovlar" (a reminder — it never writes money).
 */
import { useState, type ReactNode } from 'react';
import { ClipboardPaste, Copy, FileSpreadsheet, Merge, Plus, Repeat, Scale, Split } from 'lucide-react';
import type { ExpertT } from '../i18n';
import { Combobox, type ChoiceItem } from '../ui/Combobox';
import { Btn, Kbd } from '../ui/primitives';

export interface ToolAvailability {
  /** Why it cannot run now (null: it can). */
  reason: string | null;
  /** The row that blocks it, to show. */
  onShow?: () => void;
}

/** "Bank koʻchirmasi": the statement kept in memory, if any (the dialog itself is a lazy chunk). */
export interface StatementTool {
  kept: { file: string; rows: number; account: string; touched: boolean } | null;
  onOpen: () => void;
  onForget: () => void;
}

export function ToolsHome({
  t,
  locked,
  mod,
  onNewRow,
  onPaste,
  onDuplicates,
  onRecurring,
  split,
  onSplit,
  merge,
  onMerge,
  accounts,
  initialAccount,
  onReconcile,
  statement,
}: {
  t: ExpertT;
  locked: boolean;
  mod: string;
  onNewRow: () => void;
  onPaste: () => void;
  onDuplicates: () => void;
  onRecurring: () => void;
  split: ToolAvailability;
  onSplit: () => void;
  merge: ToolAvailability;
  onMerge: () => void;
  accounts: readonly ChoiceItem[];
  initialAccount: number | null;
  onReconcile: (accountId: number) => void;
  statement: StatementTool;
}) {
  const [account, setAccount] = useState<number | null>(initialAccount);
  const [forgetAsk, setForgetAsk] = useState(false);
  const kept = statement.kept;
  const forget = () => {
    if (kept?.touched && !forgetAsk) return setForgetAsk(true);
    setForgetAsk(false);
    statement.onForget();
  };
  return (
    <div className="divide-y divide-line">
      <Tool icon={<Plus />} title={t('expert.newRow')} body={t('expert.tools.newRow.body')}>
        <Btn size="sm" onClick={onNewRow} disabled={locked}>
          {t('expert.tools.add')}
        </Btn>
        <span className="flex items-center gap-1 text-xs text-ink-muted">
          <Kbd>{'Insert'}</Kbd>
          <span>/</span>
          <Kbd>{mod}</Kbd>
          <span>+</span>
          <Kbd>{'Enter'}</Kbd>
        </span>
      </Tool>
      <Tool icon={<ClipboardPaste />} title={t('expert.tools.paste.title')} body={t('expert.tools.paste.body', { key: `${mod}+V` })}>
        <Btn size="sm" onClick={onPaste} disabled={locked}>
          {t('expert.tools.paste.open')}
        </Btn>
      </Tool>
      <Tool icon={<Copy />} title={t('expert.tools.dup.title')} body={t('expert.tools.dup.body')}>
        <Btn size="sm" onClick={onDuplicates}>
          {t('expert.tools.dup.open')}
        </Btn>
      </Tool>
      <Tool icon={<Repeat />} title={t('expert.tools.recur.title')} body={t('expert.tools.recur.body')}>
        <Btn size="sm" onClick={onRecurring} aria-label={`${t('expert.tools.recur.open')}: ${t('expert.tools.recur.title')}`}>
          {t('expert.tools.recur.open')}
        </Btn>
      </Tool>
      <Tool icon={<Split />} title={t('expert.tools.split.title')} body={t('expert.tools.split.body')}>
        <Btn size="sm" onClick={onSplit} disabled={locked || split.reason !== null}>
          {t('expert.tools.split.open')}
        </Btn>
        <Reason t={t} availability={split} />
      </Tool>
      <Tool icon={<Merge />} title={t('expert.tools.merge.title')} body={t('expert.tools.merge.body')}>
        <Btn size="sm" onClick={onMerge} disabled={locked || merge.reason !== null}>
          {t('expert.tools.merge.open')}
        </Btn>
        <Reason t={t} availability={merge} />
      </Tool>
      <Tool icon={<Scale />} title={t('expert.tools.rec.title')} body={t('expert.tools.rec.body')}>
        <div className="flex w-full items-center gap-2">
          <Combobox
            label={t('expert.col.account')}
            items={accounts}
            value={account}
            onPick={setAccount}
            placeholder={t('expert.tools.rec.pick')}
            noMatches={t('expert.grid.noMatches')}
            pickOne={t('expert.combo.pickOne')}
            className="min-w-0 flex-1"
          />
          <Btn size="sm" onClick={() => account !== null && onReconcile(account)} disabled={account === null}>
            {t('expert.tools.rec.open')}
          </Btn>
        </div>
      </Tool>
      <Tool icon={<FileSpreadsheet />} title={t('expert.tools.stmt.title')} body={t('expert.tools.stmt.body')}>
        {kept ? (
          <>
            <p className="w-full truncate text-xs text-ink-muted">{t('expert.tools.stmt.kept', { file: kept.file, count: kept.rows, account: kept.account })}</p>
            <Btn size="sm" onClick={statement.onOpen}>
              {t('expert.tools.stmt.continue')}
            </Btn>
            {forgetAsk ? null : (
              <Btn size="sm" variant="ghost" onClick={forget}>
                {t('expert.tools.stmt.forget')}
              </Btn>
            )}
            {forgetAsk ? (
              <div className="w-full space-y-2 rounded-lg border border-line p-2.5" role="alert">
                <p className="text-xs">{t('expert.tools.stmt.forgetAsk')}</p>
                <div className="flex flex-wrap gap-2">
                  <Btn size="sm" variant="danger" onClick={forget}>
                    {t('expert.tools.stmt.forget')}
                  </Btn>
                  <Btn size="sm" onClick={() => setForgetAsk(false)}>
                    {t('common.cancel')}
                  </Btn>
                </div>
              </div>
            ) : null}
          </>
        ) : (
          <Btn size="sm" onClick={statement.onOpen}>
            {t('expert.tools.stmt.open')}
          </Btn>
        )}
      </Tool>
    </div>
  );
}

function Tool({ icon, title, body, children }: { icon: ReactNode; title: string; body: string; children: ReactNode }) {
  return (
    <section className="flex gap-3 p-4">
      <span className="mt-0.5 inline-flex size-8 shrink-0 items-center justify-center rounded-lg bg-surface-muted text-ink-muted [&>svg]:size-4" aria-hidden="true">
        {icon}
      </span>
      <div className="min-w-0 flex-1">
        <h3 className="text-sm font-semibold">{title}</h3>
        <p className="mt-0.5 text-[0.8125rem] text-ink-muted">{body}</p>
        <div className="mt-2 flex flex-wrap items-center gap-2">{children}</div>
      </div>
    </section>
  );
}

function Reason({ t, availability }: { t: ExpertT; availability: ToolAvailability }) {
  if (!availability.reason) return null;
  return (
    <p className="w-full text-xs text-ink-muted">
      {availability.reason}
      {availability.onShow ? (
        <>
          {' '}
          <button type="button" className="font-medium text-link hover:underline" onClick={availability.onShow}>
            {t('expert.block.show')}
          </button>
        </>
      ) : null}
    </p>
  );
}
