import { describe, expect, it } from 'vitest';
import { translate } from '../../i18n';
import { ablative, dative } from '../../i18n/grammar';
import { uz } from '../../i18n/uz';
import { makeAccount, makeCategory, makeCounterparty, makeDebt } from '../../test/fixtures';
import {
  actionsFor,
  buildCounterpartyUpdate,
  buildDebtCreateBody,
  buildMovementBody,
  defaultMovementCategory,
  dueStatus,
  groupDebts,
  householdDebtTotals,
  internalWording,
  movementType,
  repayAccounts,
  repayLink,
  sortCounterparties,
  sortForManagement,
  type DebtFormState,
  type MovementAction,
  type MovementForm,
} from './model';

const t = (key: Parameters<typeof translate>[1], params?: Parameters<typeof translate>[2]) => translate('uz', key, params);
const NBSP = String.fromCharCode(0xa0);
const plain = (s: string) => s.split(NBSP).join(' ');

describe('debt grouping and totals', () => {
  const today = '2026-11-15';
  const debts = [
    makeDebt({ id: 1, kind: 'external', direction: 'lent', currency: 'UZS', balanceMinor: 150_000_000, dueOn: '2026-11-17' }),
    makeDebt({ id: 2, kind: 'external', direction: 'lent', currency: 'USD', balanceMinor: 30_000, dueOn: '2026-11-07' }),
    makeDebt({ id: 3, kind: 'external', direction: 'lent', currency: 'UZS', balanceMinor: 5_000_000 }),
    makeDebt({ id: 4, kind: 'external', direction: 'borrowed', currency: 'UZS', balanceMinor: 27_000_000 }),
    makeDebt({ id: 5, kind: 'external', direction: 'borrowed', currency: 'UZS', balanceMinor: 1_355_000_000, dueOn: '2027-10-11' }),
    makeDebt({ id: 6, kind: 'external', direction: 'lent', currency: 'UZS', balanceMinor: 0, closed: true }),
    makeDebt({ id: 7, kind: 'internal', memberAId: 1, memberBId: 2, balanceMinor: 0 }),
    makeDebt({ id: 8, kind: 'internal', memberAId: 1, memberBId: 3, balanceMinor: 18_000_000 }),
  ];

  it('splits open debts into owed to us / we owe / internal, overdue first', () => {
    const groups = groupDebts(debts, today);
    expect(groups.owedToUs.map((d) => d.id)).toEqual([2, 1, 3]); // overdue, due soon, no date
    expect(groups.weOwe.map((d) => d.id)).toEqual([5, 4]);
    // The settled pair comes after the one with a balance; the closed debt is not listed.
    expect(groups.internal.map((d) => d.id)).toEqual([8, 7]);
  });

  it('totals per currency and never adds currencies together', () => {
    const groups = groupDebts(debts, today);
    expect(Object.fromEntries(groups.owedToUsTotals)).toEqual({ UZS: 155_000_000n, USD: 30_000n });
    expect(Object.fromEntries(groups.weOweTotals)).toEqual({ UZS: 1_382_000_000n });
    const home = householdDebtTotals(debts);
    expect(Object.fromEntries(home.owedToUs)).toEqual({ UZS: 155_000_000n, USD: 30_000n });
  });

  it('marks overdue and due-soon (3 days, like the bot), but not settled or closed ones', () => {
    expect(dueStatus({ dueOn: '2026-11-14', balanceMinor: 1, closed: false }, today)).toBe('overdue');
    expect(dueStatus({ dueOn: '2026-11-15', balanceMinor: 1, closed: false }, today)).toBe('soon');
    expect(dueStatus({ dueOn: '2026-11-18', balanceMinor: 1, closed: false }, today)).toBe('soon');
    expect(dueStatus({ dueOn: '2026-11-19', balanceMinor: 1, closed: false }, today)).toBeNull();
    expect(dueStatus({ dueOn: '2026-11-01', balanceMinor: 0, closed: false }, today)).toBeNull();
    expect(dueStatus({ dueOn: '2026-11-01', balanceMinor: 5, closed: true }, today)).toBeNull();
    expect(dueStatus({ dueOn: null, balanceMinor: 5, closed: false }, today)).toBeNull();
  });
});

