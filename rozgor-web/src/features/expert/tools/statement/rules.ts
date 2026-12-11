/**
 * "Izoh qoidalari": decisions about statement rows the user saved on the server ("a row of this
 * direction whose note is this becomes this category / a transfer with this account"). The server
 * keeps and checks them; matching them with a statement's rows is done here, in the client. Pure.
 * A rule never writes anything: what it gives is a target for a draft row, like a pick (plan.ts).
 *
 *   key        a rule's text is compared the way notes are compared for history (`noteKey`: case,
 *              apostrophes, digits and signs ignored) — on both sides. The server only trims and
 *              collapses spaces; its idea of "the same rule" (case and spaces aside) is finer than this
 *              key, so the client de-duplicates by key itself (`sameRule`).
 *   match      `exact`: the row's key equals the rule's (never an empty key); `contains`: the row's key
 *              holds the rule's, which has at least CONTAINS_MIN characters (shorter text would match
 *              almost every note).
 *   usable     a rule speaks for a row only when its target may be taken now, by the predicates the
 *              planner uses for picks: a category that `suggestable` allows for the direction; a
 *              transfer with an account `isTransferPartner` allows for the statement's account — and
 *              only on that account's statement (the other side of a transfer depends on which
 *              account's statement it is). An unusable rule is passed over as if it did not exist.
 *   precedence several usable rules may match one row; one wins, always the same: `exact` before
 *              `contains`; then a rule of this account before an any-account rule; then the longer
 *              key; then the lower id (the older rule).
 *   index      statements run to 20 000 rows and a household to 500 rules: the rules are indexed once
 *              per list (exact ones by direction and key, `contains` ones per direction in precedence
 *              order) and a row is resolved once per distinct direction and key.
 */
import type { Account, Category, StatementRule, StatementRuleInput, StatementRuleMatch, StatementRuleUpdate } from '../../../../api/types';
import { noteKey, suggestable, type Kind } from './suggest';
import { categoryTarget, isTransferPartner, sameTarget, transferTarget, type Target } from './targets';

/** What the model reads of a rule. */
export type RuleLike = Pick<StatementRule, 'id' | 'kind' | 'match' | 'text' | 'accountId' | 'categoryId' | 'transferAccountId'>;

/** The contract's limits (saveStatementRule). */
export const RULE_TEXT_MAX = 200;
export const RULES_MAX = 500;
/** A `contains` rule's key is at least this long (the server counts the text, the client the key). */
export const CONTAINS_MIN = 3;

export interface RuleLookups {
  category: (id: number | null | undefined) => Category | undefined;
  account: (id: number | null | undefined) => Account | undefined;
}

/** The statement's account, as far as rules care. */
export type StatementAccount = Pick<Account, 'id' | 'currency'>;

const length = (s: string) => [...s].length;

/** The text as the server stores it: no spaces at the edges, one space between words. */
export function ruleText(text: string): string {
  return text.trim().replace(/\s+/g, ' ');
}

/** The key a rule matches with. */
export const ruleKey = (rule: Pick<RuleLike, 'text'>): string => noteKey(rule.text);

/** Does a rule's key match a row's key? */
export function keyMatches(match: StatementRuleMatch, key: string, rowKey: string): boolean {
  if (!key) return false;
  return match === 'exact' ? rowKey === key : length(key) >= CONTAINS_MIN && rowKey.includes(key);
}

/** What a rule makes of a row (null: neither target — the server never stores such a rule). */
export function ruleTarget(rule: Pick<RuleLike, 'categoryId' | 'transferAccountId'>): Target | null {
  if (rule.categoryId !== null) return categoryTarget(rule.categoryId);
  if (rule.transferAccountId !== null) return transferTarget(rule.transferAccountId);
  return null;
}

/** May the rule speak for a row of this statement (its scope fits, its key can match, its target may be taken)? */
export function usableFor(rule: RuleLike, statement: StatementAccount, lookups: RuleLookups): boolean {
  if (rule.accountId !== null && rule.accountId !== statement.id) return false;
  const key = ruleKey(rule);
  if (!key || (rule.match === 'contains' && length(key) < CONTAINS_MIN)) return false;
  const target = ruleTarget(rule);
  if (!target) return false;
  if (target.kind === 'category') return suggestable(lookups.category(target.id), rule.kind);
  return rule.accountId === statement.id && isTransferPartner(lookups.account(target.accountId), statement);
}

