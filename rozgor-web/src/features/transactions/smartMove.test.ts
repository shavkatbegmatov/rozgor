import { describe, expect, it } from 'vitest';
import type { TxFormState } from './form';
import { switchDraft, type SmartMove } from './smartMove';

const CARD = 1;
const OTHER = 2;
const state = (patch: Partial<TxFormState>): TxFormState => ({
  type: 'expense', amount: '45 000', toAmount: '', categoryId: 7, accountId: CARD, toAccountId: null, day: '2026-11-19', memberId: 3, note: 'P2P',
  cashback: '100', cashbackAccountId: 5, statedBalance: '90 000', statedBalanceSource: 'bank', ...patch,
});
const move = (patch: Partial<SmartMove> = {}): SmartMove => ({
  accountId: CARD, type: 'expense', partnerId: OTHER, balance: '90 000', partnerBalance: '10', start: { categoryId: 7, cashback: '100', cashbackAccountId: 5 }, ...patch,
});
const apply = (s: TxFormState, type: 'expense' | 'income' | 'transfer', m: SmartMove) => ({ ...s, ...switchDraft(s, type, m) });

describe('a bank message as a transfer', () => {
  it('an expense left the message’s account, an income came to it; each bank’s balance stays with its account', () => {
    expect(apply(state({}), 'transfer', move())).toMatchObject({
      accountId: CARD, toAccountId: OTHER, statedBalance: '90 000', toStatedBalance: '10', statedBalanceSource: 'bank', categoryId: null, cashback: '', cashbackAccountId: null,
    });
    expect(apply(state({ type: 'income' }), 'transfer', move({ type: 'income' }))).toMatchObject({
      accountId: OTHER, toAccountId: CARD, statedBalance: '10', toStatedBalance: '90 000', statedBalanceSource: 'bank',
    });
  });

  it('the other account is not guessed, nor kept for another account than the message’s', () => {
    expect(apply(state({}), 'transfer', move({ partnerId: null }))).toMatchObject({ accountId: CARD, toAccountId: null, toStatedBalance: '' });
    expect(apply(state({ type: 'income' }), 'transfer', move({ type: 'income', partnerId: null }))).toMatchObject({ accountId: null, toAccountId: CARD, statedBalance: '' });
    expect(apply(state({ accountId: 9 }), 'transfer', move())).toMatchObject({ accountId: 9, toAccountId: null, toStatedBalance: '' });
    expect(apply(state({ accountId: null }), 'transfer', move({ accountId: null }))).toMatchObject({ accountId: null, toAccountId: null });
  });

  it('there and back: the draft as it came, with what the user typed', () => {
    for (const type of ['expense', 'income'] as const) {
      const from = state({ type, amount: '46 000', note: 'oʻzim yozdim', day: '2026-11-18' });
      const back = apply(apply(from, 'transfer', move({ type })), type, move({ type }));
      expect(back).toMatchObject({ type, accountId: CARD, toAccountId: null, categoryId: 7, cashback: '100', cashbackAccountId: 5, statedBalance: '90 000', toStatedBalance: '', amount: '46 000', note: 'oʻzim yozdim', day: '2026-11-18' });
    }
  });

  it('the opposite type keeps the account and its balance, not the category', () => {
    expect(apply(state({}), 'income', move())).toMatchObject({ type: 'income', accountId: CARD, categoryId: null, cashback: '', statedBalance: '90 000', statedBalanceSource: 'bank' });
    expect(apply(state({}), 'income', move({ balance: '' })).statedBalanceSource).toBeUndefined();
  });
});
