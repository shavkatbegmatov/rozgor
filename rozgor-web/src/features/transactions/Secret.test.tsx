import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { uz } from '../../i18n/uz';
import type { FetchLike } from '../../api/client';
import type { MockOptions } from '../../api/mock';
import { BANK_SAMPLES, bankClientId } from '../../api/mockSmart';
import type { Transaction } from '../../api/types';
import { offlineEligible } from '../../offline/queue';
import { makeTx } from '../../test/fixtures';
import { recordingMock, renderWithApp } from '../../test/render';
import { buildCreateBody, buildUpdateBody, secretOffered, stateFromTransactionWithMeaning, validateTxForm, type TxContext, type TxFormState } from './form';

/** 20 November 2026, 14:00 in Tashkent. */
const NOW = new Date('2026-11-20T09:00:00Z');

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

const fill = (key: keyof typeof uz, params: Record<string, string | number> = {}) =>
  Object.entries(params).reduce<string>((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), uz[key]);

async function open(route: string, options: MockOptions = {}) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  renderWithApp(<App />, mock.fetch, undefined, route);
  return { user, mock };
}

describe('secret expense — the author', () => {
  it('records it with a reveal day, without loan or service links, and sees it with a badge', async () => {
    const { user, mock } = await open('/tx/new');
    const amount = await screen.findByLabelText(uz['tx.amount']);
    await user.type(amount, '750000');
    await user.click(await screen.findByRole('radio', { name: 'Sovgʻalar' }));
    await user.click(screen.getByRole('checkbox', { name: new RegExp(uz['tx.secret']) }));
    // A week ahead by default; the user picks the birthday.
    const day = screen.getByLabelText(uz['tx.secretUntil']);
    expect(day).toHaveValue('2026-11-27');
    await user.clear(day);
    await user.type(day, '2026-12-25');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));

    await waitFor(() => expect(mock.find('POST', /\/transactions$/)).toHaveLength(1));
    const [post] = mock.find('POST', /\/transactions$/);
    expect(post!.status).toBe(201);
    const body = post!.body as Record<string, unknown>;
    expect(body).toMatchObject({ type: 'expense', amountMinor: 75_000_000, secretUntil: '2026-12-25' });
    expect(body.internalDebt).toBeUndefined();
    expect(body.utilityServiceId).toBeUndefined();
    const saved = post!.response as Transaction;
    expect(saved).toMatchObject({ secret: true, secretUntil: '2026-12-25', categoryId: body.categoryId });
  });

  it('sees the real category with "sirli · …gacha" in the history; the totals keep it in the bucket', async () => {
    const mock = recordingMock();
    const api = (path: string, init?: RequestInit) => mock.fetch(new Request(`http://app.test/api/v1${path}`, init)).then((r) => r.json() as Promise<unknown>);
    const me = (await api('/me')) as { households: { id: number }[] };
    const hid = me.households[0]!.id;
    const categories = ((await api(`/households/${hid}/categories?includeArchived=true`)) as { items: { id: number; name: string }[] }).items;
    const gifts = categories.find((c) => c.name === 'Sovgʻalar')!.id;
    const accounts = ((await api(`/households/${hid}/accounts`)) as { items: { id: number; currency: string }[] }).items;
    const tx = (await api(`/households/${hid}/transactions`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ type: 'expense', amountMinor: 75_000_000, accountId: accounts.find((a) => a.currency === 'UZS')!.id, categoryId: gifts, note: 'Velosiped', secretUntil: '2026-12-25' }),
    })) as Transaction;
    expect(tx).toMatchObject({ secret: true, secretUntil: '2026-12-25', categoryId: gifts, note: 'Velosiped' });
    const summary = (await api(`/households/${hid}/summary?from=2026-11-20T00:00:00Z&to=2026-11-21T00:00:00Z`)) as { byCategory: { categoryId: number; amountMinor: number }[] };
    const bucket = ((await api(`/households/${hid}/categories?includeArchived=true`)) as { items: { id: number; systemKey: string | null }[] }).items.find((c) => c.systemKey === 'secret')!.id;
    expect(summary.byCategory.find((c) => c.categoryId === bucket)?.amountMinor).toBe(75_000_000);
    expect(summary.byCategory.find((c) => c.categoryId === gifts)).toBeUndefined();

    renderWithApp(<App />, mock.fetch, undefined, '/history');
    const row = await screen.findByRole('link', { name: /sirli · 25-dekabrgacha/ });
    expect(row).toHaveTextContent('Sovgʻalar');
    expect(row).toHaveTextContent('Velosiped');
  });
});

