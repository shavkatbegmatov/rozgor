/**
 * Phase 2 review fixes: summary → history totals, fee_currency, the "pay it back" shortcut, retry
 * protection when opening a debt, and the mock's DebtCreate.clientId / fee_currency behaviour.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import { createMockFetch } from '../../api/mock';
import { ApiError } from '../../api/errors';
import { uz } from '../../i18n/uz';
import { archivedCause, errorKey, isFeeCurrency } from '../../lib/errorMessage';
import { recordingMock, renderWithApp } from '../../test/render';

/**
 * A fixed moment: the seeded household is laid out relative to "now" (its one dollar expense is
 * 18 days old), so what a month's summary holds would otherwise follow the calendar — from the
 * 19th on, this month gets a second currency and a second "by category" section.
 */
const NOW = new Date('2026-11-15T07:00:00Z');

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

type Mock = ReturnType<typeof recordingMock>;
type Row = Record<string, unknown> & { id: number };

async function call(fetch: FetchLike, method: string, path: string, body?: unknown) {
  const res = await fetch(new Request(`http://app.test${path}`, { method, body: body === undefined ? undefined : JSON.stringify(body) }));
  return { status: res.status, body: res.status === 204 ? null : ((await res.json()) as Record<string, unknown>) };
}

async function household(fetch: FetchLike) {
  const me = await call(fetch, 'GET', '/api/v1/me');
  const hid = (me.body!.households as { id: number }[])[0]!.id;
  const base = `/api/v1/households/${hid}`;
  const items = async (path: string) => (await call(fetch, 'GET', `${base}${path}`)).body!.items as Row[];
  return { hid, base, items };
}

describe('summary → history: the number tapped is the total of the list', () => {
  it('a category opens its history without a type filter, so write-offs and nasiya purchases are in it', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const h = await household(mock.fetch);
    const categories = await h.items('/categories');
    const counterparties = await h.items('/counterparties?includeArchived=true');
    const debts = await h.items('/debts?state=all');
    const aziz = counterparties.find((c) => c.name === 'Aziz aka')!;
    const azizDebt = debts.find((d) => d.counterpartyId === aziz.id)!;
    const writeOff = categories.find((c) => c.systemKey === 'debt_writeoff')!;
    // A write-off now (this month): a debt_charge under "Qarzdan kechish".
    const created = await call(mock.fetch, 'POST', `${h.base}/transactions`, { type: 'debt_charge', amountMinor: 12_300_000, debtId: azizDebt.id, categoryId: writeOff.id });
    expect(created.status).toBe(201);

    renderWithApp(<App />, mock.fetch, undefined, '/summary');
    const heading = await screen.findByRole('heading', { name: uz['summary.expenseByCategory'] });
    const link = await within(heading.closest('section')!).findByRole('link', { name: /^Qarzdan kechish/ });
    expect(link.getAttribute('href')).not.toMatch(/type=/);
    expect(link).toHaveTextContent('123 000');

    await user.click(link);
    await waitFor(() => expect(mock.find('GET', /\/transactions$/).some((r) => r.query.get('categoryId') === String(writeOff.id))).toBe(true));
    const request = mock.find('GET', /\/transactions$/).filter((r) => r.query.get('categoryId') === String(writeOff.id)).at(-1)!;
    expect(request.query.has('type')).toBe(false);
    const listed = (request.response as { items: { type: string; amountMinor: number }[] }).items;
    expect(listed.map((x) => x.type)).toEqual(['debt_charge']);
    expect(listed.reduce((sum, x) => sum + x.amountMinor, 0)).toBe(12_300_000);
  });
});