describe('internal debt wording from each side', () => {
  // Pair: A = Dilnoza (1), B = Jasur (2). balance > 0 → B owes A.
  const names: Record<number, string> = { 1: 'Dilnoza', 2: 'Jasur', 3: 'Onam' };
  const nameOf = (id: number | null) => (id === null ? '…' : names[id]!);
  const pair = (balanceMinor: number) => makeDebt({ kind: 'internal', memberAId: 1, memberBId: 2, balanceMinor, currency: 'UZS' });
  const say = (balance: number, viewer: number) => plain(internalWording(pair(balance), viewer, nameOf, t));

  it('B owes A: "sizga qarzdor" for A, "qarzdorsiz" for B, third person for others', () => {
    expect(say(30_000_000, 1)).toBe('Jasur sizga 300 000 soʻm qarzdor');
    expect(say(30_000_000, 2)).toBe('Siz Dilnozaga 300 000 soʻm qarzdorsiz');
    expect(say(30_000_000, 3)).toBe('Jasur Dilnozaga 300 000 soʻm qarzdor');
  });

  it('flipped balance: A owes B', () => {
    expect(say(-30_000_000, 2)).toBe('Dilnoza sizga 300 000 soʻm qarzdor');
    expect(say(-30_000_000, 1)).toBe('Siz Jasurga 300 000 soʻm qarzdorsiz');
  });

  it('zero: settled, named from the viewer side', () => {
    expect(say(0, 1)).toBe('Jasur bilan hisob-kitob teng');
    expect(say(0, 2)).toBe('Dilnoza bilan hisob-kitob teng');
    expect(say(0, 3)).toBe('Dilnoza va Jasur: hisob-kitob teng');
  });

  it('dative and ablative endings', () => {
    expect(dative('Dilnoza')).toBe('Dilnozaga');
    expect(dative('Bek')).toBe('Bekka');
    expect(dative('Oybuloq')).toBe('Oybuloqqa');
    expect(ablative('Hamkorbank')).toBe('Hamkorbankdan');
    expect(dative('Baraka doʻkoni')).toBe('Baraka doʻkoniga');
    expect(dative("O'tkir")).toBe("O'tkirga");
  });

  it('names the rules cannot inflect get no ending: null', () => {
    for (const name of ['Дилноза', 'Алик', 'Onam ❤️', 'Ona (Dilnoza)', 'Jasur!', '…', 'Bobur 2', '']) {
      expect(dative(name)).toBeNull();
      expect(ablative(name)).toBeNull();
    }
  });

  it('non-inflectable creditor names: a sentence without endings, still saying who owes whom', () => {
    const odd: Record<number, string> = { 1: 'Дилноза', 2: 'Onam ❤️', 3: 'Ona (Dilnoza)' };
    const oddName = (id: number | null) => (id === null ? '…' : odd[id]!);
    const sayOdd = (balance: number, viewer: number) => plain(internalWording(pair(balance), viewer, oddName, t));
    // B (Onam ❤️) owes A (Дилноза).
    expect(sayOdd(30_000_000, 1)).toBe('Onam ❤️ sizga 300 000 soʻm qarzdor');
    expect(sayOdd(30_000_000, 2)).toBe('Siz qarzdorsiz: 300 000 soʻm. Qarz egasi — Дилноза');
    expect(sayOdd(30_000_000, 3)).toBe('Onam ❤️ qarzdor: 300 000 soʻm. Qarz egasi — Дилноза');
    // A (Дилноза) owes B (Onam ❤️).
    expect(sayOdd(-30_000_000, 1)).toBe('Siz qarzdorsiz: 300 000 soʻm. Qarz egasi — Onam ❤️');
    expect(sayOdd(-30_000_000, 3)).toBe('Дилноза qarzdor: 300 000 soʻm. Qarz egasi — Onam ❤️');
    expect(sayOdd(0, 1)).toBe('Onam ❤️ bilan hisob-kitob teng');
    expect(sayOdd(0, 3)).toBe('Дилноза va Onam ❤️: hisob-kitob teng');
  });

  it('endings follow the rendered template, not the locale: ru / uz-Cyrl (empty) still get Uzbek endings', () => {
    for (const locale of ['ru', 'uz-Cyrl'] as const) {
      const tl = (key: Parameters<typeof translate>[1], params?: Parameters<typeof translate>[2]) => translate(locale, key, params);
      expect(plain(internalWording(pair(30_000_000), 3, nameOf, tl))).toBe('Jasur Dilnozaga 300 000 soʻm qarzdor');
      expect(plain(internalWording(pair(30_000_000), 2, nameOf, tl))).toBe('Siz Dilnozaga 300 000 soʻm qarzdorsiz');
    }
  });
});