export type RuleProblem =
  | 'no_key'
  | 'short_key'
  | 'no_target'
  | 'account_gone'
  | 'account_archived'
  | 'category_gone'
  | 'category_kind'
  | 'category_archived'
  | 'no_scope'
  | 'partner_gone'
  | 'partner_archived'
  | 'partner_self'
  | 'partner_currency';

/**
 * What keeps a rule from ever applying, whatever the statement (null: nothing — it applies wherever
 * its scope fits). The manager shows it; `usableFor` is the same judgement for one statement.
 */
export function ruleProblem(rule: RuleLike, lookups: RuleLookups): RuleProblem | null {
  const key = ruleKey(rule);
  if (!key) return 'no_key';
  if (rule.match === 'contains' && length(key) < CONTAINS_MIN) return 'short_key';
  const target = ruleTarget(rule);
  if (!target) return 'no_target';
  const scope = rule.accountId === null ? null : lookups.account(rule.accountId);
  if (rule.accountId !== null && !scope) return 'account_gone';
  if (scope?.archived) return 'account_archived';
  if (target.kind === 'category') {
    const category = lookups.category(target.id);
    if (!category) return 'category_gone';
    if (category.kind !== rule.kind || category.systemKey === 'secret') return 'category_kind';
    return category.archived ? 'category_archived' : null;
  }
  if (!scope) return 'no_scope';
  const partner = lookups.account(target.accountId);
  if (!partner) return 'partner_gone';
  if (partner.archived) return 'partner_archived';
  if (partner.id === scope.id) return 'partner_self';
  return partner.currency === scope.currency ? null : 'partner_currency';
}

interface Ranked {
  rule: RuleLike;
  key: string;
  /** The key's length in characters. */
  size: number;
}

const ranked = (rule: RuleLike): Ranked => {
  const key = ruleKey(rule);
  return { rule, key, size: length(key) };
};

/** Negative when `a` wins over `b` on a statement of this account. */
function compare(a: Ranked, b: Ranked, statementId: number): number {
  if (a.rule.match !== b.rule.match) return a.rule.match === 'exact' ? -1 : 1;
  const scopeA = a.rule.accountId === statementId ? 0 : 1;
  const scopeB = b.rule.accountId === statementId ? 0 : 1;
  if (scopeA !== scopeB) return scopeA - scopeB;
  if (a.size !== b.size) return b.size - a.size;
  return a.rule.id - b.rule.id;
}

export interface RuleIndex<R extends RuleLike = RuleLike> {
  /** The rule that wins a row of this direction and note (null: none). */
  resolve(kind: Kind, note: string): R | null;
  /** The same by the note's key (`noteKey`). */
  resolveKey(kind: Kind, key: string): R | null;
}

/** The usable rules of a statement, ready to resolve rows (build once per rules list and statement). */
export function buildRuleIndex<R extends RuleLike>(rules: readonly R[], statement: StatementAccount, lookups: RuleLookups): RuleIndex<R> {
  const exact = new Map<string, Ranked>();
  const contains: Record<Kind, Ranked[]> = { expense: [], income: [] };
  for (const rule of rules) {
    if (!usableFor(rule, statement, lookups)) continue;
    const r = ranked(rule);
    if (rule.match === 'contains') {
      contains[rule.kind].push(r);
      continue;
    }
    const slot = `${rule.kind}|${r.key}`;
    const held = exact.get(slot);
    if (!held || compare(r, held, statement.id) < 0) exact.set(slot, r);
  }
  for (const list of Object.values(contains)) list.sort((a, b) => compare(a, b, statement.id));

  const memo = new Map<string, R | null>();
  const keys = new Map<string, string>();
  const resolveKey = (kind: Kind, key: string): R | null => {
    if (!key) return null;
    const slot = `${kind}|${key}`;
    const known = memo.get(slot);
    if (known !== undefined) return known;
    // An exact rule outranks every `contains` one; among those, the first in order wins.
    let found = (exact.get(slot)?.rule as R | undefined) ?? null;
    if (!found) found = (contains[kind].find((c) => key.includes(c.key))?.rule as R | undefined) ?? null;
    memo.set(slot, found);
    return found;
  };
  return {
    resolveKey,
    resolve(kind, note) {
      let key = keys.get(note);
      if (key === undefined) {
        key = noteKey(note);
        keys.set(note, key);
      }
      return resolveKey(kind, key);
    },
  };
}

