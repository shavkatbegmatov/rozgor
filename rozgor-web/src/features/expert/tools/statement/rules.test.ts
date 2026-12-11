import { describe, expect, it, vi } from 'vitest';
import type { StatementRule } from '../../../../api/types';
import { accounts, categories } from '../../model/testkit';
import {
  buildRuleIndex,
  CONTAINS_MIN,
  isValid,
  keyMatches,
  noteGroups,
  picksAfterRule,
  previewRule,
  ruleFromRow,
  ruleInput,
  ruleProblem,
  ruleTarget,
  ruleText,
  ruleUpdate,
  sameRule,
  usableFor,
  validateRule,
  type RuleDraft,
} from './rules';
import { notePickKey } from './plan';
import { categoryTarget as cat, transferTarget as move } from './targets';

// The statement is of the card (account 2, UZS). Naqd (1) is its one transfer partner: Dollar (3) is
// in another currency, Eski karta (4) is archived. Categories: 10, 11, 12 expense; 13 archived; 20
// income; 30 the secret one.
const lookups = {
  category: (id: number | null | undefined) => categories.find((c) => c.id === id),
  account: (id: number | null | undefined) => accounts.find((a) => a.id === id),
};
const card = { id: 2, currency: 'UZS' };

let nextId = 1;
function rule(patch: Partial<StatementRule>): StatementRule {
  return {
    id: nextId++,
    kind: 'expense',
    match: 'exact',
    text: 'Korzinka',
    accountId: null,
    categoryId: 10,
    transferAccountId: null,
    createdAt: '2026-11-01T00:00:00Z',
    updatedAt: '2026-11-01T00:00:00Z',
    ...patch,
  };
}

describe('matching', () => {
  it('compares keys the way notes are compared: case, digits and signs aside', () => {
    expect(ruleText('  Click   P2P \t to  ')).toBe('Click P2P to');
    const index = buildRuleIndex([rule({ id: 1, text: 'KORZINKA' })], card, lookups);
    expect(index.resolve('expense', 'Korzinka #1234')?.id).toBe(1);
    expect(index.resolve('expense', 'korzinka')?.id).toBe(1);
    expect(index.resolve('expense', 'Korzinka Chilonzor')).toBeNull();
    // Another direction is another rule.
    expect(index.resolve('income', 'Korzinka')).toBeNull();
  });

  it('`contains`: the rule’s key inside the note’s, at least three characters', () => {
    expect(keyMatches('contains', 'click', 'oplata click uz')).toBe(true);
    expect(keyMatches('contains', 'ab', 'abc')).toBe(false);
    expect(keyMatches('exact', '', '')).toBe(false);
    expect(CONTAINS_MIN).toBe(3);
    const index = buildRuleIndex([rule({ id: 1, match: 'contains', text: 'click' })], card, lookups);
    expect(index.resolve('expense', 'Oplata CLICK 99')?.id).toBe(1);
    expect(index.resolve('expense', 'Payme')).toBeNull();
    // An empty note matches nothing — not even a rule whose key is a substring of everything.
    expect(index.resolve('expense', '')).toBeNull();
    expect(index.resolve('expense', '1234 #')).toBeNull();
  });

  it('a rule of another account does not speak on this account’s statement', () => {
    const index = buildRuleIndex([rule({ id: 1, accountId: 1 })], card, lookups);
    expect(index.resolve('expense', 'Korzinka')).toBeNull();
    expect(buildRuleIndex([rule({ id: 1, accountId: 2 })], card, lookups).resolve('expense', 'Korzinka')?.id).toBe(1);
  });
});

