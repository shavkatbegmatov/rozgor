import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { uz } from '../../i18n/uz';
import type { MockOptions } from '../../api/mock';
import type { Transaction } from '../../api/types';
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
    accounts: [{ id: 1, name: 'Naqd', type: 'cash', currency: 'UZS', ownerMemberId: 7, cardLast4: null, balanceMinor: 0, sortOrder: 0, archived: false, createdAt: '2026-01-01T00:00:00Z' }],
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
    // Not offered on another member's plain expense, nor where a link would be refused.
    const plain = makeTx({ type: 'expense', categoryId: 5, createdBy: 8 });
    expect(secretOffered(stateFromTransactionWithMeaning(plain, 'Asia/Tashkent', null), plain, 7)).toBe(false);
    const withReceipt = makeTx({ type: 'expense', categoryId: 5, createdBy: 7, receiptRef: 'UZ1:1:20261115143205:1' });
    expect(secretOffered(stateFromTransactionWithMeaning(withReceipt, 'Asia/Tashkent', null), withReceipt, 7)).toBe(false);
  });
});
