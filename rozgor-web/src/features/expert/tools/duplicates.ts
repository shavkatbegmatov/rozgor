/**
 * "Dublikatlar": rows that look entered twice. Pure; works on the grid's rows as they are now (the
 * draft included, rows staged for deletion left out).
 *
 * Group     same type, currency and amount, the same account (unless "hisobga qaramaslik"), the same
 *           destination for a transfer, the same category if asked, and the same local day — or,
 *           with the ±1 day window, a day and the next one (counted from the group's earliest day,
 *           so a daily habit never chains into one long group). A transfer fee (a row with
 *           `relatedId`) is never a candidate: it is written and deleted with its transfer, so two
 *           equal transfers' equal fees are not a duplicate, and deleting one alone would orphan it.
 * Strength  strong: two of them have the same (non-empty) note, or one came from the bot and one
 *           from the app within 30 minutes of each other (the bank message forwarded after typing
 *           it in). Weak: only the amount, day and account agree.
 * Keeper    the row to keep: a locked row if there is one; else the one with links (debt, utility,
 *           recurring, receipt, transfer fee, confirmation), then a receipt, then a note; then a
 *           saved row before a draft one, the oldest by `createdAt`, the smallest id.
 * Locked    a secret sealed for me, or a row in conflict: shown, never proposed for deletion.
 */
import { dayKey, shiftDay, timeOfDay } from '../../../lib/dates';
import type { GridRow } from '../model/draft';
import { isSealed } from '../model/rules';
import type { RowKey } from '../model/types';
import { normName } from './paste/cells';

export interface DupOptions {
  /** 0: the same day; 1: a day and the next. */
  window: 0 | 1;
  sameCategory: boolean;
  ignoreAccount: boolean;
}

export const DEFAULT_DUP_OPTIONS: DupOptions = { window: 0, sameCategory: false, ignoreAccount: false };

export type DupReason = { kind: 'same_note' } | { kind: 'bot_and_app'; minutes: number } | { kind: 'basics' };

/** What can differ between the rows of a group (shown side by side). */
export type DupField = 'date' | 'time' | 'category' | 'account' | 'toAccount' | 'member' | 'note' | 'source' | 'createdBy';
export const DUP_FIELDS: readonly DupField[] = ['date', 'time', 'category', 'account', 'toAccount', 'member', 'note', 'source', 'createdBy'];

export interface DupGroup {
  /** The group's rows joined: a dismissal holds while the group stays the same. */
  id: string;
  /** In time order. */
  keys: RowKey[];
  strong: boolean;
  reasons: DupReason[];
  keeper: RowKey;
  /** Rows a "keep one" stages for deletion: all but the keeper and the locked ones. */
  removable: RowKey[];
  locked: RowKey[];
  differs: DupField[];
}

export interface DupContext {
  timezone: string;
  myMemberId: number;
}

const BOT_APP_MINUTES = 30;

const hasLinks = (r: GridRow) =>
  r.tx.debtId !== null || r.tx.utilityServiceId !== null || r.tx.recurringRuleId !== null || r.tx.receiptRef !== null || r.tx.relatedId !== null || r.tx.confirmStatus !== 'none';

export const isLockedForDedupe = (r: GridRow, myMemberId: number) => isSealed(r.tx, myMemberId) || r.conflict;

function fieldValue(r: GridRow, f: DupField, tz: string): string | number | null {
  const tx = r.tx;
  switch (f) {
    case 'date':
      return dayKey(tx.occurredAt, tz);
    case 'time':
      return timeOfDay(tx.occurredAt, tz);
    case 'category':
      return tx.categoryId;
    case 'account':
      return tx.accountId;
    case 'toAccount':
      return tx.toAccountId;
    case 'member':
      return tx.memberId;
    case 'note':
      return normName(tx.note);
    case 'source':
      return tx.source;
    case 'createdBy':
      return tx.createdBy;
  }
}

function keeperOf(rows: readonly GridRow[], myMemberId: number): GridRow {
  const score = (r: GridRow) => (isLockedForDedupe(r, myMemberId) ? 100 : 0) + (hasLinks(r) ? 4 : 0) + (r.tx.receiptRef !== null ? 2 : 0) + (r.tx.note.trim() ? 1 : 0);
  return [...rows].sort(
    (a, b) =>
      score(b) - score(a) ||
      Number(a.isNew) - Number(b.isNew) ||
      Date.parse(a.tx.createdAt) - Date.parse(b.tx.createdAt) ||
      (a.id ?? Number.MAX_SAFE_INTEGER) - (b.id ?? Number.MAX_SAFE_INTEGER) ||
      a.key.localeCompare(b.key),
  )[0]!;
}

