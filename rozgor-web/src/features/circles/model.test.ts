import { describe, expect, it } from 'vitest';
import { ApiError } from '../../api/errors';
import type { Circle, Household, PotDetail, PotEntry } from '../../api/types';
import { uz } from '../../i18n/uz';
import { translateCircle } from './i18n';
import { circleErrorKey } from './errors';
import {
  buildEntryCreate,
  buildEntryPatch,
  buildPotCreate,
  buildPotUpdate,
  canManagePot,
  entryPrefill,
  householdActions,
  monthlyByMember,
  positionText,
  potFormFrom,
  potSummaryText,
  settlementQuery,
  type EntryFormState,
  type PotFormState,
} from './model';
import { uzCircle } from './strings';

const t = (key: Parameters<typeof translateCircle>[1], params?: Record<string, string | number>) => translateCircle('uz', key, params);
const collapse = (s: string) => s.replace(/\s/g, ' ');

describe('position wording', () => {
  const p = (netMinor: number, mine: boolean, mineCount = 1, label = 'Akamlar') => collapse(positionText(t, { netMinor, currency: 'UZS', mine, label, mineCount }));

  it('my single household: owed to me, I owe, settled', () => {
    expect(p(25_000_000, true)).toBe('Sizga 250 000 soʻm qaytishi kerak');
    expect(p(-25_000_000, true)).toBe('Siz 250 000 soʻm berishingiz kerak');
    expect(p(0, true)).toBe('Hisob-kitob teng');
  });

  it('another household: they are owed, they owe, settled', () => {
    expect(p(25_000_000, false)).toBe('Akamlar: ularga 250 000 soʻm qaytishi kerak');
    expect(p(-25_000_000, false)).toBe('Akamlar: ular 250 000 soʻm berishi kerak');
    expect(p(0, false)).toBe('Akamlar: hisob-kitob teng');
  });

  it('acting for two households in the same pot: each sentence names its household', () => {
    expect(p(45_000_000, true, 2, 'Dilnoza va Jasur')).toBe('Dilnoza va Jasur: sizga 450 000 soʻm qaytishi kerak');
    expect(p(-300_000_000, true, 2, 'Ota-onam')).toBe('Ota-onam: siz 3 000 000 soʻm berishingiz kerak');
    expect(p(0, true, 2, 'Ota-onam')).toBe('Ota-onam: hisob-kitob teng');
  });

  it('a BigInt net (a display-only sum) is worded exactly', () => {
    expect(collapse(positionText(t, { netMinor: 485_000_001n, currency: 'UZS', mine: true, label: '', mineCount: 1 }))).toBe('Sizga 4 850 000,01 soʻm qaytishi kerak');
  });

  it('a pot I do not take part in', () => {
    expect(potSummaryText(t, { myNetMinor: null, currency: 'UZS' })).toBe(uzCircle['pos.notMember']);
    expect(collapse(potSummaryText(t, { myNetMinor: -100, currency: 'USD' }))).toBe('Siz 1 $ berishingiz kerak');
  });
});

const ORDER = [1, 2, 3];
const potState = (over: Partial<PotFormState> = {}): PotFormState => ({
  kind: 'event',
  title: ' Ukamning toʻyi ',
  householdId: 1,
  currency: 'UZS',
  startsOn: '2026-11-15',
  note: '',
  members: { 1: 1, 2: 1, 3: 1 },
  unequal: false,
  custodianId: null,
  monthly: '',
  ...over,
});