describe('usable', () => {
  it('a category the planner may choose for the direction', () => {
    expect(usableFor(rule({ categoryId: 11 }), card, lookups)).toBe(true);
    // Archived, of the other direction, the secret one, gone.
    for (const categoryId of [13, 20, 30, 99]) expect(usableFor(rule({ categoryId }), card, lookups)).toBe(false);
    expect(usableFor(rule({ kind: 'income', categoryId: 20 }), card, lookups)).toBe(true);
  });

  it('a transfer only on its own account’s statement, with a partner of it', () => {
    const transfer = (accountId: number | null, transferAccountId: number) => rule({ accountId, categoryId: null, transferAccountId });
    expect(usableFor(transfer(2, 1), card, lookups)).toBe(true);
    // Archived, another currency, the account itself, gone.
    for (const id of [4, 3, 2, 99]) expect(usableFor(transfer(2, id), card, lookups)).toBe(false);
    // Saved on Naqd (with the card as partner): not on the card's statement.
    expect(usableFor(transfer(1, 2), card, lookups)).toBe(false);
    // Without a scope (the server never stores one): never.
    expect(usableFor(transfer(null, 1), card, lookups)).toBe(false);
  });

  it('unusable rules are passed over: the next one wins', () => {
    const index = buildRuleIndex([rule({ id: 1, categoryId: 13 }), rule({ id: 2, match: 'contains', text: 'korz', categoryId: 12 })], card, lookups);
    expect(index.resolve('expense', 'Korzinka')?.id).toBe(2);
  });

  it('what keeps a rule from applying anywhere', () => {
    expect(ruleProblem(rule({}), lookups)).toBeNull();
    expect(ruleProblem(rule({ text: '123' }), lookups)).toBe('no_key');
    expect(ruleProblem(rule({ match: 'contains', text: 'ab 1' }), lookups)).toBe('short_key');
    expect(ruleProblem(rule({ categoryId: 13 }), lookups)).toBe('category_archived');
    expect(ruleProblem(rule({ categoryId: 20 }), lookups)).toBe('category_kind');
    expect(ruleProblem(rule({ categoryId: 30 }), lookups)).toBe('category_kind');
    expect(ruleProblem(rule({ categoryId: 99 }), lookups)).toBe('category_gone');
    expect(ruleProblem(rule({ accountId: 4 }), lookups)).toBe('account_archived');
    expect(ruleProblem(rule({ accountId: 99 }), lookups)).toBe('account_gone');
    const transfer = (accountId: number | null, transferAccountId: number) => rule({ accountId, categoryId: null, transferAccountId });
    expect(ruleProblem(transfer(2, 1), lookups)).toBeNull();
    expect(ruleProblem(transfer(2, 4), lookups)).toBe('partner_archived');
    expect(ruleProblem(transfer(2, 3), lookups)).toBe('partner_currency');
    expect(ruleProblem(transfer(2, 2), lookups)).toBe('partner_self');
    expect(ruleProblem(transfer(2, 99), lookups)).toBe('partner_gone');
    expect(ruleProblem(transfer(null, 1), lookups)).toBe('no_scope');
    expect(ruleProblem(rule({ categoryId: null }), lookups)).toBe('no_target');
  });
});

describe('precedence', () => {
  const winner = (rules: StatementRule[], note: string) => buildRuleIndex(rules, card, lookups).resolve('expense', note)?.id;

  it('`exact` before `contains`', () => {
    expect(winner([rule({ id: 1, match: 'contains', text: 'korzinka', accountId: 2 }), rule({ id: 2, text: 'Korzinka' })], 'Korzinka')).toBe(2);
  });

  it('then this account’s rule before an any-account one', () => {
    expect(winner([rule({ id: 1, text: 'Korzinka' }), rule({ id: 2, text: 'korzinka', accountId: 2, categoryId: 12 })], 'Korzinka')).toBe(2);
    expect(winner([rule({ id: 1, match: 'contains', text: 'korzinka mega' }), rule({ id: 2, match: 'contains', text: 'korz', accountId: 2 })], 'Korzinka Mega')).toBe(2);
  });

  it('then the longer key', () => {
    expect(winner([rule({ id: 1, match: 'contains', text: 'korz' }), rule({ id: 2, match: 'contains', text: 'korzinka' })], 'Korzinka Mega')).toBe(2);
  });

  it('then the lower id', () => {
    // Two rules with one key (the server tells them apart by case or spacing, the client does not).
    expect(winner([rule({ id: 5, text: 'Korzinka' }), rule({ id: 3, text: 'KORZINKA', categoryId: 12 })], 'Korzinka')).toBe(3);
    expect(winner([rule({ id: 5, match: 'contains', text: 'click' }), rule({ id: 3, match: 'contains', text: 'payme' })], 'click payme')).toBe(3);
  });
});

describe('index', () => {
  it('resolves each distinct direction and key once and gives the same answer again', () => {
    const rules = [rule({ id: 1, match: 'contains', text: 'click' })];
    const index = buildRuleIndex(rules, card, lookups);
    const spy = vi.spyOn(String.prototype, 'includes');
    const first = index.resolve('expense', 'Click 1');
    const calls = spy.mock.calls.length;
    // The same key (digits aside) and the same note: from memory.
    expect(index.resolve('expense', 'Click 2')).toBe(first);
    expect(index.resolve('expense', 'Click 1')).toBe(first);
    expect(spy.mock.calls.length).toBe(calls);
    spy.mockRestore();
    expect(first?.id).toBe(1);
    // A miss is remembered too, and stays a miss.
    expect(index.resolve('expense', 'Payme')).toBeNull();
    expect(index.resolve('expense', 'Payme')).toBeNull();
    expect(index.resolve('income', 'Click 1')).toBeNull();
  });
});

