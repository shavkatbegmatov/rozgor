import { describe, expect, it } from 'vitest';
import { EMPTY_DRAFT, buildAdd, buildAddRows, buildSet, buildToggleDelete, deletedEntry, draftReducer, withPatch } from './draft';
import { CONFIRM_OPS, MAX_BODY_BYTES, MAX_OPS, bodyBytes, compileOps, needsConfirm, nextPart, opCounts, splitParts } from './ops';
import { makeAccount } from '../../../test/fixtures';
import { apply, loaded, rulesContext, tx } from './testkit';
import { newKey, serverKey as k, type NewValues } from './types';

const ctx = rulesContext();

describe('compileOps', () => {
  it('has nothing to send for an empty draft', () => {
    expect(compileOps(loaded([tx({ type: 'expense' })]), ctx)).toEqual({ ok: false, reason: 'empty' });
  });

  it('sends only the changed fields with the version they were made on', () => {
    const a = tx({ type: 'expense', note: '', categoryId: 10, updatedAt: '2026-11-14T10:00:05Z' });
    let s = loaded([a]);
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'non', ctx));
    s = apply(s, buildSet(s, [k(a.id)], 'category', 12, ctx));
    s = apply(s, buildSet(s, [k(a.id)], 'category', 10, ctx));
    expect(compileOps(s, ctx)).toEqual({
      ok: true,
      operations: [{ op: 'update', id: a.id, expectedUpdatedAt: '2026-11-14T10:00:05Z', patch: { note: 'non' } }],
      keys: [k(a.id)],
      sent: [k(a.id)],
      bytes: expect.any(Number) as number,
    });
  });

  it('deletes with the version too', () => {
    const a = tx({ type: 'expense' });
    let s = loaded([a]);
    s = apply(s, buildToggleDelete(s, [k(a.id)], ctx));
    expect(compileOps(s, ctx)).toMatchObject({ ok: true, operations: [{ op: 'delete', id: a.id, expectedUpdatedAt: a.updatedAt }] });
  });

  it('a fee deleted with its transfer has no operation; a fee account is never sent', () => {
    const t = tx({ type: 'transfer', accountId: 1, toAccountId: 3, toAmountMinor: 100, toCurrency: 'USD' });
    const fee = tx({ type: 'expense', relatedId: t.id, note: '' });
    let s = loaded([t, fee]);
    s = apply(s, buildSet(s, [k(fee.id)], 'note', 'komissiya', ctx));
    s = apply(s, buildToggleDelete(s, [k(t.id)], ctx));
    let out = compileOps(s, ctx);
    expect(out.ok && out.operations).toEqual([{ op: 'delete', id: t.id, expectedUpdatedAt: t.updatedAt }]);

    // A stray account in a fee's entry (restored from elsewhere) is not sent either.
    s = loaded([t, fee]);
    s = draftReducer(s, {
      type: 'apply',
      proposal: { kind: 'edit', changes: [{ key: k(fee.id), after: { kind: 'server', id: fee.id, base: fee, patch: { accountId: 2, note: 'x' }, deleted: false } }] },
    });
    out = compileOps(s, ctx);
    expect(out.ok && out.operations).toEqual([{ op: 'update', id: fee.id, expectedUpdatedAt: fee.updatedAt, patch: { note: 'x' } }]);
  });

  it('orders: fee updates, then debt increases, neutral, decreases; deletes, updates, creates; by id', () => {
    const t = tx({ type: 'transfer', accountId: 1, toAccountId: 3, toAmountMinor: 100, toCurrency: 'USD', id: 50 });
    const fee = tx({ type: 'expense', relatedId: 50, id: 60 });
    const lend = tx({ type: 'debt_out', debtId: 7, debtDeltaMinor: 1000, amountMinor: 1000, id: 40 });
    const repay = tx({ type: 'debt_in', debtId: 7, debtDeltaMinor: -500, amountMinor: 500, id: 30 });
    const repay2 = tx({ type: 'debt_in', debtId: 7, debtDeltaMinor: -200, amountMinor: 200, id: 20 });
    const plain = tx({ type: 'expense', id: 10 });
    const gone = tx({ type: 'expense', id: 70 });
    let s = loaded([t, fee, lend, repay, repay2, plain, gone]);
    s = apply(s, buildSet(s, [k(t.id)], 'account', 2, ctx));
    s = apply(s, buildSet(s, [k(fee.id)], 'note', 'k', ctx));
    s = apply(s, buildSet(s, [k(repay.id)], 'amount', 900, ctx)); // repays more: decreases the debt
    s = apply(s, buildSet(s, [k(lend.id)], 'amount', 1500, ctx)); // lends more: increases
    s = apply(s, buildToggleDelete(s, [k(repay2.id)], ctx)); // un-repaying: increases
    s = apply(s, buildSet(s, [k(plain.id)], 'note', 'p', ctx));
    s = apply(s, buildToggleDelete(s, [k(gone.id)], ctx));
    s = apply(s, buildAdd(s, { type: 'expense', amountMinor: 1, accountId: 1, categoryId: 10 }, 'c1'));
    const out = compileOps(s, ctx);
    if (!out.ok) throw new Error(out.reason);
    expect(out.operations.map((o) => `${o.op}:${'id' in o ? o.id : o.transaction.clientId}`)).toEqual([
      'update:60', // fee first
      'delete:20', // debt up: delete, then update
      'update:40',
      'delete:70', // neutral: delete, update by id, create
      'update:10',
      'update:50',
      'create:c1',
      'update:30', // debt down last
    ]);
    expect(out.keys).toEqual([k(60), k(20), k(40), k(70), k(10), k(50), 'nc1', k(30)]);
    expect(out.operations[6]).toEqual({ op: 'create', transaction: { type: 'expense', amountMinor: 1, accountId: 1, categoryId: 10, clientId: 'c1' } });
  });

  it('refuses while conflicts are open', () => {
    const a = tx({ type: 'expense', note: '' });
    let s = loaded([a]);
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'x', ctx));
    s = draftReducer(s, { type: 'server', rows: [{ ...a, note: 'y', updatedAt: '2026-11-15T00:00:00Z' }] });
    expect(compileOps(s, ctx)).toEqual({ ok: false, reason: 'conflicts', count: 1 });
  });

  it('does not send more than the contract allows: it answers with the counts and the order for parts', () => {
    const many = Array.from({ length: MAX_OPS + 1 }, () => tx({ type: 'expense' }));
    let s = loaded(many);
    s = apply(s, buildToggleDelete(s, many.map((t) => k(t.id)), ctx));
    expect(compileOps(s, ctx)).toEqual({ ok: false, reason: 'too_many', count: MAX_OPS + 1, counts: { update: 0, delete: MAX_OPS + 1, create: 0 }, order: many.map((t) => k(t.id)) });
    s = apply(s, buildToggleDelete(s, [k(many[0]!.id)], ctx));
    expect(compileOps(s, ctx)).toMatchObject({ ok: true });
  });

  it('sends a created row as plain values only — never a receipt, and no category on a transfer', () => {
    let s = loaded([]);
    const sneaky = { type: 'expense', amountMinor: 5, accountId: 1, categoryId: 10, receiptRef: 'r1', receiptItems: [] } as unknown as NewValues;
    s = apply(s, buildAddRows(s, [{ values: sneaky, clientId: 'c1' }, { values: { type: 'transfer', amountMinor: 7, accountId: 1, toAccountId: 2, categoryId: 10 }, clientId: 'c2' }], 'paste'));
    const out = compileOps(s, ctx);
    if (!out.ok) throw new Error(out.reason);
    expect(out.operations).toEqual([
      { op: 'create', transaction: { type: 'expense', amountMinor: 5, accountId: 1, categoryId: 10, clientId: 'c1' } },
      { op: 'create', transaction: { type: 'transfer', amountMinor: 7, accountId: 1, toAccountId: 2, clientId: 'c2' } },
    ]);
  });

  it('refuses an incomplete new row before sending, naming the first one and its field', () => {
    let s = loaded([]);
    s = apply(s, buildAdd(s, { type: 'expense', amountMinor: 5, accountId: 1, categoryId: 10 }, 'ok'));
    s = apply(s, buildAdd(s, { type: 'expense', amountMinor: 5, accountId: 1 }, 'nocat'));
    s = apply(s, buildAdd(s, { type: 'income', amountMinor: 0, accountId: 1, categoryId: 20 }, 'noamount'));
    s = apply(s, buildAdd(s, { type: 'transfer', amountMinor: 5, accountId: 1, toAccountId: 1 }, 'same'));
    expect(compileOps(s, ctx)).toEqual({ ok: false, reason: 'incomplete', key: newKey('nocat'), field: 'category', count: 3 });
    // An income category on an expense is not complete either.
    s = loaded([]);
    s = apply(s, buildAdd(s, { type: 'expense', amountMinor: 5, accountId: 1, categoryId: 20 }, 'kind'));
    expect(compileOps(s, ctx)).toMatchObject({ ok: false, reason: 'incomplete', field: 'category' });
  });

  it('measures the body in UTF-8 bytes; a full batch of valid values stays under 2 MiB', () => {
    expect(bodyBytes([{ op: 'update', id: 1, patch: { note: 'ж' } }])).toBe(JSON.stringify({ operations: [{ op: 'update', id: 1, patch: { note: '' } }] }).length + 2);
    // The worst valid case: 500 updates whose notes are 500 control characters (6 bytes each in JSON).
    const many = Array.from({ length: MAX_OPS }, () => tx({ type: 'expense', note: '' }));
    let s = loaded(many);
    s = apply(s, buildSet(s, many.map((t) => k(t.id)), 'note', String.fromCharCode(1).repeat(500), ctx));
    const out = compileOps(s, ctx);
    if (!out.ok) throw new Error(out.reason);
    expect(out.bytes).toBeGreaterThan(MAX_OPS * 3000);
    expect(out.bytes).toBeLessThan(MAX_BODY_BYTES);
  });

  it('saves a part: the rows asked for, their bundle, and the fees of their transfers', () => {
    const t = tx({ type: 'transfer', accountId: 1, toAccountId: 2, toAmountMinor: 100, toCurrency: 'UZS' });
    const fee = tx({ type: 'expense', relatedId: t.id, note: '' });
    const a = tx({ type: 'expense', note: '' });
    const b = tx({ type: 'expense', note: '' });
    const c = tx({ type: 'expense', note: '' });
    let s = loaded([t, fee, a, b, c]);
    s = apply(s, buildSet(s, [k(t.id)], 'note', 'o', ctx));
    s = apply(s, buildSet(s, [k(fee.id)], 'note', 'f', ctx));
    // A merge-like bundle: a kept, b deleted.
    s = draftReducer(s, {
      type: 'apply',
      proposal: { kind: 'merge', changes: [{ key: k(a.id), after: withPatch(s, k(a.id), { note: 'ab' }, 'm1') }, { key: k(b.id), after: deletedEntry(s, k(b.id), 'm1') }] },
    });
    s = apply(s, buildSet(s, [k(c.id)], 'note', 'c', ctx));
    const part = (keys: string[]) => {
      const out = compileOps(s, ctx, keys);
      if (!out.ok) throw new Error(out.reason);
      return [...out.keys].sort();
    };
    expect(part([k(a.id)])).toEqual([k(a.id), k(b.id)].sort());
    expect(part([k(t.id)])).toEqual([k(t.id), k(fee.id)].sort());
    expect(part([k(c.id)])).toEqual([k(c.id)]);
    expect(compileOps(s, ctx, [])).toEqual({ ok: false, reason: 'empty' });
  });

  it('picks the next part that fits, never splitting a bundle', () => {
    const rows = Array.from({ length: 6 }, () => tx({ type: 'expense', note: '' }));
    let s = loaded(rows);
    s = apply(s, buildSet(s, rows.map((r) => k(r.id)), 'note', 'x', ctx));
    // rows 1 and 2 belong together (a merge).
    s = draftReducer(s, {
      type: 'apply',
      proposal: { kind: 'merge', changes: [{ key: k(rows[1]!.id), after: withPatch(s, k(rows[1]!.id), { note: 'm' }, 'b') }, { key: k(rows[2]!.id), after: deletedEntry(s, k(rows[2]!.id), 'b') }] },
    });
    const order = rows.map((r) => k(r.id));
    expect(nextPart(s, order, 2)).toEqual([k(rows[0]!.id)]);
    expect(nextPart(s, order, 3)).toEqual([k(rows[0]!.id), k(rows[1]!.id), k(rows[2]!.id)]);
    expect(nextPart(s, order.slice(1), 4).sort()).toEqual([k(rows[1]!.id), k(rows[2]!.id), k(rows[3]!.id), k(rows[4]!.id)].sort());
  });
});

