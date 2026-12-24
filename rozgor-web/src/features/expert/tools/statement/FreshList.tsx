/**
 * The statement's new rows and what each becomes: a category or a transfer, picked per row, per note
 * or taken from a saved rule (plan.ts). Two views of the same picks:
 *
 *   by note  a line per note (freshGroups.ts), the most frequent first: one pick settles all its rows;
 *            a line opens to its rows, and a row picked there keeps its own target;
 *   rows     every row in the statement's order.
 *
 * A long statement opens by note (`defaultView`); the choice is the document's (`freshView`).
 */
import { useEffect, useId, useMemo, useRef, useState, type ReactNode } from 'react';
import { ChevronRight } from 'lucide-react';
import type { Account, StatementRule } from '../../../../api/types';
import type { StatementRuleActions } from '../../data/useStatementRules';
import { TypeMark } from '../../table/cells';
import { Combobox } from '../../ui/Combobox';
import { cx } from '../../ui/cx';
import { Btn, Checkbox, Choice } from '../../ui/primitives';
import { toggled, type StatementDoc } from './doc';
import { isFill } from './fills';
import { defaultView, dropOwn, freshGroups, freshProgress, pickGroup, type FreshGroup, type FreshView } from './freshGroups';
import { More, StmtCell } from './lists';
import { Note } from './parts';
import type { OwnMoves } from './ownMoves';
import { notePickKey, type NewRowPlan } from './plan';
import { FocusOnMount } from './RuleManager';
import type { LiveRow } from './rows';
import { picksAfterRule, ruleFromRow, ruleText } from './rules';
import { accountText, ruleFailure, targetText } from './ruleView';
import { noteKey, type Kind } from './suggest';
import { choiceOf, sameTarget, targetChoices, transferPartners, transferTarget, type Target } from './targets';
import { useLimit } from './useLimit';
import { momentText, rowName, signedMoney, type StatementHost } from './view';

/** Opens the rules manager, showing a rule first (null: none); `opener` takes the focus back. */
export type OpenRules = (focus: number | null, opener: HTMLElement | null) => void;

const LINE = 'grid grid-cols-[auto_minmax(0,1fr)_16rem] items-center gap-3 px-3 py-1.5';

