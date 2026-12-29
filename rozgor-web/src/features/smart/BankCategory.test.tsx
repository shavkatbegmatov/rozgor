import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { Account, Category } from '../../api/types';
import type { components } from '../../api/schema';
import { uz } from '../../i18n/uz';
import { recordingMock, renderWithApp } from '../../test/render';
import { rememberOffer } from './model';

// Where a bank message's category comes from (server rule: rozgor-api/internal/ledger/bankcategory.go).

type BankDraft = components['schemas']['BankDraft'];
type Mock = ReturnType<typeof recordingMock>;

// The seed is built relative to today and the messages carry dates of their own.
const NOW = new Date('2026-11-20T10:00:00+05:00');

beforeEach(() => {
  window.localStorage.clear();
  window.sessionStorage.clear();
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
  return () => vi.useRealTimers();
});

const message = (shop: string, sign = '➖', sum = '45.000,00') => `💸 To'lov\n${sign} ${sum} UZS\n📍 ${shop}\n💳 HUMOCARD *4417\n🕒 09:32 19.11.2026\n💰 1.426.851,28 UZS`;

let names: () => Promise<(name: string) => number>;
const type = (value: 'expense' | 'income' | 'transfer') => screen.getByRole('radio', { name: uz[`tx.type.${value}`] });

async function open(prepare: (api: { call: <T>(method: string, path: string, body?: unknown) => Promise<T>; category: (name: string) => number; account: (name: string) => number }) => Promise<void>) {
  const user = userEvent.setup({ advanceTimers: (ms) => vi.advanceTimersByTime(ms) });
  const mock: Mock = recordingMock({ smartSeed: true });
  const call = async <T,>(method: string, path: string, body?: unknown): Promise<T> => {
    const r = await mock.fetch(new Request(`http://app.test${path}`, { method, ...(body === undefined ? {} : { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }) }));
    expect(r.ok, `${method} ${path}`).toBe(true);
    return (await r.json()) as T;
  };
  const me = await call<{ households: { id: number }[] }>('GET', '/api/v1/me');
  const base = `/api/v1/households/${me.households[0]!.id}`;
  const { items: categories } = await call<{ items: Category[] }>('GET', `${base}/categories`);
  const { items: accounts } = await call<{ items: Account[] }>('GET', `${base}/accounts`);
  await prepare({
    call: (method, path, body) => call(method, `${base}${path}`, body),
    category: (name) => categories.find((c) => c.name === name)!.id,
    account: (name) => accounts.find((a) => a.name === name && !a.archived)!.id,
  });
  names = async () => {
    const { items } = await call<{ items: Account[] }>('GET', `${base}/accounts`);
    return (name) => items.find((a) => a.name === name && !a.archived)!.id;
  };
  renderWithApp(<App />, mock.fetch, undefined, '/tx/bank');
  const paste = async (text: string) => {
    await user.click(await screen.findByLabelText(uz['smart.bank.label']));
    await user.paste(text);
    await user.click(screen.getByRole('button', { name: uz['smart.bank.parse'] }));
  };
  return { user, mock, paste };
}

const checked = (name: string) => screen.findByRole('radio', { name, checked: true });
const remember = () => screen.getByRole('checkbox', { name: new RegExp(uz['tx.remember']) });