function reasonsOf(rows: readonly GridRow[]): DupReason[] {
  const reasons: DupReason[] = [];
  const notes = rows.map((r) => normName(r.tx.note)).filter(Boolean);
  if (new Set(notes).size < notes.length) reasons.push({ kind: 'same_note' });
  let closest: number | null = null;
  for (const a of rows) {
    if (a.tx.source !== 'bot') continue;
    for (const b of rows) {
      if (b.tx.source !== 'app') continue;
      const minutes = Math.round(Math.abs(Date.parse(a.tx.occurredAt) - Date.parse(b.tx.occurredAt)) / 60_000);
      if (minutes <= BOT_APP_MINUTES && (closest === null || minutes < closest)) closest = minutes;
    }
  }
  if (closest !== null) reasons.push({ kind: 'bot_and_app', minutes: closest });
  return reasons.length > 0 ? reasons : [{ kind: 'basics' }];
}

export function findDuplicates(rows: readonly GridRow[], options: DupOptions, ctx: DupContext, dismissed: ReadonlySet<string> = new Set()): DupGroup[] {
  const buckets = new Map<string, { row: GridRow; day: string }[]>();
  for (const row of rows) {
    if (row.deleted || row.cascade || row.tx.amountMinor === 0 || row.tx.relatedId !== null) continue;
    const tx = row.tx;
    const key = [
      tx.type,
      tx.currency,
      tx.amountMinor,
      options.ignoreAccount ? '' : tx.accountId,
      tx.type === 'transfer' ? tx.toAccountId : '',
      options.sameCategory ? tx.categoryId : '',
    ].join('|');
    const list = buckets.get(key) ?? [];
    list.push({ row, day: dayKey(tx.occurredAt, ctx.timezone) });
    buckets.set(key, list);
  }
  const groups: DupGroup[] = [];
  for (const list of buckets.values()) {
    if (list.length < 2) continue;
    list.sort((a, b) => (a.day < b.day ? -1 : a.day > b.day ? 1 : Date.parse(a.row.tx.occurredAt) - Date.parse(b.row.tx.occurredAt)));
    let i = 0;
    while (i < list.length) {
      const last = shiftDay(list[i]!.day, options.window);
      let j = i;
      while (j < list.length && list[j]!.day <= last) j++;
      if (j - i >= 2) {
        const members = list.slice(i, j).map((x) => x.row);
        const keys = members.map((r) => r.key);
        const id = [...keys].sort().join(',');
        if (!dismissed.has(id)) {
          const reasons = reasonsOf(members);
          const keeper = keeperOf(members, ctx.myMemberId);
          const locked = members.filter((r) => isLockedForDedupe(r, ctx.myMemberId)).map((r) => r.key);
          groups.push({
            id,
            keys,
            strong: reasons[0]!.kind !== 'basics',
            reasons,
            keeper: keeper.key,
            removable: keys.filter((k) => k !== keeper.key && !locked.includes(k)),
            locked,
            differs: DUP_FIELDS.filter((f) => new Set(members.map((r) => fieldValue(r, f, ctx.timezone))).size > 1),
          });
        }
      }
      i = j;
    }
  }
  const lastDay = (g: DupGroup, by: ReadonlyMap<RowKey, string>) => by.get(g.keys[g.keys.length - 1]!) ?? '';
  const dayOf = new Map<RowKey, string>();
  for (const list of buckets.values()) for (const x of list) dayOf.set(x.row.key, x.day);
  return groups.sort((a, b) => Number(b.strong) - Number(a.strong) || (lastDay(b, dayOf) > lastDay(a, dayOf) ? 1 : lastDay(b, dayOf) < lastDay(a, dayOf) ? -1 : 0));
}

/** The rows "keep this one" stages for deletion (a locked row is never among them). */
export function keepOnly(group: DupGroup, keeper: RowKey): RowKey[] {
  return group.keys.filter((k) => k !== keeper && !group.locked.includes(k));
}