/** The rule identical to this one by the client's key, if any (same scope, direction and match; the lowest id). */
export function sameRule<R extends RuleLike>(
  rules: readonly R[],
  probe: Pick<RuleLike, 'accountId' | 'kind' | 'match' | 'text'>,
  except: number | null = null,
): R | null {
  const key = noteKey(probe.text);
  if (!key) return null;
  let found: R | null = null;
  for (const rule of rules) {
    if (rule.id === except || rule.accountId !== probe.accountId || rule.kind !== probe.kind || rule.match !== probe.match) continue;
    if (ruleKey(rule) === key && (!found || rule.id < found.id)) found = rule;
  }
  return found;
}

// ── Writing ─────────────────────────────────────────────────────────────────

export type RuleWrite = { op: 'create'; body: StatementRuleInput } | { op: 'update'; id: number; body: StatementRuleUpdate };

const targetFields = (target: Target) => (target.kind === 'category' ? { categoryId: target.id } : { transferAccountId: target.accountId });

/**
 * «Qoida qilib saqlash» on a row: an `exact` rule of the row's direction and note that gives the
 * row's target — written so that it is the rule the row then follows.
 *
 *   transfer   scoped to the statement's account (the other side depends on it).
 *   category   for any account; but when this account already has its own rule of this key, that one
 *              outranks an any-account rule here, so it is the one changed.
 * A rule of the same key and scope is changed (its target replaced), never doubled.
 */
export function ruleFromRow(rules: readonly RuleLike[], row: { kind: Kind; note: string; target: Target; statementId: number }): RuleWrite {
  const text = ruleText(row.note);
  const probe = { kind: row.kind, match: 'exact' as const, text };
  const own = sameRule(rules, { ...probe, accountId: row.statementId });
  const existing = row.target.kind === 'transfer' ? own : (own ?? sameRule(rules, { ...probe, accountId: null }));
  if (existing) return { op: 'update', id: existing.id, body: targetFields(row.target) };
  const accountId = row.target.kind === 'transfer' ? row.statementId : null;
  return { op: 'create', body: { ...probe, accountId, ...targetFields(row.target) } };
}

/**
 * The dialog's own picks once a rule was saved from a row: a pick that only repeats the rule goes, so
 * the rows read «qoidadan»; a pick the user set to something else stays. A note pick of another target
 * keeps the row picks too (without them those rows would fall to it, away from what they show).
 */
export function picksAfterRule(
  picks: { rowPicks: ReadonlyMap<number, Target>; notePicks: ReadonlyMap<string, Target> },
  group: { pickKey: string; sources: readonly number[] },
  target: Target,
): { rowPicks: Map<number, Target>; notePicks: Map<string, Target> } {
  const rowPicks = new Map(picks.rowPicks);
  const notePicks = new Map(picks.notePicks);
  const note = notePicks.get(group.pickKey);
  if (note && !sameTarget(note, target)) return { rowPicks, notePicks };
  notePicks.delete(group.pickKey);
  for (const source of group.sources) if (sameTarget(rowPicks.get(source), target)) rowPicks.delete(source);
  return { rowPicks, notePicks };
}

// ── The editor ──────────────────────────────────────────────────────────────

export interface RuleDraft {
  kind: Kind;
  match: StatementRuleMatch;
  text: string;
  accountId: number | null;
  target: Target | null;
}

export type TextError = 'required' | 'no_key' | 'too_short' | 'too_long' | 'invalid';

export interface RuleErrors {
  text?: TextError;
  /** `required`: a transfer needs the account whose statement it is; `unusable`: that account is archived or gone. */
  accountId?: 'required' | 'unusable';
  /** `category`: a category that cannot be chosen for the direction; `partner`: no transfer with that account. */
  target?: 'required' | 'category' | 'partner';
}

// Control characters left after the spaces are collapsed (tabs and line breaks are spaces by then).
// eslint-disable-next-line no-control-regex
const CONTROL = /[\u0000-\u001f\u007f-\u009f]/;