describe('a bank message’s category', () => {
  it('from a note rule: chosen, said, and not offered to be remembered once more', async () => {
    const { user, mock, paste } = await open(async (api) => {
      await api.call('POST', '/statement-rules', { kind: 'expense', match: 'contains', text: 'zoomarket', categoryId: api.category('Transport') });
    });
    await paste(message('ZOOMARKET PLUS 12'));
    await checked('Transport');
    expect(screen.getByText(uz['smart.bank.categoryRule'])).toBeInTheDocument();
    expect(remember()).not.toBeChecked();
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/transactions$/)[0]!.body).not.toHaveProperty('rememberPhrase');
  });

  it('from earlier entries with the same note: chosen and said; it may still be remembered', async () => {
    const { paste } = await open(async (api) => {
      for (const day of ['2026-11-10', '2026-11-12']) {
        await api.call('POST', '/transactions', { type: 'expense', amountMinor: 900_000, accountId: api.account('Humo karta'), categoryId: api.category('Transport'), note: 'PARK 7', occurredAt: `${day}T10:00:00Z` });
      }
    });
    await paste(message('PARK 7'));
    await checked('Transport');
    expect(screen.getByText(uz['smart.bank.categoryHistory'])).toBeInTheDocument();
    expect(remember()).toBeChecked();
  });

  it('a rule that calls it a transfer: opened as one with both accounts, and one press back to an expense', async () => {
    const { user, mock, paste } = await open(async (api) => {
      await api.call('POST', '/statement-rules', { kind: 'expense', match: 'exact', text: 'BRB P2P HUMODAN HUMO', accountId: api.account('Humo karta'), transferAccountId: api.account('Uzcard') });
    });
    await paste(`${message('BRB P2P HUMODAN HUMO')}\n\n${message('OLMA', '➖', '12.000,00')}`);
    await user.click(await screen.findByText(/BRB P2P HUMODAN HUMO/));
    expect(await screen.findByText(uz['smart.bank.ruleTransferOut'].replace('{account}', 'Uzcard'))).toBeInTheDocument();
    expect(screen.queryByText(uz['smart.bank.p2pHint'])).not.toBeInTheDocument();
    expect(screen.queryByText(uz['smart.bank.categoryHistory'])).not.toBeInTheDocument();
    expect(type('transfer')).toBeChecked();
    await user.click(screen.getByText(uz['smart.batch.backToList']));
    const row = (await screen.findByText(/BRB P2P HUMODAN HUMO/)).closest('button')!;
    expect(within(row).getByText(uz['smart.batch.transferBadge'])).toBeInTheDocument();
    expect(screen.queryByText(uz['smart.batch.p2pBadge'])).not.toBeInTheDocument();

    await user.click(row);
    await user.click(await screen.findByRole('radio', { name: uz['tx.type.expense'] }));
    await user.click(screen.getByRole('radio', { name: uz['tx.type.transfer'] }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)[0]?.status).toBe(201));
    const accounts = await names();
    const body = mock.find('POST', /\/transactions$/)[0]!.body as Record<string, unknown>;
    expect(body).toMatchObject({ type: 'transfer', amountMinor: 4_500_000, accountId: accounts('Humo karta'), toAccountId: accounts('Uzcard'), statedBalanceMinor: 142_685_128, statedBalanceSource: 'bank' });
    expect(body).not.toHaveProperty('categoryId');
    expect(body).not.toHaveProperty('rememberPhrase');
  });

  it('an income switched to a transfer: into the message’s account, from one the user names', async () => {
    const { user, mock, paste } = await open(async () => {});
    await paste(message('PERECHISLENIYE', '➕', '70.000,00'));
    await user.click(await screen.findByRole('radio', { name: uz['tx.type.transfer'] }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    expect(mock.find('POST', /\/transactions$/)).toHaveLength(0); // where it came from is not guessed
    await user.click(within(screen.getByRole('radiogroup', { name: uz['tx.fromAccount'] })).getByRole('radio', { name: /Uzcard/ }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)[0]?.status).toBe(201));
    const accounts = await names();
    const body = mock.find('POST', /\/transactions$/)[0]!.body as Record<string, unknown>;
    expect(body).toMatchObject({ type: 'transfer', accountId: accounts('Uzcard'), toAccountId: accounts('Humo karta'), toStatedBalanceMinor: 142_685_128, statedBalanceSource: 'bank' });
    expect(body).not.toHaveProperty('statedBalanceMinor');
  });

  it('both messages of a transfer in one paste: one transfer, both done; the other half alone finds it', async () => {
    const { user, mock, paste } = await open(async () => {});
    const other = `💸 Kirim\n➕ 45.000,00 UZS\n📍 BRB P2P\n💳 UZCARD *8812\n🕒 09:33 19.11.2026\n💰 95.000,00 UZS`;
    await paste(`${message('BRB P2P HUMODAN')}\n\n${other}`);
    expect(await screen.findAllByText(uz['smart.batch.transferBadge'])).toHaveLength(2);
    await user.click(screen.getByText(/UZCARD|•••• 8812/));
    expect(await screen.findByText(uz['smart.bank.pairTransfer'].replace('{account}', 'Humo karta'))).toBeInTheDocument();
    expect(type('transfer')).toBeChecked();
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    expect(await screen.findAllByText(uz['smart.batch.saved'])).toHaveLength(2);
    expect(screen.getAllByText(uz['smart.batch.transferBadge'])).toHaveLength(2);
    const accounts = await names();
    const posts = mock.find('POST', /\/transactions$/);
    expect(posts).toHaveLength(1);
    expect(posts[0]!.body).toMatchObject({ type: 'transfer', accountId: accounts('Humo karta'), toAccountId: accounts('Uzcard'), statedBalanceMinor: 142_685_128, toStatedBalanceMinor: 9_500_000 });
    await user.click(screen.getByRole('button', { name: uz['smart.bank.another'] }));
    await paste(message('BRB P2P HUMODAN'));
    expect(await screen.findByText(uz['smart.bank.possibleDuplicate'])).toBeInTheDocument();
  });

  it('nothing is known: nothing is said', async () => {
    const { paste } = await open(async () => {});
    await paste(message('NOTANISH JOY'));
    await screen.findByLabelText(uz['tx.amount']);
    expect(screen.queryByText(uz['smart.bank.categoryRule'])).not.toBeInTheDocument();
    expect(screen.queryByText(uz['smart.bank.categoryHistory'])).not.toBeInTheDocument();
  });

  it('remembering is on by default only when nobody has decided about the shop', () => {
    const draft = (categorySource: BankDraft['categorySource']) => ({ merchant: 'KORZINKA', categorySource }) as BankDraft;
    expect([null, 'history', 'rule', 'phrase'].map((s) => rememberOffer(draft(s as BankDraft['categorySource']), false)?.on)).toEqual([true, true, false, false]);
    expect(rememberOffer(draft(null), true)).toBeNull();
  });
});