describe('fee_currency', () => {
  it('is recognised and worded', () => {
    const error = new ApiError(422, 'validation_failed', 'x', { fields: { accountId: 'fee_currency' } });
    expect(isFeeCurrency(error)).toBe(true);
    expect(errorKey(error)).toBe('tx.err.feeCurrency');
    expect(errorKey(new ApiError(422, 'validation_failed', 'x', { fields: { accountId: 'invalid' } }))).toBe('error.validation_failed');
  });

  it('moving a transfer that has a fee to a USD account tells the user to delete the fee first', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const h = await household(mock.fetch);
    const fee = (await h.items('/transactions?type=expense&limit=100')).find((x) => x.relatedId !== null)!;
    renderWithApp(<App />, mock.fetch, undefined, `/tx/${fee.relatedId as number}`);
    const from = await screen.findByRole('radiogroup', { name: uz['tx.fromAccount'] });
    await user.click(within(from).getByRole('radio', { name: /^Dollar jamgʻarma/ }));
    await user.type(screen.getByLabelText(uz['tx.amount']), '80');
    await user.type(screen.getByLabelText(uz['tx.toAmount']), '1000000');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/transactions\/\d+$/)).toHaveLength(1));
    expect(mock.find('PATCH', /\/transactions\/\d+$/)[0]).toMatchObject({ status: 422, response: { error: { details: { fields: { accountId: 'fee_currency' } } } } });
    expect(await screen.findByText(uz['tx.err.feeCurrency'])).toBeInTheDocument();
  });

  it('mock: the fee moves with a same-currency source account, and blocks another currency', async () => {
    const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true });
    const h = await household(fetch);
    const accounts = await h.items('/accounts');
    const fee = (await h.items('/transactions?type=expense&limit=100')).find((x) => x.relatedId !== null)!;
    const path = `${h.base}/transactions/${fee.relatedId as number}`;
    const usd = accounts.find((a) => a.currency === 'USD')!;
    const blocked = await call(fetch, 'PATCH', path, { accountId: usd.id, amountMinor: 100, toAmountMinor: 1_000_000 });
    expect(blocked).toMatchObject({ status: 422, body: { error: { code: 'validation_failed', details: { fields: { accountId: 'fee_currency' } } } } });
    const cash = accounts.find((a) => a.name === 'Naqd pul' && a.currency === 'UZS' && a.id !== fee.accountId)!;
    expect((await call(fetch, 'PATCH', path, { accountId: cash.id })).status).toBe(200);
    expect((await call(fetch, 'GET', `${h.base}/transactions/${fee.id}`)).body).toMatchObject({ accountId: cash.id });
  });
});

describe('archived cause from the error details', () => {
  it('reads the field', () => {
    const archived = (fields?: Record<string, string>) => new ApiError(422, 'archived', 'x', fields ? { fields } : undefined);
    expect(archivedCause(archived({ debtId: 'archived' }))).toBe('debt');
    expect(archivedCause(archived({ accountId: 'archived' }))).toBe('account');
    expect(archivedCause(archived({ 'initial.accountId': 'archived' }))).toBe('account');
    expect(archivedCause(archived({ categoryId: 'archived' }))).toBe('category');
    expect(archivedCause(archived())).toBeNull();
  });
});

describe('"pay it back" without both accounts', () => {
  it('a repay link that names only one account opens the transfer without the loan preselected', async () => {
    const mock = recordingMock();
    const h = await household(mock.fetch);
    const uzcard = (await h.items('/accounts')).find((a) => a.name === 'Uzcard')!;
    renderWithApp(<App />, mock.fetch, undefined, `/tx/new?type=transfer&loan=repay&to=${uzcard.id}`);
    const to = await screen.findByRole('radiogroup', { name: uz['tx.toAccount'] });
    expect(within(to).getByRole('radio', { name: /^Uzcard/ })).toHaveAttribute('aria-checked', 'true');
    // My default account → Jasur's: the purpose question is asked, but nothing is chosen for the user.
    const purpose = screen.getByRole('radiogroup', { name: uz['tx.purpose.label'] });
    expect(within(purpose).getByRole('radio', { name: uz['purpose.repay'] })).toHaveAttribute('aria-checked', 'false');
  });
});