describe('a draft larger than one batch', () => {
  it('goes in parts that keep the order of the single batch: a debt grows before it is repaid', () => {
    const plain = Array.from({ length: 3 }, () => tx({ type: 'expense', note: '' }));
    const lent = tx({ type: 'debt_out', debtId: 7, debtDeltaMinor: 100, amountMinor: 100 });
    const repaid = tx({ type: 'debt_in', debtId: 7, debtDeltaMinor: -100, amountMinor: 100 });
    let s = loaded([repaid, ...plain, lent]);
    s = apply(s, buildSet(s, [k(repaid.id)], 'amount', 300, ctx));
    s = apply(s, buildSet(s, plain.map((r) => k(r.id)), 'note', 'x', ctx));
    s = apply(s, buildSet(s, [k(lent.id)], 'amount', 300, ctx));
    const whole = compileOps(s, ctx);
    if (!whole.ok) throw new Error(whole.reason);
    const parts = splitParts(s, whole.keys, 2);
    expect(parts.map((p) => p.length)).toEqual([2, 2, 1]);
    expect(parts.flat()).toEqual(whole.keys);
    expect(parts[0]).toContain(k(lent.id));
    expect(parts.at(-1)).toEqual([k(repaid.id)]);
  });

  it('never cuts what belongs together, whatever the way it is linked', () => {
    // A bundle holds a transfer, and the transfer has a fee: asked for one row, all three come.
    const t = tx({ type: 'transfer', accountId: 1, toAccountId: 2, toAmountMinor: 100, toCurrency: 'UZS', note: '' });
    const fee = tx({ type: 'expense', relatedId: t.id, note: '' });
    const a = tx({ type: 'expense', note: '' });
    const b = tx({ type: 'expense', note: '' });
    let s = loaded([a, b, fee, t]);
    s = apply(s, buildSet(s, [k(fee.id), k(b.id)], 'note', 'x', ctx));
    s = draftReducer(s, {
      type: 'apply',
      proposal: { kind: 'merge', changes: [{ key: k(a.id), after: withPatch(s, k(a.id), { note: 'm' }, 'g') }, { key: k(t.id), after: withPatch(s, k(t.id), { note: 'm' }, 'g') }] },
    });
    expect([...splitParts(s, [k(a.id), k(b.id)], 3)[0]!].sort()).toEqual([k(a.id), k(t.id), k(fee.id)].sort());
    // Larger than a part: a part of its own, not left out and not cut.
    expect(splitParts(s, [k(b.id), k(a.id)], 2).map((p) => p.length)).toEqual([1, 3]);
    const out = compileOps(s, ctx, [k(a.id)]);
    expect(out.ok && [...out.keys].sort()).toEqual([k(a.id), k(t.id), k(fee.id)].sort());
  });

  it('every row is in exactly one part, and a row that is not in the draft in none', () => {
    const rows = Array.from({ length: 23 }, () => tx({ type: 'expense', note: '' }));
    let s = loaded(rows);
    s = apply(s, buildSet(s, rows.slice(0, 20).map((r) => k(r.id)), 'note', 'x', ctx));
    const order = rows.map((r) => k(r.id));
    const parts = splitParts(s, order, 7);
    expect(parts.map((p) => p.length)).toEqual([7, 7, 6]);
    expect(parts.flat()).toEqual(order.slice(0, 20));
    expect(splitParts(s, [], 7)).toEqual([]);
    expect(splitParts(s, order, 7, 2)).toEqual(parts.slice(0, 2));

    // A fee that went before its transfer is not taken along a second time.
    const t = tx({ type: 'transfer', accountId: 1, toAccountId: 2, toAmountMinor: 100, toCurrency: 'UZS', note: '' });
    const fee = tx({ type: 'expense', relatedId: t.id, note: '' });
    let two = loaded([t, fee]);
    two = apply(two, buildSet(two, [k(t.id), k(fee.id)], 'note', 'x', ctx));
    expect(splitParts(two, [k(fee.id), k(t.id)], 1)).toEqual([[k(fee.id)], [k(t.id)]]);
  });
});