describe('pot form', () => {
  it('equal shares: everyone weight 1, whatever was typed in the hidden steppers', () => {
    const { body } = buildPotCreate(potState({ members: { 1: 5, 2: 1, 3: 0 } }), ORDER);
    expect(body).toEqual({
      kind: 'event',
      title: 'Ukamning toʻyi',
      householdId: 1,
      currency: 'UZS',
      startsOn: '2026-11-15',
      members: [
        { householdId: 1, weight: 1 },
        { householdId: 2, weight: 1 },
        { householdId: 3, weight: 1 },
      ],
    });
  });

  it('unequal shares, and a keeper with share 0', () => {
    const { body } = buildPotCreate(potState({ unequal: true, members: { 1: 1, 2: 0, 3: 2 } }), ORDER);
    expect(body?.members).toEqual([
      { householdId: 1, weight: 1 },
      { householdId: 2, weight: 0 },
      { householdId: 3, weight: 2 },
    ]);
  });

  it('needs two households and at least one share', () => {
    expect(buildPotCreate(potState({ members: { 1: 1 } }), ORDER).errors).toEqual({ members: true });
    expect(buildPotCreate(potState({ unequal: true, members: { 1: 0, 2: 0 } }), ORDER).errors).toEqual({ weights: true });
    expect(buildPotCreate(potState({ title: '  ' }), ORDER).errors).toEqual({ title: true });
  });

  it('fund fields go only with a fund', () => {
    const event = buildPotCreate(potState({ custodianId: 2, monthly: '500 000' }), ORDER).body!;
    expect(event).not.toHaveProperty('custodianHouseholdId');
    expect(event).not.toHaveProperty('monthlyMinor');
    const fund = buildPotCreate(potState({ kind: 'fund', custodianId: 2, monthly: '500 000', unequal: true, members: { 1: 1, 2: 1, 3: 0 } }), ORDER).body!;
    expect(fund).toMatchObject({ kind: 'fund', custodianHouseholdId: 2, monthlyMinor: 50_000_000 });
    // The keeper must take part.
    expect(buildPotCreate(potState({ kind: 'fund', custodianId: 3, members: { 1: 1, 2: 1 } }), ORDER).errors).toEqual({ custodian: true });
    expect(buildPotCreate(potState({ kind: 'fund', monthly: '0' }), ORDER).errors).toEqual({ monthly: true });
  });

  it('editing sends only what changed', () => {
    const pot = {
      kind: 'fund',
      title: 'Ota-onaga yordam',
      note: '',
      currency: 'UZS',
      startsOn: '2026-10-06',
      createdByHouseholdId: 1,
      custodianHouseholdId: 2,
      monthlyMinor: 50_000_000,
      members: [
        { householdId: 1, weight: 1 },
        { householdId: 2, weight: 1 },
        { householdId: 3, weight: 0 },
      ],
    } as PotDetail;
    const state = potFormFrom(pot);
    expect(state).toMatchObject({ unequal: true, monthly: '500 000', custodianId: 2 });
    expect(buildPotUpdate(pot, state, ORDER).body).toEqual({});
    expect(buildPotUpdate(pot, { ...state, monthly: '', members: { ...state.members, 3: 1 } }, ORDER).body).toEqual({
      monthlyMinor: null,
      members: [
        { householdId: 1, weight: 1 },
        { householdId: 2, weight: 1 },
        { householdId: 3, weight: 1 },
      ],
    });
  });

  it('fund: a monthly contribution per household is the share times the weight (exact)', () => {
    expect(monthlyByMember({ monthlyMinor: 50_000_000, members: [{ householdId: 1, weight: 2 }, { householdId: 2, weight: 0 }, { householdId: 3, weight: 1 }] })).toEqual([
      { householdId: 1, amount: 100_000_000n },
      { householdId: 3, amount: 50_000_000n },
    ]);
  });
});

const entryState = (over: Partial<EntryFormState> = {}): EntryFormState => ({
  kind: 'expense',
  fromId: 1,
  toId: 2,
  amount: '1 200 000',
  occurredOn: '2026-11-15',
  note: ' toʻyxona ',
  record: false,
  accountId: null,
  categoryId: null,
  ...over,
});

