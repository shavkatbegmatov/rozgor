import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { QueryClient } from '@tanstack/react-query';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import { createMockFetch, type MockOptions } from '../../api/mock';
import { BANK_SAMPLES } from '../../api/mockSmart';
import type { Account, Category, FrequentExpense } from '../../api/types';
import { uz } from '../../i18n/uz';
import { frequentKey } from './api';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';

/**
 * «Tez yozish» on the new-expense form, end to end over the seeded mock. The clock is fixed (Date
 * only) to 15 November 2026 in Tashkent; the buttons are read from the mock's own answer, so the
 * tests follow the contract rather than a particular seed.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const BASE = 'http://app.test';

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

type Wrap = (inner: FetchLike) => FetchLike;
const FREQUENT = /\/frequent-expenses$/;

async function open(route = '/tx/new', { wrap, options }: { wrap?: Wrap; options?: MockOptions } = {}) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  const { queryClient } = renderWithApp(<App />, wrap ? wrap(mock.fetch) : mock.fetch, undefined, route);
  return { user, mock, queryClient };
}

/** Replaces the answer of `GET …/frequent-expenses` (the mock still records the request). */
const answer =
  (respond: () => Response): Wrap =>
  (inner) =>
  async (req) => {
    const res = await inner(req);
    return req.method === 'GET' && FREQUENT.test(new URL(req.url).pathname) ? respond() : res;
  };

const strip = () => screen.queryByRole('group', { name: uz['tx.quick.group'] });

/** The seed's lists and the mock's frequent pairs, as the form received them. */
function received(mock: ReturnType<typeof recordingMock>) {
  const items = <T,>(pattern: RegExp) => (mock.find('GET', pattern)[0]!.response as { items: T[] }).items;
  const categories = items<Category>(/\/categories$/);
  const accounts = items<Account>(/\/accounts$/);
  return {
    frequent: items<FrequentExpense>(FREQUENT),
    category: (id: number) => categories.find((c) => c.id === id)!,
    account: (id: number) => accounts.find((a) => a.id === id)!,
  };
}

/** Ids of the seed (deterministic): the household, a category and accounts by name, a service. */
async function seedIds() {
  const probe = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true, now: () => NOW });
  const get = async <T,>(path: string) => (await (await probe(new Request(BASE + path))).json()) as T;
  const hid = (await get<{ households: { id: number }[] }>('/api/v1/me')).households[0]!.id;
  const categories = (await get<{ items: Category[] }>(`/api/v1/households/${hid}/categories?includeArchived=true`)).items;
  const accounts = (await get<{ items: Account[] }>(`/api/v1/households/${hid}/accounts?includeArchived=true`)).items;
  const services = (await get<{ items: { id: number; name: string }[] }>(`/api/v1/households/${hid}/utility-services?includeArchived=true`)).items;
  return {
    category: (name: string) => categories.find((c) => c.name === name)!.id,
    account: (name: string) => accounts.find((a) => a.name === name)!.id,
    service: (name: string) => services.find((s) => s.name === name)!.id,
  };
}

/** The form is up and the frequent pairs have been asked for and settled (shown or not). */
async function settled(mock: ReturnType<typeof recordingMock>, queryClient: QueryClient) {
  await screen.findByRole('radio', { name: 'Oziq-ovqat' });
  await waitFor(() => expect(mock.find('GET', FREQUENT)).toHaveLength(1));
  await waitFor(() => expect(queryClient.isFetching()).toBe(0));
}

