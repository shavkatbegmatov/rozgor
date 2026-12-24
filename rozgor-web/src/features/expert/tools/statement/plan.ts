/**
 * "Bank koʻchirmasi", what the review turns into: draft rows and draft edits. Pure; nothing here
 * writes — the screen applies each result as one command (one undo), and «Saqlash» sends it.
 *
 *   new rows   one row per statement row still checked: the statement's amount, moment and note; the
 *              member who owns the account (when still a member), else me. What it becomes (a target,
 *              targets.ts): one picked for the row, else one picked for every row of its direction and
 *              note, else a rule the user saved for such notes (rules.ts: «Izoh qoidalari»), else a
 *              category from history (suggest.ts), else the default category of the direction — the
 *              first one still usable; a row with none is not ready.
 *              A category makes an expense (money out) or income (money in) on the account. A transfer
 *              moves the money between the account and the one picked, in the statement's direction:
 *              out — from the account to it, in — from it to the account. One currency on both sides,
 *              so no received amount: as for a new transfer row in the workbench, it is the amount.
 *              A transfer comes only from the user's own decision — a pick, or a rule they saved;
 *              history and the defaults never name one (see `planNewRow`).
 *              A row standing in for a break of the chain (fills.ts) has a note of ours, the same for
 *              every such row and naming nothing: neither rules nor history speak for it.
 *   balance    the balance the bank states after the row goes along (a control figure of the ledger's
 *              own, `statedBalanceMinor`), except where the bank's order is not the order in time.
 *   edits      a matched row's moment or a decided amount, through the same rules as a cell edit
 *              (`checkValue`). Left out, counted by reason: a secret sealed for me, a row of a split or
 *              merge (it changes whole or not at all), a conflict (the row changed elsewhere and waits
 *              for a decision), a row staged for deletion, anything the rules refuse.
 */
import type { Account, Category } from '../../../../api/types';
import { dayKey } from '../../../../lib/dates';
import { effectiveOf, entryEquals, isConflict, normalize, savedOf, withPatch, type DraftState, type Entry, type Proposal } from '../../model/draft';
import { checkValue, type RulesContext } from '../../model/rules';
import type { NewValues, Patch, RowKey } from '../../model/types';
import { isFill } from './fills';
import type { TimeEdit } from './review';
import type { LiveRow } from './rows';
import { ruleTarget, type RuleIndex } from './rules';
import { noteKey, suggestable, suggestCategory, type CategoryIndex, type Kind } from './suggest';
import { categoryTarget, isTransferPartner, type Target } from './targets';

export type TargetFrom = 'row' | 'note' | 'rule' | 'history' | 'default';

export interface NewRowPlan {
  source: number;
  /** The direction of the money on the statement's account: 'expense' out, 'income' in. */
  kind: Kind;
  values: NewValues;
  /** What the row becomes (null: nothing usable — the row is not ready). */
  target: Target | null;
  /** Where the target came from (null with it). */
  from: TargetFrom | null;
  /** The saved rule that gave the target (only with `from: 'rule'`). */
  ruleId?: number;
}

/** The key of a target picked for every row of one direction and note. */
export const notePickKey = (kind: Kind, note: string) => `${kind}|${noteKey(note)}`;

export interface NewRowOptions {
  /** The statement's account. */
  account: Pick<Account, 'id' | 'ownerMemberId' | 'currency'>;
  myMemberId: number;
  isMember: (id: number) => boolean;
  index: CategoryIndex;
  category: (id: number | null | undefined) => Category | undefined;
  /** Any account by id (the other side of a transfer). */
  accountOf: (id: number | null | undefined) => Account | undefined;
  rowPicks: ReadonlyMap<number, Target>;
  notePicks: ReadonlyMap<string, Target>;
  /** The household's saved rules, indexed for this statement (rules.ts); none when absent. */
  rules?: Pick<RuleIndex, 'resolve'> | null;
  defaults: { expense: number | null; income: number | null };
  /** Rows whose stated balance is not the one at their time (review.ts); none when absent. */
  outOfTime?: ReadonlySet<number>;
}

/** The member a new row is written for: the account's owner while a member, else me. */
export function memberFor(account: Pick<Account, 'ownerMemberId'>, myMemberId: number, isMember: (id: number) => boolean): number {
  return account.ownerMemberId !== null && isMember(account.ownerMemberId) ? account.ownerMemberId : myMemberId;
}