describe('secret expense — another member', () => {
  it('is "Sirli xarajat" in the history, without its note, and read-only with a notice', async () => {
    const { user } = await open('/history', { secretSeed: true });
    const row = await screen.findByRole('link', { name: new RegExp(uz['secret.title']) });
    expect(screen.queryByText(/Dilnozaga/)).not.toBeInTheDocument();
    expect(screen.queryByText(/sirli ·/)).not.toBeInTheDocument();
    await user.click(row);
    expect(await screen.findByText(fill('tx.secretInfoOther', { name: 'Jasur' }))).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: uz['tx.delete'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: uz['common.save'] })).not.toBeInTheDocument();
    expect(screen.queryByText(/Dilnozaga/)).not.toBeInTheDocument();
    expect(screen.queryByRole('checkbox', { name: new RegExp(uz['tx.secret']) })).not.toBeInTheDocument();
  });

  it('is not listed among categories to manage', async () => {
    await open('/settings/categories', { secretSeed: true });
    expect(await screen.findByText('Oziq-ovqat')).toBeInTheDocument();
    expect(screen.queryByText(uz['secret.title'])).not.toBeInTheDocument();
  });
});

describe('secret expense — form rules', () => {
  const ctx: TxContext = {
    accounts: [{ id: 1, name: 'Naqd', type: 'cash', currency: 'UZS', ownerMemberId: 7, cardLast4: null, balanceMinor: 0, sortOrder: 0, allowNegative: false, archived: false, createdAt: '2026-01-01T00:00:00Z', reconciledUntil: null }],
    categories: [{ id: 5, kind: 'expense', parentId: null, name: 'Sovgʻalar', icon: 'gift', systemKey: 'gifts', sortOrder: 0, archived: false }],
    fallbackCurrency: 'UZS',
    timezone: 'Asia/Tashkent',
    now: NOW,
  };
  const state: TxFormState = { type: 'expense', amount: '1000', toAmount: '', categoryId: 5, accountId: 1, toAccountId: null, day: '2026-11-20', memberId: 9, note: 'Soat', expenseLoan: true, utilityServiceId: null, secretUntil: '2026-12-25' };

  it('sends the day and drops the loan link', () => {
    const { body } = buildCreateBody(state, ctx, 'k');
    expect(body).toMatchObject({ secretUntil: '2026-12-25', categoryId: 5, note: 'Soat' });
    expect(body?.internalDebt).toBeUndefined();
  });

  it('needs a day after today and within a year', () => {
    expect(validateTxForm({ ...state, secretUntil: '2026-11-20' }, ctx).errors).toEqual({ secretUntil: 'secret_range' });
    expect(validateTxForm({ ...state, secretUntil: '2027-11-22' }, ctx).errors).toEqual({ secretUntil: 'secret_range' });
    expect(validateTxForm({ ...state, secretUntil: '' }, ctx).errors).toEqual({ secretUntil: 'required' });
    expect(validateTxForm({ ...state, secretUntil: '2027-11-21' }, ctx).errors).toEqual({});
  });

  it('the author opens, moves or keeps the day; others are never offered it', () => {
    const mine = makeTx({ type: 'expense', categoryId: 5, accountId: 1, createdBy: 7, secret: true, secretUntil: '2026-12-25', occurredAt: '2026-11-19T10:00:00Z' });
    const edit = stateFromTransactionWithMeaning(mine, 'Asia/Tashkent', null);
    expect(edit.secretUntil).toBe('2026-12-25');
    expect(secretOffered(edit, mine, 7)).toBe(true);
    expect(buildUpdateBody(mine, { ...edit, note: 'x' }, ctx).body).toEqual({ note: 'x' });
    expect(buildUpdateBody(mine, { ...edit, secretUntil: null }, ctx).body).toEqual({ secretUntil: null });
    expect(buildUpdateBody(mine, { ...edit, secretUntil: '2027-01-01' }, ctx).body).toEqual({ secretUntil: '2027-01-01' });

    const theirs = makeTx({ type: 'expense', categoryId: 99, accountId: 1, createdBy: 8, secret: true, secretUntil: null });
    const seen = stateFromTransactionWithMeaning(theirs, 'Asia/Tashkent', null);
    expect(seen.secretUntil).toBeUndefined();
    expect(secretOffered(seen, theirs, 7)).toBe(false);
    // Only on creation: never offered on an expense that is not secret already — mine or another's.
    const plain = makeTx({ type: 'expense', categoryId: 5, createdBy: 8 });
    expect(secretOffered(stateFromTransactionWithMeaning(plain, 'Asia/Tashkent', null), plain, 7)).toBe(false);
    const myPlain = makeTx({ type: 'expense', categoryId: 5, createdBy: 7 });
    expect(secretOffered(stateFromTransactionWithMeaning(myPlain, 'Asia/Tashkent', null), myPlain, 7)).toBe(false);
    expect(buildUpdateBody(myPlain, { ...stateFromTransactionWithMeaning(myPlain, 'Asia/Tashkent', null), note: 'x' }, ctx).body).toEqual({ note: 'x' });
  });

  it('a secret expense never waits in the offline queue', () => {
    const body = buildCreateBody(state, ctx, '0b9c3f9e-5d2a-4c1b-8a3e-2f1d4c5b6a71').body!;
    expect(offlineEligible(body)).toBe(false);
    expect(offlineEligible(buildCreateBody({ ...state, secretUntil: null, expenseLoan: false }, ctx, '0b9c3f9e-5d2a-4c1b-8a3e-2f1d4c5b6a71').body!)).toBe(true);
  });
});