describe('debt movements', () => {
  const now = new Date('2026-11-15T07:00:00Z'); // 12:00 in Tashkent
  const ctx = {
    accounts: [makeAccount({ id: 1, currency: 'UZS' }), makeAccount({ id: 2, currency: 'USD' }), makeAccount({ id: 3, currency: 'UZS', archived: true })],
    categories: [
      makeCategory({ id: 10, kind: 'expense' }),
      makeCategory({ id: 11, kind: 'expense', systemKey: 'debt_writeoff' }),
      makeCategory({ id: 12, kind: 'income', systemKey: 'debt_forgiven' }),
    ],
    timezone: 'Asia/Tashkent',
    now,
  };
  const lent = makeDebt({ id: 77, kind: 'external', direction: 'lent', balanceMinor: 150_000_000 });
  const borrowed = makeDebt({ id: 78, kind: 'external', direction: 'borrowed', balanceMinor: 27_000_000 });
  const form = (patch: Partial<MovementForm> = {}): MovementForm => ({ amount: '100 000', accountId: 1, categoryId: null, day: '2026-11-15', note: '', ...patch });

  it('offers the actions that make sense for each direction', () => {
    expect(actionsFor('lent')).toEqual(['more', 'repaid', 'writeOff', 'surcharge']);
    expect(actionsFor('borrowed')).toEqual(['more', 'repaid', 'purchase', 'forgiven']);
  });

  it.each<[typeof lent, MovementAction, string]>([
    [lent, 'more', 'debt_out'],
    [lent, 'repaid', 'debt_in'],
    [lent, 'writeOff', 'debt_charge'],
    [borrowed, 'more', 'debt_in'],
    [borrowed, 'repaid', 'debt_out'],
    [borrowed, 'purchase', 'debt_charge'],
    [borrowed, 'forgiven', 'debt_charge'],
  ])('%#: %s → %s', (debt, action, type) => {
    expect(movementType(debt.direction!, action)).toBe(type);
  });

  it('money movements send the account and the debt, never a category', () => {
    const { body } = buildMovementBody(lent, 'repaid', form({ note: ' birinchi qismi ' }), ctx, 'c1');
    expect(body).toEqual({ type: 'debt_in', amountMinor: 10_000_000, accountId: 1, debtId: 77, occurredAt: now.toISOString(), clientId: 'c1', note: 'birinchi qismi' });
    expect(buildMovementBody(borrowed, 'repaid', form(), ctx, 'c').body).toMatchObject({ type: 'debt_out', accountId: 1, debtId: 78 });
    expect(buildMovementBody(borrowed, 'more', form(), ctx, 'c').body).toMatchObject({ type: 'debt_in', accountId: 1 });
    expect(buildMovementBody(lent, 'more', form(), ctx, 'c').body).toMatchObject({ type: 'debt_out', accountId: 1 });
  });

  it('charges send a category and no account (expense for purchase / write-off, income when forgiven)', () => {
    const purchase = buildMovementBody(borrowed, 'purchase', form({ categoryId: 10, accountId: 1 }), ctx, 'c').body!;
    expect(purchase).toMatchObject({ type: 'debt_charge', categoryId: 10, debtId: 78 });
    expect(purchase).not.toHaveProperty('accountId');
    expect(buildMovementBody(lent, 'writeOff', form({ categoryId: 11 }), ctx, 'c').body).toMatchObject({ type: 'debt_charge', categoryId: 11 });
    expect(buildMovementBody(borrowed, 'forgiven', form({ categoryId: 12 }), ctx, 'c').body).toMatchObject({ type: 'debt_charge', categoryId: 12 });
    // Wrong kind or missing category.
    expect(buildMovementBody(borrowed, 'forgiven', form({ categoryId: 10 }), ctx, 'c').errors).toEqual({ category: 'kind_mismatch' });
    expect(buildMovementBody(borrowed, 'purchase', form({ categoryId: null }), ctx, 'c').errors).toEqual({ category: 'required' });
  });

  it('refuses paying back more than is owed, but more lending is unlimited', () => {
    expect(buildMovementBody(borrowed, 'repaid', form({ amount: '270 001' }), ctx, 'c').errors).toEqual({ amount: 'overpay' });
    expect(buildMovementBody(borrowed, 'repaid', form({ amount: '270 000' }), ctx, 'c').errors).toEqual({});
    expect(buildMovementBody(borrowed, 'forgiven', form({ amount: '300 000', categoryId: 12 }), ctx, 'c').errors).toEqual({ amount: 'overpay' });
    expect(buildMovementBody(borrowed, 'more', form({ amount: '9 000 000' }), ctx, 'c').errors).toEqual({});
  });

  it('needs an active account in the debt currency, a valid amount and no future day', () => {
    expect(buildMovementBody(lent, 'repaid', form({ accountId: null }), ctx, 'c').errors).toEqual({ account: 'required' });
    expect(buildMovementBody(lent, 'repaid', form({ accountId: 3 }), ctx, 'c').errors).toEqual({ account: 'required' });
    expect(buildMovementBody(lent, 'repaid', form({ accountId: 2 }), ctx, 'c').errors).toEqual({ account: 'currency' });
    expect(buildMovementBody(lent, 'repaid', form({ amount: '' }), ctx, 'c').errors).toEqual({ amount: 'required' });
    expect(buildMovementBody(lent, 'repaid', form({ amount: '0' }), ctx, 'c').errors).toEqual({ amount: 'positive' });
    expect(buildMovementBody(lent, 'repaid', form({ day: '2026-11-16' }), ctx, 'c').errors).toEqual({ day: 'future' });
  });
});

