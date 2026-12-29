/**
 * A bank message in the form can be one side of a transfer. Pure.
 *
 *   own side    the message speaks of one account and says which way the money went on it: an expense
 *               left it, an income came to it. So as a transfer the message's account is the source or
 *               the destination, and the bank's balance stays with it.
 *   other side  known when a note rule names it or the other card's message is in the same paste
 *               (partnerId); else it is left empty for the user — a guess would move money silently.
 *   back        the message's own type gets its category, balance and cashback back; what the user typed
 *               (amount, note, day) is never touched.
 */
import type { EntryType, TxFormState } from './form';

export interface SmartMove {
  /** The message's account (null: the card matched none) and which way the money went on it. */
  accountId: number | null;
  type: 'expense' | 'income';
  /** The other account, when something says which. */
  partnerId: number | null;
  /** The banks' balances after the operation, as the form holds them ('' none). */
  balance: string;
  partnerBalance: string;
  /** What the draft came with, for the way back. */
  start: Pick<TxFormState, 'categoryId' | 'cashback' | 'cashbackAccountId'>;
}

export function switchDraft(state: TxFormState, type: EntryType, move: SmartMove): Partial<TxFormState> {
  const income = move.type === 'income';
  const own = state.type === 'transfer' && income ? state.toAccountId : state.accountId;
  // The rule and the other message speak of the message's account only.
  const partner = own !== null && own === move.accountId && move.partnerId !== own ? move.partnerId : null;
  const transfer = type === 'transfer';
  const balances =
    !transfer ? [move.balance, ''] : income ? [partner === null ? '' : move.partnerBalance, move.balance] : [move.balance, partner === null ? '' : move.partnerBalance];
  const back = type === move.type;
  return {
    type,
    accountId: transfer && income ? partner : own,
    toAccountId: !transfer ? null : income ? own : partner,
    categoryId: back ? move.start.categoryId : null,
    toAmount: '',
    purpose: null,
    fee: '',
    cashback: back ? move.start.cashback : '',
    cashbackAccountId: back ? move.start.cashbackAccountId : null,
    expenseLoan: false,
    utilityServiceId: null,
    utilityPeriod: null,
    secretUntil: null,
    statedBalance: balances[0],
    toStatedBalance: balances[1],
    statedBalanceSource: balances.some(Boolean) ? 'bank' : undefined,
    verifyBalance: false,
  };
}