describe('an expense and its cashback', () => {
  const pair = () => {
    const spent = tx({ type: 'expense', note: '' });
    return { spent, back: tx({ type: 'income', categoryId: 20, relatedId: spent.id, note: '' }) };
  };

  it('deleted together: one operation, for the server deletes the cashback with the expense', () => {
    const { spent, back } = pair();
    let s = loaded([spent, back]);
    s = apply(s, buildToggleDelete(s, [k(spent.id), k(back.id)], ctx));
    const out = compileOps(s, ctx);
    expect(out).toMatchObject({ ok: true, operations: [{ op: 'delete', id: spent.id }] });
    // Both leave the draft once it is saved.
    expect(out.ok && [...out.sent].sort()).toEqual([k(spent.id), k(back.id)].sort());
  });

  it('an edited cashback goes in the part of its deleted expense, and gets no operation', () => {
    const { spent, back } = pair();
    let s = loaded([back, spent]);
    s = apply(s, buildSet(s, [k(back.id)], 'note', 'x', ctx));
    s = apply(s, buildToggleDelete(s, [k(spent.id)], ctx));
    expect(compileOps(s, ctx, [k(spent.id)])).toMatchObject({ ok: true, keys: [k(spent.id)], sent: expect.arrayContaining([k(back.id)]) as string[] });
    // Alone it is an ordinary row: deleted and moved to another account on its own.
    let own = loaded([back, spent]);
    own = apply(own, buildSet(own, [k(back.id)], 'account', 2, ctx));
    expect(compileOps(own, ctx)).toMatchObject({ ok: true, operations: [{ op: 'update', id: back.id, patch: { accountId: 2 } }] });
  });
});