describe('opening a debt', () => {
  const now = new Date('2026-11-15T07:00:00Z');
  const ctx = {
    accounts: [makeAccount({ id: 1, currency: 'UZS' }), makeAccount({ id: 2, currency: 'USD' })],
    counterparties: [makeCounterparty({ id: 40, name: 'Aziz aka' }), makeCounterparty({ id: 41, archived: true })],
    timezone: 'Asia/Tashkent',
    now,
  };
  const base: DebtFormState = {
    variant: 'lent',
    counterpartyId: 40,
    newCounterparty: false,
    cpName: '',
    cpKind: 'person',
    cpPhone: '',
    amount: '',
    accountId: null,
    currency: 'UZS',
    title: '',
    memberId: 5,
    day: '2026-11-15',
    dueOn: '',
    planOn: false,
    planAmount: '',
    planDay: null,
  };

  it('without a first movement: no initial, the currency is sent', () => {
    expect(buildDebtCreateBody(base, ctx)).toEqual({
      errors: {},
      body: { direction: 'lent', counterpartyId: 40, memberId: 5, openedOn: '2026-11-15', currency: 'UZS' },
    });
  });

  it('with a first movement: amount and account together, read in the account currency', () => {
    const { body } = buildDebtCreateBody({ ...base, amount: '300', accountId: 2 }, ctx);
    expect(body).toMatchObject({ initial: { amountMinor: 30_000, accountId: 2, occurredAt: now.toISOString() } });
    expect(body).not.toHaveProperty('currency');
    expect(buildDebtCreateBody({ ...base, amount: '300' }, ctx).errors).toEqual({ account: 'required' });
  });

  it('creates the counterparty inline (shop credit is "borrowed" from a shop)', () => {
    const { body, errors } = buildDebtCreateBody(
      { ...base, variant: 'shop', newCounterparty: true, cpName: '  Baraka doʻkoni ', cpKind: 'shop', cpPhone: '+998 90 123-45-67' },
      ctx,
    );
    expect(errors).toEqual({});
    expect(body).toMatchObject({ direction: 'borrowed', counterparty: { name: 'Baraka doʻkoni', kind: 'shop', phone: '+998901234567' } });
    expect(body).not.toHaveProperty('counterpartyId');
    expect(buildDebtCreateBody({ ...base, newCounterparty: true }, ctx).errors).toEqual({ cpName: 'required' });
    expect(buildDebtCreateBody({ ...base, newCounterparty: true, cpName: 'X', cpPhone: '12ab' }, ctx).errors).toEqual({ cpPhone: 'invalid' });
    // An archived counterparty cannot be picked.
    expect(buildDebtCreateBody({ ...base, counterpartyId: 41 }, ctx).errors).toEqual({ counterparty: 'required' });
  });

  it('a monthly plan needs amount and day together', () => {
    expect(buildDebtCreateBody({ ...base, planOn: true }, ctx).errors).toEqual({ planAmount: 'required', planDay: 'required' });
    expect(buildDebtCreateBody({ ...base, planOn: true, planAmount: '1 450 000' }, ctx).errors).toEqual({ planDay: 'required' });
    const { body } = buildDebtCreateBody({ ...base, variant: 'bank', planOn: true, planAmount: '1 450 000', planDay: 15 }, ctx);
    expect(body).toMatchObject({ direction: 'borrowed', planAmountMinor: 145_000_000, planDay: 15 });
    // Switched off: nothing is sent even if the fields still hold values.
    expect(buildDebtCreateBody({ ...base, planOn: false, planAmount: '5', planDay: 3 }, ctx).body).not.toHaveProperty('planDay');
  });

  it('due date not before the opening day; title length', () => {
    expect(buildDebtCreateBody({ ...base, dueOn: '2026-11-14' }, ctx).errors).toEqual({ dueOn: 'before_opened' });
    expect(buildDebtCreateBody({ ...base, dueOn: '2026-12-01' }, ctx).body).toMatchObject({ dueOn: '2026-12-01' });
    expect(buildDebtCreateBody({ ...base, title: 'x'.repeat(121) }, ctx).errors).toEqual({ title: 'too_long' });
  });

  it('money moving now: initial with the account (as before)', () => {
    const { body } = buildDebtCreateBody({ ...base, start: 'now', amount: '300', accountId: 2 }, ctx);
    expect(body!.initial).toEqual({ amountMinor: 30_000, accountId: 2, occurredAt: now.toISOString() });
    expect(body).not.toHaveProperty('currency');
  });

  it('an existing debt: initial without an account, in the chosen currency; the amount is required', () => {
    // A previously picked account is ignored: nothing moves, so no account is sent.
    const { body, errors } = buildDebtCreateBody({ ...base, start: 'existing', amount: '1 200 000', accountId: 2, currency: 'UZS' }, ctx);
    expect(errors).toEqual({});
    expect(body).toEqual({
      direction: 'lent',
      counterpartyId: 40,
      memberId: 5,
      openedOn: '2026-11-15',
      currency: 'UZS',
      initial: { amountMinor: 120_000_000, occurredAt: now.toISOString() },
    });
    expect(body!.initial).not.toHaveProperty('accountId');
    expect(buildDebtCreateBody({ ...base, start: 'existing', amount: '' }, ctx).errors).toEqual({ amount: 'required' });
    expect(buildDebtCreateBody({ ...base, start: 'existing', amount: '12.5', currency: 'USD' }, ctx).body!.initial).toEqual({ amountMinor: 1250, occurredAt: now.toISOString() });
  });
});