describe('opening a debt: retry protection', () => {
  it('an identical retry after a lost answer reuses its clientId and opens the debt once', async () => {
    const user = userEvent.setup();
    const mock: Mock = recordingMock();
    let loseAnswer = true;
    const flaky: FetchLike = async (req) => {
      const res = await mock.fetch(req);
      if (loseAnswer && req.method === 'POST' && new URL(req.url).pathname.endsWith('/debts')) {
        loseAnswer = false;
        throw new TypeError('Failed to fetch'); // saved on the server, the answer never arrived
      }
      return res;
    };
    renderWithApp(<App />, flaky, undefined, '/debts/new');
    const form = await screen.findByRole('form', { name: uz['debt.new.title'] });
    await user.click(within(form).getByRole('radio', { name: `+ ${uz['debt.counterpartyNew']}` }));
    await user.type(within(form).getByLabelText(uz['debt.cpName']), 'Rustam');
    await user.click(within(form).getByRole('button', { name: uz['debt.create'] }));
    expect(await within(form).findByText(uz['error.network'])).toBeInTheDocument();
    await user.click(within(form).getByRole('button', { name: uz['debt.create'] }));
    expect(await screen.findByRole('heading', { name: 'Rustam', level: 1 })).toBeInTheDocument();

    const posts = mock.find('POST', /\/debts$/);
    expect(posts.map((p) => p.status)).toEqual([201, 200]);
    const [first, second] = posts.map((p) => (p.body as { clientId?: string }).clientId);
    expect(first).toMatch(/^[0-9a-f-]{36}$/);
    expect(second).toBe(first);
    const h = await household(mock.fetch);
    const rustam = (await h.items('/counterparties')).filter((c) => c.name === 'Rustam');
    expect(rustam).toHaveLength(1);
    expect((await h.items('/debts?state=all')).filter((d) => d.counterpartyId === rustam[0]!.id)).toHaveLength(1);
  });

  it('a changed form gets a new clientId', async () => {
    const user = userEvent.setup();
    const mock: Mock = recordingMock();
    let fail = true;
    const flaky: FetchLike = async (req) => {
      if (fail && req.method === 'POST' && new URL(req.url).pathname.endsWith('/debts')) {
        fail = false;
        throw new TypeError('Failed to fetch');
      }
      return mock.fetch(req);
    };
    const sent: string[] = [];
    const spying: FetchLike = async (req) => {
      if (req.method === 'POST' && new URL(req.url).pathname.endsWith('/debts')) sent.push(((await req.clone().json()) as { clientId: string }).clientId);
      return flaky(req);
    };
    renderWithApp(<App />, spying, undefined, '/debts/new');
    const form = await screen.findByRole('form', { name: uz['debt.new.title'] });
    await user.click(within(form).getByRole('radio', { name: `+ ${uz['debt.counterpartyNew']}` }));
    await user.type(within(form).getByLabelText(uz['debt.cpName']), 'Rustam');
    await user.click(within(form).getByRole('button', { name: uz['debt.create'] }));
    expect(await within(form).findByText(uz['error.network'])).toBeInTheDocument();
    await user.type(within(form).getByLabelText(uz['debt.cpName']), ' aka');
    await user.click(within(form).getByRole('button', { name: uz['debt.create'] }));
    expect(await screen.findByRole('heading', { name: 'Rustam aka', level: 1 })).toBeInTheDocument();
    expect(sent).toHaveLength(2);
    expect(sent[1]).not.toBe(sent[0]);
  });

  it('mock: a repeated DebtCreate.clientId returns the same debt with 200', async () => {
    const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true });
    const h = await household(fetch);
    const body = { direction: 'lent', counterparty: { name: 'Rustam', kind: 'person' }, clientId: '5d2b6f0e-1c1b-4d4e-9a39-0e2b7f4f8a11' };
    const first = await call(fetch, 'POST', `${h.base}/debts`, body);
    const again = await call(fetch, 'POST', `${h.base}/debts`, body);
    expect([first.status, again.status]).toEqual([201, 200]);
    expect(again.body!.id).toBe(first.body!.id);
  });
});