describe('secret expense — a bank message', () => {
  it('"Sirli" is offered at once; turned on after a failed save it gets a new key and is never queued offline', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ smartSeed: true });
    const keys: string[] = [];
    let failures = 2;
    const fetch: FetchLike = async (request) => {
      if (request.method === 'POST' && new URL(request.url).pathname.endsWith('/transactions')) {
        keys.push(((await request.clone().json()) as { clientId: string }).clientId);
        if (failures-- > 0) throw new TypeError('Failed to fetch');
      }
      return mock.fetch(request);
    };
    renderWithApp(<App />, fetch, undefined, '/tx/bank');
    await user.click(await screen.findByLabelText(uz['smart.bank.label']));
    await user.paste(BANK_SAMPLES.known);
    await user.click(screen.getByRole('button', { name: uz['smart.bank.parse'] }));
    await screen.findByLabelText(uz['tx.amount']);
    const secret = await screen.findByRole('checkbox', { name: new RegExp(uz['tx.secret']) });

    // A plain attempt fails: it may wait in the outbox.
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    expect(await screen.findByText(uz['error.network'])).toBeInTheDocument();
    expect(screen.getByRole('button', { name: uz['tx.toOutbox'] })).toBeInTheDocument();
    // Turned secret: the plain body is no longer offered for the outbox; a failed secret save is not either.
    await user.click(secret);
    expect(screen.queryByRole('button', { name: uz['tx.toOutbox'] })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(keys).toHaveLength(2));
    expect(await screen.findByText(uz['error.network'])).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: uz['tx.toOutbox'] })).not.toBeInTheDocument();
    // Saved at last — under a key of its own, not the message's (that would be a plain expense's).
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)[0]?.status).toBe(201));
    expect(keys[0]).toBe(bankClientId(BANK_SAMPLES.known));
    expect(keys[1]).not.toBe(keys[0]);
    expect(mock.find('POST', /\/transactions$/)[0]!.body).toMatchObject({ secretUntil: '2026-11-27' });
    expect(mock.find('POST', /\/transactions$/)[0]!.body).not.toHaveProperty('rememberPhrase');
  });

  it('a replay of a plain key asking for a secret is a conflict, never "saved"', async () => {
    const mock = recordingMock();
    const api = (path: string, init?: RequestInit) => mock.fetch(new Request(`http://app.test/api/v1${path}`, init));
    const me = (await (await api('/me')).json()) as { households: { id: number }[] };
    const hid = me.households[0]!.id;
    const accounts = ((await (await api(`/households/${hid}/accounts`)).json()) as { items: { id: number; currency: string }[] }).items;
    const categories = ((await (await api(`/households/${hid}/categories`)).json()) as { items: { id: number; name: string }[] }).items;
    const body = { type: 'expense', amountMinor: 100, accountId: accounts.find((a) => a.currency === 'UZS')!.id, categoryId: categories.find((c) => c.name === 'Sovgʻalar')!.id, clientId: '0b9c3f9e-5d2a-4c1b-8a3e-2f1d4c5b6a72' };
    const post = (b: object) => api(`/households/${hid}/transactions`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(b) });
    expect((await post(body)).status).toBe(201);
    expect((await post({ ...body, secretUntil: '2026-12-25' })).status).toBe(409);
    expect((await post(body)).status).toBe(200);
  });
});