/** The contract's checks, as far as the client can tell (empty: none fails). */
export function validateRule(draft: RuleDraft, lookups: RuleLookups): RuleErrors {
  const errors: RuleErrors = {};
  const text = ruleText(draft.text);
  const key = noteKey(text);
  if (!text) errors.text = 'required';
  else if (length(text) > RULE_TEXT_MAX) errors.text = 'too_long';
  else if (CONTROL.test(text)) errors.text = 'invalid';
  else if (!key) errors.text = 'no_key';
  else if (draft.match === 'contains' && length(key) < CONTAINS_MIN) errors.text = 'too_short';

  const scope = draft.accountId === null ? null : lookups.account(draft.accountId);
  if (draft.accountId !== null && (!scope || scope.archived)) errors.accountId = 'unusable';
  const target = draft.target;
  if (!target) errors.target = 'required';
  else if (target.kind === 'category') {
    if (!suggestable(lookups.category(target.id), draft.kind)) errors.target = 'category';
  } else if (draft.accountId === null) errors.accountId = 'required';
  else if (scope && !isTransferPartner(lookups.account(target.accountId), scope)) errors.target = 'partner';
  return errors;
}

export const isValid = (errors: RuleErrors) => !errors.text && !errors.accountId && !errors.target;

/** The body of a new rule. */
export function ruleInput(draft: RuleDraft & { target: Target }): StatementRuleInput {
  return { kind: draft.kind, match: draft.match, text: ruleText(draft.text), accountId: draft.accountId, ...targetFields(draft.target) };
}

/** What an edit changes (null: nothing). `kind` is not among it: another direction is another rule. */
export function ruleUpdate(rule: RuleLike, draft: RuleDraft & { target: Target }): StatementRuleUpdate | null {
  const body: StatementRuleUpdate = {};
  const text = ruleText(draft.text);
  if (draft.match !== rule.match) body.match = draft.match;
  if (text !== rule.text) body.text = text;
  if (draft.accountId !== rule.accountId) body.accountId = draft.accountId;
  if (!sameTarget(ruleTarget(rule), draft.target)) Object.assign(body, targetFields(draft.target));
  return Object.keys(body).length > 0 ? body : null;
}

// ── The preview ─────────────────────────────────────────────────────────────

/** The statement's new rows with one direction and note key (rows without a key can match nothing). */
export interface NoteGroup {
  kind: Kind;
  key: string;
  /** The first row's note, as the bank wrote it. */
  note: string;
  count: number;
}

export function noteGroups(rows: Iterable<{ kind: Kind; note: string }>): NoteGroup[] {
  const groups = new Map<string, NoteGroup>();
  const keys = new Map<string, string>();
  for (const row of rows) {
    let key = keys.get(row.note);
    if (key === undefined) {
      key = noteKey(row.note);
      keys.set(row.note, key);
    }
    if (!key) continue;
    const slot = `${row.kind}|${key}`;
    const group = groups.get(slot);
    if (group) group.count++;
    else groups.set(slot, { kind: row.kind, key, note: row.note, count: 1 });
  }
  return [...groups.values()];
}

export interface RulePreview {
  /** New rows of this statement the rule's text, direction and scope match. */
  matched: number;
  /** Of those, rows another rule wins. */
  taken: number;
  /** Up to three of the notes matched (distinct). */
  samples: string[];
}

export const PREVIEW_SAMPLES = 3;

/**
 * What a rule being written would do to this statement's new rows, recomputed as the user types:
 * how many rows its text matches here and how many of them another rule (`others`: the index of the
 * other rules) would still win. The target does not take part — it only says what the rows become.
 */
export function previewRule(
  draft: Pick<RuleDraft, 'kind' | 'match' | 'text' | 'accountId'> & { id: number | null },
  groups: readonly NoteGroup[],
  statementId: number,
  others: RuleIndex,
): RulePreview {
  const out: RulePreview = { matched: 0, taken: 0, samples: [] };
  if (draft.accountId !== null && draft.accountId !== statementId) return out;
  const me: Ranked = ranked({ id: draft.id ?? Number.MAX_SAFE_INTEGER, kind: draft.kind, match: draft.match, text: draft.text, accountId: draft.accountId, categoryId: null, transferAccountId: null });
  for (const g of groups) {
    if (g.kind !== draft.kind || !keyMatches(draft.match, me.key, g.key)) continue;
    out.matched += g.count;
    if (out.samples.length < PREVIEW_SAMPLES) out.samples.push(g.note);
    const other = others.resolveKey(g.kind, g.key);
    if (other && compare(ranked(other), me, statementId) < 0) out.taken += g.count;
  }
  return out;
}