describe('starting balance and surcharge on a debt', () => {
  const now = new Date('2026-11-15T07:00:00Z');
  const ctx = {
    accounts: [makeAccount({ id: 1, currency: 'UZS' })],
    categories: [makeCategory({ id: 10, kind: 'expense' }), makeCategory({ id: 13, kind: 'income', systemKey: 'other_income' })],
    timezone: 'Asia/Tashkent',
    now,
  };
  const lent = makeDebt({ id: 77, kind: 'external', direction: 'lent', balanceMinor: 0 });
  const form = (patch: Partial<MovementForm> = {}): MovementForm => ({ amount: '250 000', accountId: 1, categoryId: 10, day: '2026-11-15', note: '', ...patch });

  it('a starting balance is a debt_opening with the debt only — no account, no category — even on a settled debt', () => {
    expect(movementType('lent', 'opening')).toBe('debt_opening');
    expect(movementType('borrowed', 'opening')).toBe('debt_opening');
    expect(buildMovementBody(lent, 'opening', form(), ctx, 'c1')).toEqual({
      errors: {},
      body: { type: 'debt_opening', amountMinor: 25_000_000, debtId: 77, occurredAt: now.toISOString(), clientId: 'c1' },
    });
    expect(buildMovementBody(lent, 'opening', form({ accountId: null, categoryId: null }), ctx, 'c').errors).toEqual({});
  });

  it('"Ustama" on money lent: an income-category debt_charge, Boshqa daromad preselected', () => {
    expect(movementType('lent', 'surcharge')).toBe('debt_charge');
    expect(defaultMovementCategory('surcharge', ctx.categories)).toBe(13);
    const { body } = buildMovementBody(lent, 'surcharge', form({ categoryId: 13 }), ctx, 'c');
    expect(body).toMatchObject({ type: 'debt_charge', categoryId: 13, debtId: 77, amountMinor: 25_000_000 });
    expect(body).not.toHaveProperty('accountId');
    expect(buildMovementBody(lent, 'surcharge', form({ categoryId: 10 }), ctx, 'c').errors).toEqual({ category: 'kind_mismatch' });
  });
});