describe('the same rule', () => {
  it('by scope, direction, match and key; the lowest id', () => {
    const rules = [rule({ id: 4, text: 'Korzinka' }), rule({ id: 2, text: 'KORZINKA 1' }), rule({ id: 3, text: 'Korzinka', accountId: 2 }), rule({ id: 1, text: 'Korzinka', match: 'contains' })];
    expect(sameRule(rules, { accountId: null, kind: 'expense', match: 'exact', text: ' korzinka ' })?.id).toBe(2);
    expect(sameRule(rules, { accountId: 2, kind: 'expense', match: 'exact', text: 'korzinka' })?.id).toBe(3);
    expect(sameRule(rules, { accountId: null, kind: 'income', match: 'exact', text: 'korzinka' })).toBeNull();
    expect(sameRule(rules, { accountId: null, kind: 'expense', match: 'exact', text: 'korzinka' }, 2)?.id).toBe(4);
    expect(sameRule(rules, { accountId: null, kind: 'expense', match: 'exact', text: '12' })).toBeNull();
  });
});

describe('saving from a row', () => {
  it('a category: an any-account `exact` rule, or the same one changed', () => {
    expect(ruleFromRow([], { kind: 'expense', note: '  Korzinka  9 ', target: cat(11), statementId: 2 })).toEqual({
      op: 'create',
      body: { kind: 'expense', match: 'exact', text: 'Korzinka 9', accountId: null, categoryId: 11 },
    });
    expect(ruleFromRow([rule({ id: 8, text: 'KORZINKA' })], { kind: 'expense', note: 'Korzinka', target: cat(11), statementId: 2 })).toEqual({ op: 'update', id: 8, body: { categoryId: 11 } });
    // This account's own rule outranks an any-account one here: that is the one changed.
    const both = [rule({ id: 8, text: 'Korzinka' }), rule({ id: 9, text: 'Korzinka', accountId: 2 })];
    expect(ruleFromRow(both, { kind: 'expense', note: 'Korzinka', target: cat(12), statementId: 2 })).toEqual({ op: 'update', id: 9, body: { categoryId: 12 } });
  });

  it('a transfer: scoped to the statement’s account', () => {
    expect(ruleFromRow([rule({ id: 8, text: 'P2P' })], { kind: 'expense', note: 'P2P', target: move(1), statementId: 2 })).toEqual({
      op: 'create',
      body: { kind: 'expense', match: 'exact', text: 'P2P', accountId: 2, transferAccountId: 1 },
    });
    expect(ruleFromRow([rule({ id: 9, text: 'P2P', accountId: 2 })], { kind: 'expense', note: 'P2P', target: move(1), statementId: 2 })).toEqual({ op: 'update', id: 9, body: { transferAccountId: 1 } });
  });

  it('then the picks that only repeat the rule go; others stay', () => {
    const key = notePickKey('expense', 'Click');
    const group = { pickKey: key, sources: [1, 2, 3] };
    const after = picksAfterRule({ rowPicks: new Map([[1, cat(12)], [2, cat(10)], [9, cat(12)]]), notePicks: new Map([[key, cat(12)]]) }, group, cat(12));
    expect([...after.notePicks]).toEqual([]);
    expect([...after.rowPicks]).toEqual([
      [2, cat(10)],
      [9, cat(12)],
    ]);
    // A note pick of something else stays — and so do the row picks (without them the rows would fall to it).
    const kept = picksAfterRule({ rowPicks: new Map([[1, cat(12)]]), notePicks: new Map([[key, cat(10)]]) }, group, cat(12));
    expect([...kept.notePicks]).toEqual([[key, cat(10)]]);
    expect([...kept.rowPicks]).toEqual([[1, cat(12)]]);
  });
});