describe('entry form', () => {
  it('an expense: no receiver, with its idempotency key', () => {
    expect(buildEntryCreate(entryState(), 'UZS', 'key-1').body).toEqual({
      kind: 'expense',
      fromHouseholdId: 1,
      amountMinor: 120_000_000,
      occurredOn: '2026-11-15',
      note: 'toʻyxona',
      clientId: 'key-1',
    });
  });

  it('a transfer names its receiver, never the sender itself', () => {
    expect(buildEntryCreate(entryState({ kind: 'transfer' }), 'UZS', 'k').body).toMatchObject({ kind: 'transfer', fromHouseholdId: 1, toHouseholdId: 2 });
    expect(buildEntryCreate(entryState({ kind: 'transfer', toId: 1 }), 'UZS', 'k').errors).toEqual({ to: true });
    expect(buildEntryCreate(entryState({ kind: 'transfer', toId: null }), 'UZS', 'k').errors).toEqual({ to: true });
  });

  it('`record` sends the chosen account and category, and both are required', () => {
    expect(buildEntryCreate(entryState({ record: true, accountId: 7, categoryId: 9 }), 'UZS', 'k').body?.record).toEqual({ accountId: 7, categoryId: 9 });
    expect(buildEntryCreate(entryState({ record: true, accountId: 7 }), 'UZS', 'k').errors).toEqual({ record: true });
    expect(buildEntryCreate(entryState({ record: false, accountId: 7, categoryId: 9 }), 'UZS', 'k').body).not.toHaveProperty('record');
  });

  it('amount must be positive', () => {
    expect(buildEntryCreate(entryState({ amount: '' }), 'UZS', 'k').errors).toEqual({ amount: true });
    expect(buildEntryCreate(entryState({ amount: '0' }), 'UZS', 'k').errors).toEqual({ amount: true });
  });

  it('editing sends only what changed', () => {
    const original = { kind: 'transfer', fromHouseholdId: 1, toHouseholdId: 2, amountMinor: 120_000_000, currency: 'UZS', occurredOn: '2026-11-15', note: 'toʻyxona' } as PotEntry;
    expect(buildEntryPatch(original, entryState({ kind: 'transfer' })).body).toEqual({});
    expect(buildEntryPatch(original, entryState({ kind: 'transfer', toId: 3, amount: '1 000 000' })).body).toEqual({ amountMinor: 100_000_000, toHouseholdId: 3 });
  });
});

describe('settlement → prefilled transfer', () => {
  it('round-trips through the query string, only with values that make sense', () => {
    const query = new URLSearchParams(settlementQuery({ fromHouseholdId: 3, toHouseholdId: 1, amountMinor: 300_000_000 }));
    expect(entryPrefill(query, [1, 3], [1, 2, 3])).toEqual({ kind: 'transfer', fromId: 3, toId: 1, amountMinor: 300_000_000n });
    // Not my household, not a member, a bad amount: ignored.
    expect(entryPrefill(new URLSearchParams('kind=transfer&from=2&to=9&amount=-5'), [1], [1, 2])).toEqual({ kind: 'transfer' });
  });
});

describe('who may do what', () => {
  const circle = (iAmAdmin: boolean): Circle => ({
    id: 1,
    name: 'Katta oila',
    archived: false,
    iAmAdmin,
    createdAt: '2026-11-01T00:00:00Z',
    households: [
      { householdId: 1, label: 'Biz', isAdmin: iAmAdmin, isMine: true, active: true },
      { householdId: 2, label: 'Akamlar', isAdmin: !iAmAdmin, isMine: false, active: true },
    ],
  });
  const me = (role: Household['myRole']) => [{ id: 1, myRole: role } as Household];

  it('the admin household`s owner: rename, admin rights, remove others; leave own', () => {
    expect(householdActions(circle(true), circle(true).households[1]!, me('owner'))).toEqual(['rename', 'makeAdmin', 'remove']);
    expect(householdActions(circle(true), circle(true).households[0]!, me('owner'))).toEqual(['rename', 'removeAdmin', 'leave']);
  });

  it('a plain member household`s owner: own label and leaving only', () => {
    expect(householdActions(circle(false), circle(false).households[1]!, me('owner'))).toEqual([]);
    expect(householdActions(circle(false), circle(false).households[0]!, me('owner'))).toEqual(['rename', 'leave']);
  });

  it('an adult acts in pots but does not manage the household`s place in the circle', () => {
    expect(householdActions(circle(false), circle(false).households[0]!, me('adult'))).toEqual([]);
    expect(canManagePot(circle(false), { createdByHouseholdId: 1 })).toBe(true);
    expect(canManagePot(circle(false), { createdByHouseholdId: 2 })).toBe(false);
    expect(canManagePot(circle(true), { createdByHouseholdId: 2 })).toBe(true);
  });
});