export function FreshList({
  host,
  doc,
  rows,
  plans,
  own,
  currency,
  statement,
  rules,
  ruleActions,
  onOpenRules,
  onPatch,
  onTouch,
}: {
  host: StatementHost;
  doc: StatementDoc;
  rows: readonly LiveRow[];
  plans: readonly NewRowPlan[];
  /** What the other cards of the same chat tell of the rows. */
  own: OwnMoves;
  currency: string;
  /** The statement's account. */
  statement: Account;
  rules: readonly StatementRule[];
  ruleActions: StatementRuleActions;
  onOpenRules: OpenRules;
  onPatch: (p: Partial<StatementDoc>) => void;
  onTouch: (p: Partial<StatementDoc>) => void;
}) {
  const { t, timezone, lookups, accountItems, categoryItems } = host;
  const { limit, more } = useLimit();
  const listId = useId();
  const [opened, setOpened] = useState<ReadonlySet<string>>(new Set());
  const kinds = new Set(plans.map((p) => p.kind));
  // Rows sharing a direction and a note: a target picked for one may go to all of them.
  const groups = useMemo(() => freshGroups(rows, plans), [rows, plans]);
  const byKey = useMemo(() => new Map(groups.map((g) => [g.key, g] as const)), [groups]);
  // As the list opened: rows leaving it (added, taken for a match) must not turn it over mid-work.
  const [opening] = useState(() => defaultView(groups));
  const view = doc.freshView ?? opening;
  const progress = useMemo(() => freshProgress(groups, plans, doc.skipped), [groups, plans, doc.skipped]);
  const partners = useMemo(() => transferPartners(lookups.accounts, statement), [lookups.accounts, statement]);
  // One list per direction, shared by all its rows: transfers (named as the workbench names accounts)
  // and the direction's categories.
  const choices = useMemo(() => {
    const names = new Map(accountItems.map((i) => [i.value, i.label] as const));
    const build = (kind: Kind) =>
      targetChoices(
        partners.map((a) => ({ accountId: a.id, label: t(kind === 'expense' ? 'expert.stmt.fresh.transferOut' : 'expert.stmt.fresh.transferIn', { account: names.get(a.id) ?? a.name }) })),
        categoryItems(kind),
        { transfer: t('expert.stmt.fresh.groupTransfer'), category: t(kind === 'expense' ? 'expert.import.def.expenseCategory' : 'expert.import.def.incomeCategory') },
      );
    return { expense: build('expense'), income: build('income') };
  }, [partners, accountItems, categoryItems, t]);

  // «Qoida qilib saqlash»: one write at a time per note; a transfer asks first (`asking`: its line).
  // A line is a row ("r5") or a note ("n5", by its first row): both may be on screen at once.
  const [saving, setSaving] = useState<ReadonlySet<string>>(new Set());
  const [asking, setAsking] = useState<string | null>(null);
  const [failed, setFailed] = useState<ReadonlyMap<string, string>>(new Map());
  const list = useRef<HTMLUListElement>(null);
  // The picks as they are when the write comes back (others may have been made meanwhile).
  const latest = useRef({ doc, byKey });
  useEffect(() => {
    latest.current = { doc, byKey };
  });
  // After a save from the confirmation (its buttons are gone): focus stays on the line.
  const [refocus, setRefocus] = useState<string | null>(null);
  useEffect(() => {
    if (refocus === null) return;
    setRefocus(null);
    const line = list.current?.querySelector(`[data-line="${refocus}"]`);
    // In this order: one selector for all of them would give the line's first element, its checkbox.
    const next = ['[data-rule-from]', '[data-rule-save]', 'input'].map((s) => line?.querySelector<HTMLElement>(s)).find(Boolean);
    next?.focus();
  }, [refocus]);

  if (rows.length === 0) return <Note>{t('expert.stmt.empty.fresh')}</Note>;
  const included = plans.filter((p) => !doc.skipped.has(p.source)).length;
  const setDefault = (kind: Kind, id: number) => onTouch({ defaults: { ...doc.defaults, [kind]: id } });
  const pickRow = (source: number, target: Target) => onTouch({ rowPicks: new Map(doc.rowPicks).set(source, target) });
  // A row marked as the move its other side shows it to be stands on that, not on its note (the bank
  // writes the same one on ordinary spending): it neither gives its note a target nor takes one from it.
  const isMove = (source: number) => {
    const move = own.moves.get(source);
    return move !== undefined && sameTarget(doc.rowPicks.get(source), transferTarget(move.accountId));
  };
  const notMoves = (group: FreshGroup) => group.sources.filter((s) => !isMove(s));
  /** From one row to every row of its note, picked by hand or not. */
  const pickNote = (group: FreshGroup, target: Target) =>
    onTouch({ notePicks: new Map(doc.notePicks).set(group.key, target), rowPicks: dropOwn(doc.rowPicks, notMoves(group)) });
  const include = (sources: readonly number[], on: boolean) => {
    const skipped = new Set(doc.skipped);
    for (const source of sources) {
      if (on) skipped.delete(source);
      else skipped.add(source);
    }
    onTouch({ skipped });
  };
  const saveRule = async (at: string, kind: Kind, note: string, target: Target) => {
    const key = notePickKey(kind, note);
    setAsking(null);
    setSaving((s) => new Set(s).add(key));
    setFailed((f) => {
      const next = new Map(f);
      next.delete(at);
      return next;
    });
    const write = ruleFromRow(rules, { kind, note, target, statementId: statement.id });
    try {
      if (write.op === 'create') await ruleActions.save(write.body);
      else await ruleActions.update(write.id, write.body);
      // The rule now gives these rows their target: the picks that only repeat it go, so they read «qoidadan».
      const { doc: now, byKey: byNote } = latest.current;
      const after = picksAfterRule({ rowPicks: now.rowPicks, notePicks: now.notePicks }, { pickKey: key, sources: byNote.get(key)?.sources ?? [] }, target);
      if (after.rowPicks.size !== now.rowPicks.size || after.notePicks.size !== now.notePicks.size) onTouch(after);
      if (target.kind === 'transfer') setRefocus(at);
    } catch (error) {
      setFailed((f) => new Map(f).set(at, ruleFailure(t, error).message));
    } finally {
      setSaving((s) => {
        const next = new Set(s);
        next.delete(key);
        return next;
      });
    }
  };
  const backToLink = (at: string) => list.current?.querySelector<HTMLElement>(`[data-rule-save="${at}"]`)?.focus();
  const ruleTransfers = plans.filter((p) => p.from === 'rule' && p.target?.kind === 'transfer' && !doc.skipped.has(p.source)).length;

  /** A line's picker, where its target came from, and the ways on from it. */
  const targetCell = ({
    at,
    plan,
    note,
    target,
    from,
    label,
    on,
    placeholder,
    onPick,
    children,
  }: {
    at: string;
    plan: NewRowPlan;
    /** The note a rule saved from here is for. */
    note: string;
    target: Target | null;
    from: NewRowPlan['from'];
    label: string;
    on: boolean;
    placeholder?: string;
    onPick: (target: Target) => void;
    children?: ReactNode;
  }) => {
    const options = choices[plan.kind];
    // A choice the user made for the row or its note may become a rule. Not where the note says nothing of
    // the choice: nothing to match by, one of ours on a row standing in for a break, a move between cards.
    const savable = on && !isFill(plan.source) && !isMove(plan.source) && target !== null && (from === 'row' || from === 'note') && noteKey(note) !== '';
    const busy = saving.has(notePickKey(plan.kind, note));
    return (
      <>
        <span className="min-w-0 space-y-0.5">
          <Combobox
            label={`${t('expert.stmt.fresh.target')}: ${label}`}
            items={options.items}
            value={choiceOf(options, target)}
            onPick={(i) => onPick(options.targets[i]!)}
            placeholder={placeholder ?? t('expert.stmt.fresh.target')}
            noMatches={t('expert.grid.noMatches')}
            pickOne={t('expert.combo.pickOne')}
            disabled={!on}
            invalid={on && from === null && placeholder === undefined}
          />
          <span className="flex flex-wrap items-center gap-x-2 text-xs text-ink-muted">
            {from === 'rule' ? (
              <button type="button" data-rule-from="" className="font-medium text-link hover:underline" onClick={(e) => onOpenRules(plan.ruleId ?? null, e.currentTarget)}>
                {t('expert.stmt.from.rule')}
              </button>
            ) : from ? (
              <span>{t(`expert.stmt.from.${from}`)}</span>
            ) : null}
            {children}
            {savable ? (
              <button
                type="button"
                data-rule-save={at}
                className="font-medium text-link hover:underline disabled:text-ink-muted disabled:no-underline"
                disabled={busy}
                aria-expanded={target.kind === 'transfer' ? asking === at : undefined}
                onClick={() => (target.kind === 'transfer' ? setAsking(asking === at ? null : at) : void saveRule(at, plan.kind, note, target))}
              >
                {busy ? t('expert.rules.fromRowBusy') : t('expert.rules.fromRow')}
              </button>
            ) : null}
            {failed.has(at) ? (
              <span role="alert" className="w-full text-danger">
                {failed.get(at)}
              </span>
            ) : null}
          </span>
        </span>
        {savable && target.kind === 'transfer' && asking === at ? (
          <div className="col-span-full space-y-2 rounded-lg border border-line p-2.5">
            <p>
              {t(plan.kind === 'expense' ? 'expert.rules.askOut' : 'expert.rules.askIn', {
                statement: accountText(host, statement.id),
                note: ruleText(note),
                target: targetText(host, plan.kind, target),
              })}
            </p>
            <p className="text-xs text-ink-muted">{t('expert.rules.askWhy')}</p>
            <div className="flex flex-wrap gap-2">
              <FocusOnMount>
                {(ref) => (
                  <Btn ref={ref} variant="primary" size="sm" disabled={busy} onClick={() => void saveRule(at, plan.kind, note, target)}>
                    {t('expert.rules.askYes')}
                  </Btn>
                )}
              </FocusOnMount>
              <Btn
                size="sm"
                onClick={() => {
                  setAsking(null);
                  backToLink(at);
                }}
              >
                {t('common.cancel')}
              </Btn>
            </div>
          </div>
        ) : null}
      </>
    );
  };

  const rowLine = (i: number) => {
    const plan = plans[i]!;
    const row = rows[i]!;
    const at = `r${plan.source}`;
    const on = !doc.skipped.has(plan.source);
    const label = `${rowName(t, doc, row.source)}, ${momentText(row.at, timezone, row.time !== null)} ${signedMoney(row.delta, currency)}`;
    const group = row.note ? byKey.get(notePickKey(plan.kind, row.note)) : undefined;
    const { target } = plan;
    const move = own.moves.get(plan.source);
    const other = move ?? own.written.get(plan.source);
    const alike = group && !isMove(plan.source) ? notMoves(group).length : 0;
    const type = plan.values.type;
    return (
      <li key={plan.source} data-line={at} className={cx(LINE, !on && 'opacity-60', plan.from === 'rule' && target?.kind === 'transfer' && on && 'border-l-2 border-l-warning')}>
        <Checkbox checked={on} aria-label={`${t('expert.stmt.fresh.include')}: ${label}`} onChange={(e) => onTouch({ skipped: toggled(doc.skipped, plan.source, !e.target.checked) })} />
        <span className="flex min-w-0 items-center gap-2">
          <TypeMark type={type} label={t(`expert.typeShort.${type}`)} full={t(`tx.type.${type}`)} />
          <StmtCell host={host} doc={doc} row={row} currency={currency} />
        </span>
        {targetCell({
          at,
          plan,
          note: row.note,
          target,
          from: plan.from,
          label,
          on,
          onPick: (picked) => pickRow(plan.source, picked),
          children: (
            <>
              {other ? (
                <span>
                  {t(move ? 'expert.stmt.moves.other' : 'expert.stmt.moves.otherWritten', { account: accountText(host, other.accountId), time: momentText(other.at, timezone) })}
                </span>
              ) : null}
              {plan.from === 'row' && target && alike > 1 ? (
                <button type="button" className="font-medium text-link hover:underline" onClick={() => pickNote(group!, target)}>
                  {t('expert.stmt.fresh.sameNote', { count: alike })}
                </button>
              ) : null}
            </>
          ),
        })}
      </li>
    );
  };

  const groupLine = (group: FreshGroup) => {
    const at = `n${group.sources[0]!}`;
    const plan = plans[group.lead]!;
    const on = group.sources.filter((s) => !doc.skipped.has(s)).length;
    const { target } = group;
    const type = target?.kind === 'transfer' ? 'transfer' : group.kind;
    const open = opened.has(group.key);
    const name = group.named ? group.note : t('expert.stmt.fresh.noNote');
    const sum = signedMoney(group.total, currency);
    const [first, last] = [momentText(group.first, timezone, false), momentText(group.last, timezone, false)];
    const count = t('expert.stmt.fresh.groupRows', { count: group.at.length });
    const mixed = group.own === group.at.length && target === null;
    return (
      <li key={group.key} data-line={at}>
        <div className={cx(LINE, on === 0 && 'opacity-60', group.from === 'rule' && target?.kind === 'transfer' && on > 0 && 'border-l-2 border-l-warning')}>
          <Checkbox
            checked={on === group.at.length}
            mixed={on > 0 && on < group.at.length}
            aria-label={`${t('expert.stmt.fresh.include')}: ${name}, ${count}`}
            onChange={() => include(group.sources, on < group.at.length)}
          />
          <span className="flex min-w-0 items-center gap-2">
            <TypeMark type={type} label={t(`expert.typeShort.${type}`)} full={t(`tx.type.${type}`)} />
            <span className="min-w-0">
              <span className={cx('block truncate font-medium', !group.named && 'text-ink-muted')} title={name}>
                {name}
              </span>
              <span className="flex flex-wrap items-baseline gap-x-2 text-xs text-ink-muted tabular">
                <button
                  type="button"
                  className="inline-flex items-center gap-0.5 font-medium text-link hover:underline"
                  aria-expanded={open}
                  aria-controls={open ? `${listId}-${at}` : undefined}
                  aria-label={`${count}: ${name}`}
                  onClick={() => setOpened((s) => toggled(s, group.key, !open))}
                >
                  <ChevronRight className={cx('size-3 transition-transform', open && 'rotate-90')} aria-hidden="true" />
                  {count}
                </button>
                <span className={cx('font-medium', group.total < 0n ? 'text-ink' : 'text-positive')}>{sum}</span>
                <span>{first === last ? first : `${first} — ${last}`}</span>
              </span>
            </span>
          </span>
          {group.named ? (
            targetCell({
              at,
              plan,
              note: group.note,
              target,
              from: group.from,
              label: `${name}, ${count}`,
              on: on > 0,
              placeholder: mixed ? t('expert.stmt.fresh.mixed') : undefined,
              onPick: (picked) => onTouch(pickGroup(doc, group, picked)),
              children:
                group.own > 0 && group.own < group.at.length ? (
                  <>
                    <span>{t('expert.stmt.fresh.own', { count: group.own })}</span>
                    {notMoves(group).some((s) => doc.rowPicks.has(s)) ? (
                      <button type="button" className="font-medium text-link hover:underline" onClick={() => onTouch({ rowPicks: dropOwn(doc.rowPicks, notMoves(group)) })}>
                        {t('expert.stmt.fresh.ownDrop')}
                      </button>
                    ) : null}
                  </>
                ) : null,
            })
          ) : (
            <span className="text-xs text-ink-muted">{t('expert.stmt.fresh.noNoteHint')}</span>
          )}
        </div>
        {open ? <GroupRows id={`${listId}-${at}`} t={t} label={name} at={group.at} line={rowLine} /> : null}
      </li>
    );
  };

  const lines = view === 'notes' ? groups.length : plans.length;
  return (
    <div className="space-y-3">
      <fieldset className="rounded-lg border border-line p-2.5">
        <legend className="px-1 text-xs font-medium text-ink-muted">{t('expert.stmt.fresh.defaults')}</legend>
        <div className="grid gap-3 sm:grid-cols-2">
          {(['expense', 'income'] as const)
            .filter((k) => kinds.has(k))
            .map((kind) => (
              <Combobox
                key={kind}
                label={t(kind === 'expense' ? 'expert.import.def.expenseCategory' : 'expert.import.def.incomeCategory')}
                placeholder={t(kind === 'expense' ? 'expert.import.def.expenseCategory' : 'expert.import.def.incomeCategory')}
                items={categoryItems(kind)}
                value={doc.defaults[kind]}
                onPick={(id) => setDefault(kind, id)}
                noMatches={t('expert.grid.noMatches')}
                pickOne={t('expert.combo.pickOne')}
                invalid={doc.defaults[kind] === null && plans.some((p) => p.kind === kind && p.from === null && !doc.skipped.has(p.source))}
              />
            ))}
        </div>
      </fieldset>
      {partners.length > 0 ? <Note>{t('expert.stmt.fresh.transferHint')}</Note> : null}

      <div className="flex flex-wrap items-center gap-2">
        <Choice<FreshView>
          label={t('expert.stmt.fresh.view')}
          value={view}
          options={[
            { value: 'notes', label: t('expert.stmt.fresh.view.notes', { count: groups.length }) },
            { value: 'rows', label: t('expert.stmt.fresh.view.rows', { count: plans.length }) },
          ]}
          onChange={(freshView) => onPatch({ freshView })}
        />
        <Btn size="sm" variant="ghost" disabled={included === plans.length} onClick={() => onTouch({ skipped: new Set() })}>
          {t('expert.stmt.fresh.all')}
        </Btn>
        <Btn size="sm" variant="ghost" disabled={included === 0} onClick={() => onTouch({ skipped: new Set(plans.map((p) => p.source)) })}>
          {t('expert.stmt.fresh.none')}
        </Btn>
        <span className="flex-1" />
        <Btn size="sm" variant="ghost" data-rules-open="" onClick={(e) => onOpenRules(null, e.currentTarget)}>
          {t('expert.rules.open', { count: rules.length })}
        </Btn>
      </div>
      {view === 'notes' && progress.rows > 0 ? (
        <Note tone={progress.waiting === 0 ? 'positive' : 'muted'}>
          {progress.waiting === 0
            ? t('expert.stmt.fresh.progressDone', { count: progress.rows })
            : t('expert.stmt.fresh.progress', { settled: progress.settled, count: progress.rows, waiting: progress.waiting })}
        </Note>
      ) : null}
      {ruleTransfers > 0 ? <Note tone="warning">{t('expert.rules.transfers', { count: ruleTransfers })}</Note> : null}

      <ul ref={list} aria-label={t(`expert.stmt.fresh.view.${view}`, { count: lines })} className="divide-y divide-line rounded-lg border border-line text-[0.8125rem]">
        {view === 'notes' ? groups.slice(0, limit).map(groupLine) : plans.slice(0, limit).map((_, i) => rowLine(i))}
      </ul>
      <More t={t} total={lines} limit={limit} onMore={more} />
    </div>
  );
}

/** The rows of an opened note. */
function GroupRows({ id, t, label, at, line }: { id: string; t: StatementHost['t']; label: string; at: readonly number[]; line: (i: number) => ReactNode }) {
  const { limit, more } = useLimit();
  return (
    <div className="border-t border-line bg-surface-muted/40 pl-6">
      <ul id={id} aria-label={label} className="divide-y divide-line">
        {at.slice(0, limit).map(line)}
      </ul>
      <More t={t} total={at.length} limit={limit} onMore={more} />
    </div>
  );
}