describe('paying back a family debt', () => {
  const accounts = [
    makeAccount({ id: 1, ownerMemberId: 5, currency: 'USD', sortOrder: 0 }),
    makeAccount({ id: 2, ownerMemberId: 5, currency: 'UZS', sortOrder: 3 }),
    makeAccount({ id: 3, ownerMemberId: 5, currency: 'UZS', sortOrder: 1, archived: true }),
    makeAccount({ id: 4, ownerMemberId: 6, currency: 'UZS', sortOrder: 2 }),
    makeAccount({ id: 5, ownerMemberId: 6, currency: 'UZS', sortOrder: 1 }),
  ];
  // > 0: B (6) owes A (5).
  const debt = makeDebt({ kind: 'internal', memberAId: 5, memberBId: 6, balanceMinor: 1_000, currency: 'UZS' });

  it('from the debtor’s first active account to the creditor’s, in the debt currency', () => {
    const repay = repayAccounts(debt, accounts);
    expect(repay).toEqual({ debtorId: 6, creditorId: 5, fromId: 5, toId: 2 });
    expect(repayLink(repay)).toBe('/tx/new?type=transfer&loan=repay&from=5&to=2');
    expect(repayAccounts({ ...debt, balanceMinor: -1_000 }, accounts)).toMatchObject({ debtorId: 5, creditorId: 6, fromId: 2, toId: 5 });
  });

  it('without both accounts: a plain transfer form; nothing when settled', () => {
    const repay = repayAccounts({ ...debt, currency: 'USD' }, accounts);
    expect(repay).toEqual({ debtorId: 6, creditorId: 5, fromId: null, toId: 1 });
    // A missing side is not filled with the viewer's default account, and no loan is preselected.
    expect(repayLink(repay)).toBe('/tx/new?type=transfer');
    expect(repayLink({ ...repay!, toId: null })).toBe('/tx/new?type=transfer');
    expect(repayAccounts({ ...debt, balanceMinor: 0 }, accounts)).toBeNull();
  });
});

describe('editing a counterparty', () => {
  const original = makeCounterparty({ id: 40, name: 'Aziz aka', kind: 'person', phone: '+998901234567', note: '' });

  it('sends what changed plus the kind; an emptied phone is null', () => {
    const { body, changed } = buildCounterpartyUpdate(original, { name: ' Aziz Karimov ', kind: 'person', phone: '', note: 'qoʻshni' });
    expect(changed).toBe(true);
    expect(body).toEqual({ kind: 'person', name: 'Aziz Karimov', phone: null, note: 'qoʻshni' });
    expect(buildCounterpartyUpdate(original, { name: 'Aziz aka', kind: 'shop', phone: '+998 90 123-45-67', note: '' })).toEqual({ errors: {}, body: { kind: 'shop' }, changed: true });
  });

  it('nothing changed → nothing to save; invalid input is refused', () => {
    expect(buildCounterpartyUpdate(original, { name: 'Aziz aka', kind: 'person', phone: '+998901234567', note: '' }).changed).toBe(false);
    expect(buildCounterpartyUpdate(original, { name: ' ', kind: 'person', phone: '12', note: 'x'.repeat(301) }).errors).toEqual({ name: 'required', phone: 'invalid', note: 'too_long' });
  });

  it('archived ones go last, and are never offered when opening a debt', () => {
    const list = [makeCounterparty({ id: 1, name: 'Bek', archived: true }), makeCounterparty({ id: 2, name: 'Zafar' }), makeCounterparty({ id: 3, name: 'Anvar' })];
    expect(sortForManagement(list).map((c) => c.id)).toEqual([3, 2, 1]);
    expect(sortCounterparties(list, 'person').map((c) => c.id)).toEqual([3, 2]);
  });
});

describe('dictionary', () => {
  it('the new texts keep the Uzbek letters', () => {
    expect(uz['debt.action.borrowedPurchase']).toBe('Nasiyaga xarid');
    expect(uz['debt.left.settled']).toContain('toʻliq');
  });
});