describe('error wording', () => {
  const err = (status: number, code: string, details?: Record<string, unknown>) => new ApiError(status, code, 'x', details);
  it('maps the contract`s codes to what the user was doing', () => {
    expect(circleErrorKey(err(409, 'conflict'), 'leave')).toBe('circle.err.openPosition');
    expect(circleErrorKey(err(409, 'conflict', { reason: 'open_position' }), 'leave')).toBe('circle.err.openPosition');
    expect(circleErrorKey(err(409, 'conflict', { reason: 'has_entries' }), 'leave')).toBe('circle.err.hasEntries');
    expect(circleErrorKey(err(409, 'conflict', { reason: 'custodian' }), 'leave')).toBe('circle.err.custodian');
    expect(circleErrorKey(err(409, 'conflict', { reason: 'unconfirmed_transfers' }), 'leave')).toBe('circle.err.unconfirmed');
    expect(circleErrorKey(err(409, 'conflict'), 'confirm')).toBe('entry.err.changed');
    expect(circleErrorKey(err(409, 'conflict'), 'pot')).toBe('pot.err.reopenLeft');
    expect(circleErrorKey(err(409, 'limit_reached', { limit: 'circle_households', max: 30 }), 'invite')).toBe('circle.err.householdsLimit');
    expect(circleErrorKey(err(409, 'limit_reached', { limit: 'circle_invites', max: 20 }), 'invite')).toBe('circle.err.inviteLimit');
    expect(circleErrorKey(err(409, 'last_owner'), 'admin')).toBe('circle.err.lastAdmin');
    expect(circleErrorKey(err(409, 'limit_reached', { limit: 'circles' }), 'circle')).toBe('circle.err.limit');
    expect(circleErrorKey(err(409, 'limit_reached'), 'pot')).toBe('pot.err.limit');
    expect(circleErrorKey(err(409, 'limit_reached'), 'invite')).toBe('circle.err.inviteLimit');
    expect(circleErrorKey(err(422, 'archived', { fields: { potId: 'closed' } }), 'entry')).toBe('pot.err.closed');
    expect(circleErrorKey(err(422, 'archived', { fields: { circleId: 'archived' } }), 'entry')).toBe('circle.err.archived');
    // Unknown cause: never "reopen the pot" (the circle may be the archived one).
    expect(circleErrorKey(err(422, 'archived'), 'entry')).toBe('pot.err.archivedUnknown');
    expect(circleErrorKey(err(422, 'validation_failed', { fields: { amountMinor: 'out_of_range' } }), 'entry')).toBe('entry.err.outOfRange');
    expect(circleErrorKey(err(409, 'limit_reached', { limit: 'pot_entries' }), 'entry')).toBe('entry.err.limit');
    expect(circleErrorKey(err(409, 'limit_reached', { limit: 'pending_transfers' }), 'entry')).toBe('entry.err.pendingLimit');
    expect(circleErrorKey(err(422, 'archived', { fields: { 'record.accountId': 'archived' } }), 'entry')).toBe('tx.err.accountArchived');
    expect(circleErrorKey(err(422, 'validation_failed', { fields: { members: 'has_entries' } }), 'pot')).toBe('pot.err.memberHasEntries');
    expect(circleErrorKey(err(503, 'telegram_not_configured'), 'invite')).toBe('error.telegram_not_configured');
  });
});

describe('circle dictionary (CLAUDE.md rule 8)', () => {
  const entries = Object.entries(uzCircle);
  it('redefines no main key', () => {
    expect(Object.keys(uzCircle).filter((k) => k in uz)).toEqual([]);
  });
  it('no ASCII apostrophes or look-alikes; oʻ / gʻ with U+02BB', () => {
    expect(entries.filter(([, v]) => /['`‘’]/.test(v))).toEqual([]);
    expect(entries.filter(([, v]) => /[oOgG]ʼ/.test(v))).toEqual([]);
  });
  it('says plainly what the other households can and cannot see', () => {
    expect(uzCircle['circle.privacy.body']).toContain('Ular faqat umumiy ishlarni koʻradi');
    expect(uzCircle['circle.privacy.body']).toContain('Hisoblaringiz, xarajatlaringiz va qarzlaringiz koʻrinmaydi');
    expect(uzCircle['circle.invite.privacy']).toContain('hisoblaringiz, xarajatlaringiz va qarzlaringiz koʻrinmaydi');
  });
});