describe('the editor', () => {
  const draft = (patch: Partial<RuleDraft>): RuleDraft => ({ kind: 'expense', match: 'exact', text: 'Korzinka', accountId: null, target: cat(10), ...patch });

  it('accepts a good rule', () => {
    expect(validateRule(draft({}), lookups)).toEqual({});
    expect(isValid(validateRule(draft({ accountId: 2, target: move(1) }), lookups))).toBe(true);
  });

  it('the text', () => {
    expect(validateRule(draft({ text: '   ' }), lookups).text).toBe('required');
    expect(validateRule(draft({ text: '12 #' }), lookups).text).toBe('no_key');
    expect(validateRule(draft({ text: 'ab', match: 'contains' }), lookups).text).toBe('too_short');
    expect(validateRule(draft({ text: 'ab', match: 'exact' }), lookups).text).toBeUndefined();
    expect(validateRule(draft({ text: 'x'.repeat(201) }), lookups).text).toBe('too_long');
    expect(validateRule(draft({ text: 'x'.repeat(200) }), lookups).text).toBeUndefined();
    expect(validateRule(draft({ text: 'a\u0007b' }), lookups).text).toBe('invalid');
    // Line breaks and tabs are spaces once collapsed.
    expect(validateRule(draft({ text: 'a\n\tb' }), lookups).text).toBeUndefined();
  });

  it('exactly one target; a transfer needs the account and a partner of it', () => {
    expect(validateRule(draft({ target: null }), lookups).target).toBe('required');
    expect(validateRule(draft({ target: cat(20) }), lookups).target).toBe('category');
    expect(validateRule(draft({ target: cat(13) }), lookups).target).toBe('category');
    expect(validateRule(draft({ target: move(1) }), lookups).accountId).toBe('required');
    expect(validateRule(draft({ accountId: 2, target: move(3) }), lookups).target).toBe('partner');
    expect(validateRule(draft({ accountId: 2, target: move(2) }), lookups).target).toBe('partner');
    expect(validateRule(draft({ accountId: 4 }), lookups).accountId).toBe('unusable');
  });

  it('writes a new rule whole and an edit as its changes', () => {
    expect(ruleInput({ ...draft({ text: ' A  b ' }), target: cat(10) })).toEqual({ kind: 'expense', match: 'exact', text: 'A b', accountId: null, categoryId: 10 });
    const saved = rule({ id: 4, text: 'Korzinka', categoryId: 10 });
    expect(ruleUpdate(saved, { ...draft({}), target: cat(10) })).toBeNull();
    expect(ruleUpdate(saved, { ...draft({ match: 'contains', text: 'korz' }), target: cat(10) })).toEqual({ match: 'contains', text: 'korz' });
    expect(ruleUpdate(saved, { ...draft({ accountId: 2 }), target: move(1) })).toEqual({ accountId: 2, transferAccountId: 1 });
    expect(ruleTarget(saved)).toEqual(cat(10));
  });
});

describe('the preview', () => {
  const rows = [
    { kind: 'expense' as const, note: 'Click Uzbekistan 1' },
    { kind: 'expense' as const, note: 'Click Uzbekistan 2' },
    { kind: 'expense' as const, note: 'Oplata CLICK' },
    { kind: 'expense' as const, note: 'Payme' },
    { kind: 'income' as const, note: 'Click Uzbekistan' },
    { kind: 'expense' as const, note: '' },
  ];
  const groups = noteGroups(rows);

  it('groups the rows by direction and key, first note kept', () => {
    expect(groups).toEqual([
      { kind: 'expense', key: 'click uzbekistan', note: 'Click Uzbekistan 1', count: 2 },
      { kind: 'expense', key: 'oplata click', note: 'Oplata CLICK', count: 1 },
      { kind: 'expense', key: 'payme', note: 'Payme', count: 1 },
      { kind: 'income', key: 'click uzbekistan', note: 'Click Uzbekistan', count: 1 },
    ]);
  });

  it('counts the rows a draft matches, those another rule wins, and samples', () => {
    const none = buildRuleIndex([], card, lookups);
    expect(previewRule({ id: null, kind: 'expense', match: 'exact', text: 'click uzbekistan', accountId: null }, groups, 2, none)).toEqual({ matched: 2, taken: 0, samples: ['Click Uzbekistan 1'] });
    expect(previewRule({ id: null, kind: 'expense', match: 'contains', text: 'click', accountId: null }, groups, 2, none)).toEqual({
      matched: 3,
      taken: 0,
      samples: ['Click Uzbekistan 1', 'Oplata CLICK'],
    });
    // An exact rule of another key takes the two rows it matches.
    const others = buildRuleIndex([rule({ id: 1, text: 'Click Uzbekistan' })], card, lookups);
    expect(previewRule({ id: 5, kind: 'expense', match: 'contains', text: 'click', accountId: null }, groups, 2, others)).toMatchObject({ matched: 3, taken: 2 });
    // Another account's rule: nothing here.
    expect(previewRule({ id: null, kind: 'expense', match: 'contains', text: 'click', accountId: 1 }, groups, 2, none)).toMatchObject({ matched: 0 });
    // A newer rule loses the tie to an older one; the older one being edited does not.
    const older = buildRuleIndex([rule({ id: 1, match: 'contains', text: 'payme' })], card, lookups);
    expect(previewRule({ id: null, kind: 'expense', match: 'contains', text: 'payme', accountId: null }, groups, 2, older)).toMatchObject({ matched: 1, taken: 1 });
    const newer = buildRuleIndex([rule({ id: 9, match: 'contains', text: 'payme' })], card, lookups);
    expect(previewRule({ id: 2, kind: 'expense', match: 'contains', text: 'payme', accountId: null }, groups, 2, newer)).toMatchObject({ matched: 1, taken: 0 });
  });
});
