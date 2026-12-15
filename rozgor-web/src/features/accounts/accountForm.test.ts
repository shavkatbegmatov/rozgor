import { describe, expect, it } from 'vitest';
import type { Account } from '../../api/types';
import { buildAccountCreate, buildAccountUpdate, parseActualBalance, type AccountFormState } from './accountForm';

const form: AccountFormState = {
  name: ' Humo karta ',
  type: 'card',
  currency: 'UZS',
  ownerMemberId: 7,
  cardLast4: '4417',
  openingBalance: '4 800 000',
};

describe('account form', () => {
  it('creates with an opening balance in minor units', () => {
    expect(buildAccountCreate(form).body).toEqual({
      name: 'Humo karta',
      type: 'card',
      currency: 'UZS',
      ownerMemberId: 7,
      cardLast4: '4417',
      openingBalanceMinor: 480_000_000,
      allowNegative: false,
    });
  });

  it('allows a negative opening balance (card debt) and a shared owner', () => {
    expect(buildAccountCreate({ ...form, ownerMemberId: null, openingBalance: '-1 250,50' }).body).toMatchObject({
      ownerMemberId: null,
      openingBalanceMinor: -125_050,
    });
  });

  it('sends zero when no opening balance is given, and drops last4 for non-cards', () => {
    expect(buildAccountCreate({ ...form, type: 'cash', openingBalance: '' }).body).toEqual({
      name: 'Humo karta',
      type: 'cash',
      currency: 'UZS',
      ownerMemberId: 7,
      openingBalanceMinor: 0,
      allowNegative: false,
    });
  });

  it('validates name, last 4 digits and the amount', () => {
    expect(buildAccountCreate({ ...form, name: '  ' }).errors).toEqual({ name: 'required' });
    expect(buildAccountCreate({ ...form, cardLast4: '12' }).errors).toEqual({ cardLast4: 'invalid' });
    expect(buildAccountCreate({ ...form, openingBalance: '1.250.000' }).errors).toEqual({ openingBalance: 'invalid' });
    expect(buildAccountCreate({ ...form, currency: 'usd' }).errors).toEqual({ currency: 'invalid' });
  });

  it('updates only what changed', () => {
    const account: Account = {
      id: 3,
      name: 'Humo karta',
      type: 'card',
      currency: 'UZS',
      ownerMemberId: 7,
      cardLast4: '4417',
      balanceMinor: 0,
      sortOrder: 0,
      allowNegative: false,
      archived: false,
      createdAt: '2026-01-01T00:00:00Z',
      reconciledUntil: null,
    };
    expect(buildAccountUpdate(account, form).body).toEqual({});
    expect(buildAccountUpdate(account, { ...form, ownerMemberId: null, cardLast4: '', allowNegative: true }).body).toEqual({
      ownerMemberId: null,
      cardLast4: null,
      allowNegative: true,
    });
  });

  it('includes allowNegative when true on create', () => {
    expect(buildAccountCreate({ ...form, allowNegative: true }).body).toMatchObject({ allowNegative: true });
    expect(buildAccountCreate({ ...form, allowNegative: false }).body).toMatchObject({ allowNegative: false });
  });

  it('parses the real balance for an adjustment', () => {
    expect(parseActualBalance('1 200 000', 'UZS')).toEqual({ error: null, minor: 120_000_000 });
    expect(parseActualBalance('-50', 'USD')).toEqual({ error: null, minor: -5000 });
    expect(parseActualBalance('', 'UZS')).toEqual({ error: 'empty', minor: null });
  });
});