describe('save confirmation', () => {
  it('counts operations per kind; any deletion or CONFIRM_OPS operations ask first', () => {
    const rows = Array.from({ length: CONFIRM_OPS }, () => tx({ type: 'expense', note: 'x' }));
    let state = loaded(rows);
    state = apply(state, buildSet(state, [k(rows[0]!.id)], 'note', 'y', ctx));
    let compiled = compileOps(state, ctx);
    if (!compiled.ok) throw new Error('not compiled');
    expect(opCounts(compiled.operations)).toEqual({ update: 1, delete: 0, create: 0 });
    expect(needsConfirm(opCounts(compiled.operations))).toBe(false);

    state = apply(state, buildToggleDelete(state, [k(rows[1]!.id)], ctx));
    compiled = compileOps(state, ctx);
    if (!compiled.ok) throw new Error('not compiled');
    expect(opCounts(compiled.operations)).toEqual({ update: 1, delete: 1, create: 0 });
    expect(needsConfirm(opCounts(compiled.operations))).toBe(true);

    expect(needsConfirm({ update: CONFIRM_OPS - 1, delete: 0, create: 0 })).toBe(false);
    expect(needsConfirm({ update: CONFIRM_OPS - 2, delete: 0, create: 2 })).toBe(true);
  });
});

