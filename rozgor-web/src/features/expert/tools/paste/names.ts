/**
 * Pasted names → ids: accounts, categories, members. Case, apostrophe spelling (ʻ ' ` ’ ‘), spaces and
 * the separator between a name and its owner or parent are ignored, so "Naqd pul · Jasur",
 * "naqd pul - jasur", "Naqd pul (Jasur)" and, last of all, "Naqd pul Jasur" find Jasur's wallet. A name that fits more than one
 * (every member's wallet is "Naqd pul") is ambiguous and never picked: the user picks.
 *
 * Accounts: by the grid's label ("name · owner") or the bare name. Categories: by "parent · child",
 * or the bare name within the row's kind; the "Sirli xarajat" system category is never found.
 * Archived accounts and categories are found, but refused (new rows never use them).
 */
import type { Account, Category, Member } from '../../../../api/types';
import { normName } from './cells';

export type NameError = 'unknown' | 'ambiguous' | 'archived';
export type NameResult = { ok: true; id: number } | { ok: false; error: NameError };

const SECRET_KEY = 'secret';

/** A normalised name with the name/owner separator turned into a plain space. */
const loose = (key: string) => key.replaceAll(' · ', ' ');

function bucket<T>(map: Map<string, T[]>, key: string, value: T) {
  if (!key) return;
  const list = map.get(key);
  if (!list) map.set(key, [value]);
  else if (!list.includes(value)) list.push(value);
}

function decide<T extends { id: number; archived?: boolean }>(found: readonly T[] | undefined): NameResult {
  if (!found || found.length === 0) return { ok: false, error: 'unknown' };
  const active = found.filter((x) => !x.archived);
  if (active.length === 1) return { ok: true, id: active[0]!.id };
  if (active.length > 1) return { ok: false, error: 'ambiguous' };
  return { ok: false, error: found.length === 1 ? 'archived' : 'ambiguous' };
}

export interface NameIndex {
  account: (text: string) => NameResult;
  /** `kind`: the row's kind (only categories of that kind are found). */
  category: (text: string, kind: 'expense' | 'income') => NameResult;
  member: (text: string) => NameResult;
}

export function createNameIndex(accounts: readonly Account[], categories: readonly Category[], members: readonly Member[]): NameIndex {
  const memberName = (id: number | null) => (id === null ? null : (members.find((m) => m.id === id)?.displayName ?? null));
  const byLabel = new Map<string, Account[]>();
  const byName = new Map<string, Account[]>();
  // "Naqd pul Jasur" (no separator at all) is tried last, against the label with its separator dropped.
  const byLoose = new Map<string, Account[]>();
  for (const a of accounts) {
    const owner = memberName(a.ownerMemberId);
    const label = normName(owner ? `${a.name} · ${owner}` : a.name);
    bucket(byName, normName(a.name), a);
    bucket(byLabel, label, a);
    bucket(byLoose, loose(label), a);
  }
  const catFull = new Map<string, Category[]>();
  const catName = new Map<string, Category[]>();
  const catLoose = new Map<string, Category[]>();
  const byId = new Map(categories.map((c) => [c.id, c] as const));
  for (const c of categories) {
    if (c.systemKey === SECRET_KEY) continue;
    const parent = c.parentId !== null ? byId.get(c.parentId) : undefined;
    bucket(catName, normName(c.name), c);
    if (parent) {
      const full = normName(`${parent.name} · ${c.name}`);
      bucket(catFull, full, c);
      bucket(catLoose, loose(full), c);
    }
  }
  const memberIndex = new Map<string, Member[]>();
  for (const m of members) bucket(memberIndex, normName(m.displayName), m);

  return {
    account: (text) => {
      const key = normName(text);
      if (byLabel.has(key)) return decide(byLabel.get(key));
      if (byName.has(key)) return decide(byName.get(key));
      return decide(byLoose.get(loose(key)));
    },
    category: (text, kind) => {
      const key = normName(text);
      const ofKind = (list: readonly Category[] | undefined) => list?.filter((c) => c.kind === kind);
      const full = ofKind(catFull.get(key));
      if (full && full.length > 0) return decide(full);
      const bare = ofKind(catName.get(key));
      if (bare && bare.length > 0) return decide(bare);
      return decide(ofKind(catLoose.get(loose(key))));
    },
    member: (text) => decide(memberIndex.get(normName(text))),
  };
}
