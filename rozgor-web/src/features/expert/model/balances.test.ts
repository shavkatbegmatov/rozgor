import { describe, expect, it } from 'vitest';
import { makeTx } from '../../../test/fixtures';
import { apply, gridRows, loaded, rulesContext, tx } from './testkit';
import { balanceFacet, hasNegativeDebitBalance, pickRowBalance, projectGridBalances } from './balances';
import { buildSet } from './draft';
import { serverKey } from './types';

describe('expert balance model', () => {
  it('prefers the filtered account on transfers and computes worst balance status facet', () => {
    const t = makeTx({
      id: 1,
      type: 'transfer',
      accountId: 1,
      toAccountId: 2,
      balances: [
        {
          accountId: 1,
          currency: 'UZS',
          balanceAfterMinor: 500_000,
          status: 'verified',
          statedBalanceMinor: null,
          statedSource: null,
          diffMinor: null,
          verifiedAt: '2026-11-15T10:00:00Z',
          verifiedBy: 1,
          verifiedBalanceMinor: 500_000,
          verifiedVia: 'row',
        },
        {
          accountId: 2,
          currency: 'UZS',
          balanceAfterMinor: 900_000,
          status: 'mismatch',
          statedBalanceMinor: 910_000,
          statedSource: 'bank',
          diffMinor: 10_000,
          verifiedAt: null,
          verifiedBy: null,
          verifiedBalanceMinor: null,
          verifiedVia: null,
        },
      ],
    });
    expect(pickRowBalance(t, null)?.accountId).toBe(1);
    expect(pickRowBalance(t, 2)?.accountId).toBe(2);
    const [row] = gridRows(loaded([t]));
    expect(balanceFacet(row!)).toBe('mismatch');
  });

  it('preserves server balances for untouched accounts and projects draft money edits', () => {
    const t1 = tx({
      id: 10,
      type: 'expense',
      accountId: 1,
      amountMinor: 100_000,
      occurredAt: '2026-11-14T10:00:00Z',
      balances: [
        {
          accountId: 1,
          currency: 'UZS',
          balanceAfterMinor: 900_000,
          status: 'auto',
          statedBalanceMinor: null,
          statedSource: null,
          diffMinor: null,
          verifiedAt: null,
          verifiedBy: null,
          verifiedBalanceMinor: null,
          verifiedVia: null,
        },
      ],
    });
    const t2 = tx({
      id: 11,
      type: 'expense',
      accountId: 1,
      amountMinor: 50_000,
      occurredAt: '2026-11-14T12:00:00Z',
      balances: [
        {
          accountId: 1,
          currency: 'UZS',
          balanceAfterMinor: 850_000,
          status: 'matched',
          statedBalanceMinor: 850_000,
          statedSource: 'bank',
          diffMinor: 0,
          verifiedAt: null,
          verifiedBy: null,
          verifiedBalanceMinor: null,
          verifiedVia: null,
        },
      ],
    });

    const ctx = rulesContext();
    let state = loaded([t1, t2]);
    const exact = projectGridBalances(gridRows(state), null, null, () => 'UZS');
    expect(exact.get(serverKey(11))?.value).toBe(850_000n);
    expect(exact.get(serverKey(11))?.projected).toBe(false);
    expect(exact.get(serverKey(11))?.status).toBe('matched');

    // Increase t1 expense from 100k to 120k: both t1 and t2 shift down by 20k, and t2 becomes mismatch!
    state = apply(state, buildSet(state, [serverKey(10)], 'amount', 120_000, ctx));
    const proj = projectGridBalances(gridRows(state), null, null, () => 'UZS');
    expect(proj.get(serverKey(10))?.value).toBe(880_000n);
    expect(proj.get(serverKey(10))?.projected).toBe(true);
    expect(proj.get(serverKey(11))?.value).toBe(830_000n);
    expect(proj.get(serverKey(11))?.projected).toBe(true);
    expect(proj.get(serverKey(11))?.status).toBe('mismatch');
    expect(proj.get(serverKey(11))?.diffMinor).toBe(20_000n);
  });

  it('flags negative post-tx balances only when allowNegative is false', () => {
    const neg = makeTx({
      id: 12,
      type: 'expense',
      accountId: 1,
      balances: [
        { accountId: 1, currency: 'UZS', balanceAfterMinor: -10_000, status: 'auto', statedBalanceMinor: null, statedSource: null, diffMinor: null, verifiedAt: null, verifiedBy: null, verifiedBalanceMinor: null, verifiedVia: null },
      ],
    });
    const [row] = gridRows(loaded([neg]));
    expect(hasNegativeDebitBalance(row!, () => ({ allowNegative: false }))).toBe(true);
    expect(hasNegativeDebitBalance(row!, () => ({ allowNegative: true }))).toBe(false);
  });
});