describe('a new row and currencies', () => {
  const transfer: NewValues = { type: 'transfer', amountMinor: 10_000, accountId: 1, toAccountId: 3, toAmountMinor: 77 };
  const added = () => apply(EMPTY_DRAFT, buildAdd(EMPTY_DRAFT, transfer, 'c1'));
  const values = (s: ReturnType<typeof added>) => (s.entries.get(newKey('c1')) as { values: NewValues }).values;

  it('a transfer switched to two accounts of one currency drops its received amount (draft and request)', () => {
    let s = added();
    const built = buildSet(s, [newKey('c1')], 'toAccount', 2, ctx);
    // Nothing to retype: the received amount now follows the amount, which stays.
    expect(built.cleared).toBeUndefined();
    expect(built.clearedReceived).toBeUndefined();
    s = apply(s, built);
    expect(values(s).toAmountMinor).toBeUndefined();
    expect(values(s).amountMinor).toBe(10_000);
    const compiled = compileOps(s, ctx);
    if (!compiled.ok) throw new Error('not compiled');
    expect(compiled.operations[0]).toEqual({ op: 'create', transaction: { type: 'transfer', amountMinor: 10_000, accountId: 1, toAccountId: 2, clientId: 'c1' } });
  });

  it('a receiving account in a third currency clears the received amount, and says that one', () => {
    const euro = makeAccount({ id: 9, name: 'Yevro', currency: 'EUR', sortOrder: 9 });
    const wide = { ...ctx, account: (id: number | null | undefined) => (id === 9 ? euro : ctx.account(id)) };
    let s = added();
    const built = buildSet(s, [newKey('c1')], 'toAccount', 9, wide);
    expect(built.cleared).toBeUndefined();
    expect(built.clearedReceived).toBe(1);
    s = apply(s, built);
    expect(values(s)).toMatchObject({ toAccountId: 9, amountMinor: 10_000 });
    expect(values(s).toAmountMinor).toBeUndefined();
  });

  it('the request drops it too, whatever the draft holds (defensive)', () => {
    const s = apply(EMPTY_DRAFT, buildAdd(EMPTY_DRAFT, { ...transfer, toAccountId: 2 }, 'c1'));
    const compiled = compileOps(s, ctx);
    if (!compiled.ok) throw new Error('not compiled');
    expect(compiled.operations[0]).not.toHaveProperty('transaction.toAmountMinor');
  });

  it('a saved same-currency transfer never sends a received amount', () => {
    const t = tx({ type: 'transfer', accountId: 1, toAccountId: 2, currency: 'UZS', toCurrency: 'UZS', amountMinor: 500, toAmountMinor: 500 });
    let s = loaded([t]);
    s = draftReducer(s, { type: 'apply', proposal: { kind: 'edit', changes: [{ key: k(t.id), after: withPatch(s, k(t.id), { amountMinor: 600, toAmountMinor: 600 }) }] } });
    const compiled = compileOps(s, ctx);
    if (!compiled.ok) throw new Error('not compiled');
    expect(compiled.operations[0]).toMatchObject({ op: 'update', patch: { amountMinor: 600 } });
    expect(compiled.operations[0]).not.toHaveProperty('patch.toAmountMinor');
  });

  it('several rows at once never move a new row to another currency: skipped and counted', () => {
    let s = apply(EMPTY_DRAFT, buildAdd(EMPTY_DRAFT, { type: 'expense', amountMinor: 5000, accountId: 1, categoryId: 10 }, 'a'));
    s = apply(s, buildAdd(s, { type: 'expense', amountMinor: 7000, accountId: 3, categoryId: 10 }, 'b'));
    const built = buildSet(s, [newKey('a'), newKey('b')], 'account', 5, ctx);
    expect(built.skipped).toEqual({ currency: 1 });
    expect(built.applied).toBe(1);
    expect(built.cleared).toBeUndefined();
    s = apply(s, built);
    expect((s.entries.get(newKey('b')) as { values: NewValues }).values).toMatchObject({ accountId: 5, amountMinor: 7000 });
    expect((s.entries.get(newKey('a')) as { values: NewValues }).values).toMatchObject({ accountId: 1, amountMinor: 5000 });
  });

  it('one new row by hand may take another currency: its amount is cleared and that is reported', () => {
    let s = apply(EMPTY_DRAFT, buildAdd(EMPTY_DRAFT, { type: 'expense', amountMinor: 5000, accountId: 1, categoryId: 10 }, 'a'));
    const built = buildSet(s, [newKey('a')], 'account', 3, ctx);
    expect(built.cleared).toBe(1);
    s = apply(s, built);
    expect((s.entries.get(newKey('a')) as { values: NewValues }).values).toMatchObject({ accountId: 3, amountMinor: 0 });
    // Undo brings the amount back with the account.
    s = draftReducer(s, { type: 'undo' });
    expect((s.entries.get(newKey('a')) as { values: NewValues }).values).toMatchObject({ accountId: 1, amountMinor: 5000 });
  });
});