export function planNewRow(row: LiveRow, o: NewRowOptions): NewRowPlan {
  const kind: Kind = row.delta < 0n ? 'expense' : 'income';
  // A pick made earlier may have gone stale (a category or an account archived since): it is passed
  // over like a target never given, and the next source speaks.
  const usable = (t: Target | null | undefined): t is Target =>
    !!t && (t.kind === 'category' ? suggestable(o.category(t.id), kind) : isTransferPartner(o.accountOf(t.accountId), o.account));
  // Only the user's own decision makes a transfer — a pick, or a rule they saved (the index gives only
  // rules usable on this statement, a transfer rule only on its own account's); history and the
  // defaults name categories. A bank's note for a card move is the name of a payment service, not of
  // the account the money went to, so any guess would move money between the household's accounts
  // without anyone having said so.
  // Our own note on a row standing in for a break says nothing of the operation: a rule meant for the
  // bank's notes, or the category the last such row was given, would be a guess passed for an answer.
  const banks = !isFill(row.source);
  const rule = banks && row.note && o.rules ? o.rules.resolve(kind, row.note) : null;
  const history = banks ? suggestCategory(o.index, kind, row.note) : null;
  const fallback = o.defaults[kind];
  const sources: [TargetFrom, Target | null | undefined][] = [
    ['row', o.rowPicks.get(row.source)],
    ['note', row.note ? o.notePicks.get(notePickKey(kind, row.note)) : undefined],
    ['rule', rule ? ruleTarget(rule) : null],
    ['history', history !== null ? categoryTarget(history) : null],
    ['default', fallback !== null ? categoryTarget(fallback) : null],
  ];
  const found = sources.find(([, t]) => usable(t));
  const target = found?.[1] ?? null;
  const from = found?.[0] ?? null;

  const amount = row.delta < 0n ? -row.delta : row.delta;
  const common = {
    amountMinor: Number(amount),
    occurredAt: new Date(row.at).toISOString(),
    memberId: memberFor(o.account, o.myMemberId, o.isMember),
    note: row.note,
  };
  const stated = row.balance === null || o.outOfTime?.has(row.source) ? null : Number(row.balance);
  let values: NewValues;
  if (target?.kind === 'transfer') {
    const out = kind === 'expense';
    values = {
      type: 'transfer',
      ...common,
      accountId: out ? o.account.id : target.accountId,
      toAccountId: out ? target.accountId : o.account.id,
      ...(stated !== null
        ? out
          ? { statedBalanceMinor: stated, statedBalanceSource: 'bank' as const }
          : { toStatedBalanceMinor: stated, statedBalanceSource: 'bank' as const }
        : {}),
    };
  } else {
    values = {
      type: kind,
      ...common,
      accountId: o.account.id,
      ...(target ? { categoryId: target.id } : {}),
      ...(stated !== null ? { statedBalanceMinor: stated, statedBalanceSource: 'bank' as const } : {}),
    };
  }
  return { source: row.source, kind, values, target, from, ...(from === 'rule' && rule ? { ruleId: rule.id } : {}) };
}

export type EditSkip = 'sealed' | 'bundled' | 'conflict' | 'deleted' | 'refused';

export interface EditBuilt {
  proposal: Proposal | null;
  applied: number;
  /** The rows the proposal changes. */
  keys: RowKey[];
  skipped: Partial<Record<EditSkip, number>>;
}

export type StatementEdit = TimeEdit | { key: RowKey; amountMinor: number };

/** The edits as one command ('bulk'); rows already holding the value are neither applied nor skipped. */
export function buildStatementEdits(state: DraftState, edits: readonly StatementEdit[], ctx: RulesContext): EditBuilt {
  const changes: { key: RowKey; after: Entry | null }[] = [];
  const skipped: Partial<Record<EditSkip, number>> = {};
  const skip = (reason: EditSkip) => {
    skipped[reason] = (skipped[reason] ?? 0) + 1;
  };
  for (const edit of edits) {
    const { key } = edit;
    const tx = effectiveOf(state, key, ctx);
    if (!tx) continue;
    const entry = state.entries.get(key) ?? null;
    if (entry?.kind === 'server' && entry.deleted) {
      skip('deleted');
      continue;
    }
    if (entry?.bundle) {
      skip('bundled');
      continue;
    }
    if (isConflict(entry, state.server)) {
      skip('conflict');
      continue;
    }
    const saved = savedOf(state, key);
    let patch: Patch;
    if ('amountMinor' in edit) {
      const result = checkValue(tx, saved, 'amount', edit.amountMinor, ctx);
      if (!result.ok) {
        skip(result.error === 'sealed' ? 'sealed' : 'refused');
        continue;
      }
      patch = result.patch;
    } else {
      const day = 'day' in edit ? edit.day : dayKey(edit.occurredAt, ctx.timezone);
      const result = checkValue(tx, saved, 'date', day, ctx);
      if (!result.ok) {
        skip(result.error === 'sealed' ? 'sealed' : 'refused');
        continue;
      }
      if ('occurredAt' in edit && Date.parse(edit.occurredAt) > ctx.now().getTime() + 24 * 3600_000) {
        skip('refused');
        continue;
      }
      patch = 'occurredAt' in edit ? { occurredAt: edit.occurredAt } : result.patch;
    }
    const after = normalize(withPatch(state, key, patch), state.server);
    if (entryEquals(entry, after)) continue;
    changes.push({ key, after });
  }
  return { proposal: changes.length > 0 ? { kind: 'bulk', changes } : null, applied: changes.length, keys: changes.map((c) => c.key), skipped };
}
