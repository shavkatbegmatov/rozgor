import type { Account, Category, Counterparty, Debt, Transaction } from '../api/types';

/** Contract-shaped objects for unit tests; only the fields a test cares about need to be given. */
let nextId = 10_000;

export function makeTx(partial: Partial<Transaction> & Pick<Transaction, 'type'>): Transaction {
  const at = partial.occurredAt ?? '2026-11-14T10:00:00Z';
  return {
    id: nextId++,
    occurredAt: at,
    amountMinor: 100_000,
    currency: 'UZS',
    accountId: 1,
    toAccountId: null,
    toAmountMinor: null,
    toCurrency: null,
    categoryId: null,
    memberId: 1,
    note: '',
    source: 'app',
    createdBy: 1,
    createdAt: at,
    updatedAt: at,
    debtId: null,
    debtDeltaMinor: null,
    relatedId: null,
    purpose: null,
    confirmStatus: 'none',
    confirmMemberId: null,
    utilityServiceId: null,
    utilityPeriod: null,
    recurringRuleId: null,
    receiptRef: null,
    receiptUrl: null,
    secret: false,
    secretUntil: null,
    reconciled: [],
    balances: [],
    ...partial,
  };
}

export function makeDebt(partial: Partial<Debt> & Pick<Debt, 'kind'>): Debt {
  return {
    id: nextId++,
    direction: partial.kind === 'external' ? 'lent' : null,
    counterpartyId: null,
    memberId: null,
    memberAId: null,
    memberBId: null,
    currency: 'UZS',
    title: '',
    openedOn: '2026-11-01',
    dueOn: null,
    planAmountMinor: null,
    planDay: null,
    balanceMinor: 0,
    closed: false,
    createdAt: '2026-11-01T10:00:00Z',
    ...partial,
  };
}

export function makeAccount(partial: Partial<Account> & Pick<Account, 'id'>): Account {
  return {
    name: `Hisob ${partial.id}`,
    type: 'cash',
    currency: 'UZS',
    ownerMemberId: null,
    cardLast4: null,
    balanceMinor: 0,
    sortOrder: 0,
    allowNegative: false,
    archived: false,
    createdAt: '2026-11-01T10:00:00Z',
    reconciledUntil: null,
    ...partial,
  };
}

export function makeCategory(partial: Partial<Category> & Pick<Category, 'id' | 'kind'>): Category {
  return { parentId: null, name: `Toifa ${partial.id}`, icon: 'tag', systemKey: null, sortOrder: 0, archived: false, ...partial };
}

export function makeCounterparty(partial: Partial<Counterparty> & Pick<Counterparty, 'id'>): Counterparty {
  return { name: `Kontragent ${partial.id}`, kind: 'person', phone: null, note: '', archived: false, ...partial };
}
