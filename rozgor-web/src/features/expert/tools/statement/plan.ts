/**
 * "Bank koʻchirmasi", what the review turns into: draft rows and draft edits. Pure; nothing here
 * writes — the screen applies each result as one command (one undo), and «Saqlash» sends it.
 *
 *   new rows   one expense (money out) or income (money in) per statement row still checked: the
 *              account, the statement's amount, moment and note; the member who owns the account
 *              (when still a member), else me. The category: one picked for the row, else one picked
 *              for every row with this note, else history (suggest.ts), else the default for the
 *              type; a row with none is not ready.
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
import type { TimeEdit } from './review';
import type { LiveRow } from './rows';
import { noteKey, suggestable, suggestCategory, type CategoryIndex, type Kind } from './suggest';

export type CategoryFrom = 'row' | 'note' | 'history' | 'default';

export interface NewRowPlan {
  source: number;
  kind: Kind;
  values: NewValues;
  /** Where the category came from (null: none — the row is not ready). */
  from: CategoryFrom | null;
}

/** The key of a category picked for every row of one kind and note. */
export const notePickKey = (kind: Kind, note: string) => `${kind}|${noteKey(note)}`;

export interface NewRowOptions {
  account: Pick<Account, 'id' | 'ownerMemberId'>;
  myMemberId: number;
  isMember: (id: number) => boolean;
  index: CategoryIndex;
  category: (id: number | null | undefined) => Category | undefined;
  rowPicks: ReadonlyMap<number, number>;
  notePicks: ReadonlyMap<string, number>;
  defaults: { expense: number | null; income: number | null };
}

/** The member a new row is written for: the account's owner while a member, else me. */
export function memberFor(account: Pick<Account, 'ownerMemberId'>, myMemberId: number, isMember: (id: number) => boolean): number {
  return account.ownerMemberId !== null && isMember(account.ownerMemberId) ? account.ownerMemberId : myMemberId;
}

export function planNewRow(row: LiveRow, o: NewRowOptions): NewRowPlan {
  const kind: Kind = row.delta < 0n ? 'expense' : 'income';
  const usable = (id: number | null | undefined): id is number => id !== null && id !== undefined && suggestable(o.category(id), kind);
  let categoryId: number | null = null;
  let from: CategoryFrom | null = null;
  const picked = o.rowPicks.get(row.source);
  const forNote = row.note ? o.notePicks.get(notePickKey(kind, row.note)) : undefined;
  const history = suggestCategory(o.index, kind, row.note);
  const fallback = o.defaults[kind];
  if (usable(picked)) [categoryId, from] = [picked, 'row'];
  else if (usable(forNote)) [categoryId, from] = [forNote, 'note'];
  else if (usable(history)) [categoryId, from] = [history, 'history'];
  else if (usable(fallback)) [categoryId, from] = [fallback, 'default'];
  const amount = row.delta < 0n ? -row.delta : row.delta;
  const values: NewValues = {
    type: kind,
    amountMinor: Number(amount),
    accountId: o.account.id,
    occurredAt: new Date(row.at).toISOString(),
    memberId: memberFor(o.account, o.myMemberId, o.isMember),
    note: row.note,
    ...(categoryId !== null ? { categoryId } : {}),
  };
  return { source: row.source, kind, values, from };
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
