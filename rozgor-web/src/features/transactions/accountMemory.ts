import type { Account } from '../../api/types';
import { STORAGE_KEYS, storageGet, storageSet } from '../../lib/storage';
import type { EntryType } from './form';

/** Which account to preselect, per household and per transaction type (localStorage, best-effort). */
export type AccountSlot = EntryType | 'transferTo';

function key(hid: number, slot: AccountSlot) {
  return `${STORAGE_KEYS.lastAccountPrefix}${hid}.${slot}`;
}

export function rememberAccount(hid: number, slot: AccountSlot, accountId: number): void {
  storageSet('local', key(hid, slot), String(accountId));
}

/** The account last used for this type, or a sensible default: my cash, then mine, then shared. */
export function defaultAccountId(
  hid: number,
  slot: AccountSlot,
  accounts: readonly Account[],
  myMemberId: number,
  exclude?: number | null,
): number | null {
  const active = accounts.filter((a) => !a.archived && a.id !== exclude);
  const stored = Number(storageGet('local', key(hid, slot)));
  if (active.some((a) => a.id === stored)) return stored;
  if (slot === 'transferTo') return null;
  const mine = active.filter((a) => a.ownerMemberId === myMemberId);
  return (mine.find((a) => a.type === 'cash') ?? mine[0] ?? active.find((a) => a.ownerMemberId === null) ?? active[0])?.id ?? null;
}