describe('quick entry on the new-expense form', () => {
  it('a tap fills the category and the account and moves to the empty amount; the save sends the typed amount', async () => {
    const { user, mock, queryClient } = await open();
    const amount = await screen.findByLabelText(uz['tx.amount']);
    const group = await screen.findByRole('group', { name: uz['tx.quick.group'] });
    const seed = received(mock);
    expect(seed.frequent.length).toBeGreaterThan(0);
    const buttons = within(group).getAllByRole('button');
    // One button per pair, in the server's order, none pressed before anything is picked.
    expect(buttons).toHaveLength(seed.frequent.length);
    buttons.forEach((button, i) => {
      expect(button).toHaveTextContent(seed.category(seed.frequent[i]!.categoryId).name);
      expect(button).toHaveTextContent(seed.account(seed.frequent[i]!.accountId).name);
      expect(button).toHaveAttribute('aria-pressed', 'false');
    });

    const first = seed.frequent[0]!;
    const category = seed.category(first.categoryId);
    const account = seed.account(first.accountId);
    expect(buttons[0]).toHaveAccessibleName(new RegExp(`^${category.name}, ${account.name}`));
    await user.click(buttons[0]!);
    expect(amount).toHaveFocus();
    expect(buttons[0]).toHaveAttribute('aria-pressed', 'true');
    // The form's own controls say the same: the category (or subcategory) and the account are chosen.
    expect(screen.getByRole('radio', { name: category.name, checked: true })).toBeInTheDocument();
    expect(within(screen.getByRole('radiogroup', { name: uz['tx.account'] })).getByRole('radio', { checked: true })).toHaveTextContent(account.name);

    await user.type(amount, '45000');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/transactions$/)[0]!.body).toMatchObject({ type: 'expense', amountMinor: 4_500_000, categoryId: first.categoryId, accountId: first.accountId });
    // The pairs live under the ledger key: a write refreshes them (at once, or on the next form).
    const hid = Number(/households\/(\d+)\//.exec(mock.find('GET', FREQUENT)[0]!.path)![1]);
    await waitFor(() => expect(mock.find('GET', FREQUENT).length > 1 || queryClient.getQueryState(frequentKey(hid))?.isInvalidated).toBe(true));
  });

  it('with the amount typed the focus stays; the pressed button follows the form', async () => {
    const { user } = await open();
    const amount = await screen.findByLabelText(uz['tx.amount']);
    const group = await screen.findByRole('group', { name: uz['tx.quick.group'] });
    await user.type(amount, '12000');
    const [first, second] = within(group).getAllByRole('button');
    await user.click(second!);
    expect(second).toHaveFocus();
    expect(amount).toHaveValue('12 000');
    expect(second).toHaveAttribute('aria-pressed', 'true');
    expect(first).toHaveAttribute('aria-pressed', 'false');

    // Another account by hand: the pair no longer matches.
    const accounts = screen.getByRole('radiogroup', { name: uz['tx.account'] });
    await user.click(within(accounts).getAllByRole('radio', { checked: false })[0]!);
    expect(second).toHaveAttribute('aria-pressed', 'false');
  });

  it('only on an expense: income and transfer hide it, back to expense shows it again', async () => {
    const { user } = await open();
    await screen.findByRole('group', { name: uz['tx.quick.group'] });
    await user.click(screen.getByRole('radio', { name: new RegExp(uz['tx.type.income']) }));
    expect(strip()).not.toBeInTheDocument();
    await user.click(screen.getByRole('radio', { name: new RegExp(uz['tx.type.transfer']) }));
    expect(strip()).not.toBeInTheDocument();
    await user.click(screen.getByRole('radio', { name: new RegExp(uz['tx.type.expense']) }));
    expect(strip()).toBeInTheDocument();
  });

  it('opened as income: switching to expense finds the pairs already loaded', async () => {
    const { user, mock, queryClient } = await open('/tx/new?type=income');
    await screen.findByLabelText(uz['tx.amount']);
    await waitFor(() => expect(mock.find('GET', FREQUENT)).toHaveLength(1));
    await waitFor(() => expect(queryClient.isFetching()).toBe(0));
    expect(strip()).not.toBeInTheDocument();
    await user.click(screen.getByRole('radio', { name: new RegExp(uz['tx.type.expense']) }));
    expect(strip()).toBeInTheDocument();
  });

  it('not when editing', async () => {
    const { user, mock } = await open('/history?type=expense');
    await screen.findByRole('heading', { name: uz['date.today'] });
    const rows = screen.getAllByRole('link').filter((a) => a.getAttribute('href')?.startsWith('/tx/'));
    await user.click(rows[0]!);
    expect(await screen.findByLabelText(uz['tx.amount'])).not.toHaveValue('');
    await screen.findByRole('radio', { name: 'Oziq-ovqat' });
    expect(strip()).not.toBeInTheDocument();
    expect(mock.find('GET', FREQUENT)).toHaveLength(0);
  });

  it('not on a draft from a bank message', async () => {
    const { user, mock } = await open('/tx/bank', { options: { smartSeed: true } });
    await user.click(await screen.findByLabelText(uz['smart.bank.label']));
    await user.paste(BANK_SAMPLES.known);
    await user.click(screen.getByRole('button', { name: uz['smart.bank.parse'] }));
    expect(await screen.findByLabelText(uz['tx.amount'])).toHaveValue('125 000');
    await screen.findByRole('radio', { name: 'Supermarket', checked: true });
    expect(strip()).not.toBeInTheDocument();
    expect(mock.find('GET', FREQUENT)).toHaveLength(0);
  });

  it('not on a payment opened from a utility service', async () => {
    const ids = await seedIds();
    const { mock } = await open(`/tx/new?type=expense&service=${ids.service('Internet')}`);
    await screen.findByLabelText(uz['tx.amount']);
    await screen.findByRole('radiogroup', { name: uz['tx.service'] });
    expect(strip()).not.toBeInTheDocument();
    expect(mock.find('GET', FREQUENT)).toHaveLength(0);
  });

  it('nothing frequent yet: no strip', async () => {
    const { mock, queryClient } = await open('/tx/new', { wrap: answer(() => jsonResponse(200, { items: [] })) });
    await settled(mock, queryClient);
    expect(strip()).not.toBeInTheDocument();
  });

  it('a failed request: no strip, no error, the form works as before', async () => {
    const { user, mock, queryClient } = await open('/tx/new', { wrap: answer(() => jsonResponse(500, { error: { code: 'internal', message: 'x' } })) });
    await settled(mock, queryClient);
    expect(strip()).not.toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    await user.type(screen.getByLabelText(uz['tx.amount']), '8000');
    await user.click(screen.getByRole('radio', { name: 'Transport' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)[0]?.status).toBe(201));
  });

  it('a pair whose account was archived meanwhile gets no button', async () => {
    const ids = await seedIds();
    const pairs = [
      { categoryId: ids.category('Bozor'), accountId: ids.account('Eski Visa'), count: 5 },
      { categoryId: ids.category('Bozor'), accountId: ids.account('Humo karta'), count: 3 },
    ];
    const { mock, queryClient } = await open('/tx/new', { wrap: answer(() => jsonResponse(200, { items: pairs })) });
    await settled(mock, queryClient);
    const buttons = within(strip()!).getAllByRole('button');
    expect(buttons).toHaveLength(1);
    expect(buttons[0]).toHaveAccessibleName('Bozor, Humo karta');
  });

  it('only archived accounts: no strip at all', async () => {
    const ids = await seedIds();
    const pairs = [{ categoryId: ids.category('Bozor'), accountId: ids.account('Eski Visa'), count: 5 }];
    const { mock, queryClient } = await open('/tx/new', { wrap: answer(() => jsonResponse(200, { items: pairs })) });
    await settled(mock, queryClient);
    expect(strip()).not.toBeInTheDocument();
  });
});
