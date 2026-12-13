import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import type { MockOptions } from '../../api/mock';
import type { ShoppingList } from '../../api/types';
import { uz } from '../../i18n/uz';
import { formatMoney } from '../../lib/money';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';
import { uzShop } from './strings';

/**
 * «Xarid roʻyxati» over the seeded mock (clock fixed at 15 November 2026, 12:00 in Tashkent): Dilnoza's
 * household has five things to buy (Sut, Kartoshka 3 kg, Piyoz, Kir yuvish kukuni, Choy), two bought
 * (Non — by Jasur, Tuxum (10 ta) — by her) and six suggestions (Guruch, Pomidor, Yogʻ, Qatiq, Shakar,
 * Olma); her last recorded trip stands for a market expense.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const S = { ...uz, ...uzShop };
type Key = keyof typeof S;
const fill = (key: Key, params: Record<string, string | number> = {}) =>
  Object.entries(params).reduce<string>((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), S[key]);
// The DOM text is matched with its whitespace collapsed (money has no-break spaces).
const done = (minor: number) => fill('shop.record.done', { amount: formatMoney(minor, 'UZS') }).replace(/\s+/g, ' ');

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

const override =
  (method: string, pattern: RegExp, respond: (request: Request, inner: FetchLike) => Response | Promise<Response>) =>
  (inner: FetchLike): FetchLike =>
  async (request) =>
    request.method === method && pattern.test(new URL(request.url).pathname) ? respond(request, inner) : inner(request);

async function open(route = '/shopping', options: MockOptions = {}, wrap?: (inner: FetchLike) => FetchLike) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  renderWithApp(<App />, wrap ? wrap(mock.fetch) : mock.fetch, undefined, route);
  return { user, mock };
}

const section = (key: 'shop.open' | 'shop.bought') => screen.getByRole('region', { name: S[key] });
const titlesIn = (key: 'shop.open' | 'shop.bought') => within(section(key)).getAllByRole('checkbox').map((c) => c.getAttribute('aria-label'));
const lastList = (mock: ReturnType<typeof recordingMock>) => mock.find('GET', /\/shopping$/).at(-1)!.response as ShoppingList;

async function ready() {
  await screen.findByRole('region', { name: S['shop.open'] });
}

describe('the list', () => {
  it('shows what to buy and what is bought, who added and who bought, and the suggestions', async () => {
    await open();
    await ready();
    expect(titlesIn('shop.open')).toEqual(['Sut', 'Kartoshka 3 kg', 'Piyoz', 'Kir yuvish kukuni', 'Choy']);
    expect(titlesIn('shop.bought')).toEqual(['Non', 'Tuxum (10 ta)']);
    expect(await within(section('shop.open')).findByText(fill('shop.addedBy', { name: 'Bobur' }))).toBeInTheDocument();
    expect(within(section('shop.bought')).getByText(fill('shop.boughtBy', { name: 'Jasur' }))).toBeInTheDocument();
    for (const title of ['Guruch', 'Pomidor', 'Yogʻ', 'Qatiq', 'Shakar', 'Olma']) {
      expect(screen.getByRole('button', { name: fill('shop.frequent.add', { title }) })).toBeInTheDocument();
    }
    expect(screen.getByRole('button', { name: fill('shop.record.open', { count: 2 }) })).toBeInTheDocument();
  });

  it('empty: a friendly line that the family sees the same list', async () => {
    await open('/shopping', {}, override('GET', /\/shopping$/, () => jsonResponse(200, { items: [], frequent: [], lastRecord: null })));
    expect(await screen.findByText(S['shop.empty.title'])).toBeInTheDocument();
    expect(screen.getByText(S['shop.empty.body'])).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: S['shop.clear.open'] })).toBeNull();
  });

  it('a load error offers to try again', async () => {
    let fail = true;
    const { user } = await open(
      '/shopping',
      {},
      override('GET', /\/shopping$/, (request, inner) => (fail ? jsonResponse(500, { error: { code: 'internal', message: 'x' } }) : inner(request))),
    );
    const retry = await screen.findByRole('button', { name: uz['common.retry'] });
    fail = false;
    await user.click(retry);
    await ready();
  });
});

describe('adding', () => {
  it('splits the text, adds, empties the field and keeps the focus; a thing already on the list is said so', async () => {
    const { user, mock } = await open();
    await ready();
    const field = screen.getByRole('textbox', { name: S['shop.add.label'] });
    await user.type(field, 'Olma, non;  Guruch {Enter}');
    await waitFor(() => expect(titlesIn('shop.open')).toEqual(['Sut', 'Kartoshka 3 kg', 'Piyoz', 'Kir yuvish kukuni', 'Choy', 'Olma', 'Guruch']));
    expect(mock.find('POST', /\/shopping\/items$/).map((r) => r.body)).toEqual([{ titles: ['Olma', 'non', 'Guruch'] }]);
    expect(field).toHaveValue('');
    expect(field).toHaveFocus();
    expect(await screen.findByText(fill('shop.add.existed', { titles: 'Non' }))).toBeInTheDocument();
    // On the list now: no longer suggested.
    expect(screen.queryByRole('button', { name: fill('shop.frequent.add', { title: 'Guruch' }) })).toBeNull();
    expect(screen.queryByRole('button', { name: fill('shop.frequent.add', { title: 'Olma' }) })).toBeNull();
  });

  it('the «+» button adds too; Shift+Enter is a new line, and each line is a thing', async () => {
    const { user, mock } = await open();
    await ready();
    const field = screen.getByRole('textbox', { name: S['shop.add.label'] });
    await user.type(field, 'Asal{Shift>}{Enter}{/Shift}Yongʻoq');
    expect(mock.find('POST', /\/shopping\/items$/)).toEqual([]);
    await user.click(screen.getByRole('button', { name: S['shop.add.submit'] }));
    await waitFor(() => expect(mock.find('POST', /\/shopping\/items$/).map((r) => r.body)).toEqual([{ titles: ['Asal', 'Yongʻoq'] }]));
  });

  it('a suggestion is added with one tap', async () => {
    const { user, mock } = await open();
    await ready();
    await user.click(screen.getByRole('button', { name: fill('shop.frequent.add', { title: 'Pomidor' }) }));
    await waitFor(() => expect(titlesIn('shop.open')).toContain('Pomidor'));
    expect(mock.find('POST', /\/shopping\/items$/).map((r) => r.body)).toEqual([{ titles: ['Pomidor'] }]);
  });

  it('a too long title is caught before sending; the server’s limit gives the text back with an explanation', async () => {
    const { user, mock } = await open('/shopping', {}, override('POST', /\/shopping\/items$/, () => jsonResponse(409, { error: { code: 'limit_reached', message: 'x', details: { limit: 'shopping_items' } } })));
    await ready();
    const field = screen.getByRole('textbox', { name: S['shop.add.label'] });
    await user.type(field, `non, ${'x'.repeat(81)}{Enter}`);
    expect(screen.getByRole('alert')).toHaveTextContent(fill('shop.add.err.tooLong', { title: `${'x'.repeat(40)}…` }));
    expect(mock.find('POST', /\/shopping\/items$/)).toEqual([]);
    await user.clear(field);
    await user.type(field, 'Asal{Enter}');
    expect(await screen.findByText(S['shop.add.err.limit'])).toBeInTheDocument();
    expect(field).toHaveValue('Asal');
  });
});

describe('marking, renaming, deleting', () => {
  it('a tap marks a thing bought (by me) and unmarks it', async () => {
    const { user, mock } = await open();
    await ready();
    await user.click(screen.getByRole('checkbox', { name: 'Sut' }));
    expect(titlesIn('shop.bought')).toEqual(['Non', 'Tuxum (10 ta)', 'Sut']);
    expect(within(section('shop.bought')).getAllByText(fill('shop.boughtBy', { name: 'Dilnoza' }))).toHaveLength(2);
    await user.click(screen.getByRole('checkbox', { name: 'Non' }));
    expect(titlesIn('shop.open')).toContain('Non');
    await waitFor(() => expect(mock.find('PATCH', /\/shopping\/items\/\d+$/).map((r) => r.body)).toEqual([{ bought: true }, { bought: false }]));
    expect(screen.getByRole('button', { name: fill('shop.record.open', { count: 2 }) })).toBeInTheDocument();
  });

  it('a mark the server refuses is put back, with the reason', async () => {
    const { user } = await open('/shopping', {}, override('PATCH', /\/shopping\/items\/\d+$/, () => jsonResponse(404, { error: { code: 'not_found', message: 'x' } })));
    await ready();
    await user.click(screen.getByRole('checkbox', { name: 'Piyoz' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(S['shop.err.gone']);
    expect(screen.getByRole('checkbox', { name: 'Piyoz' })).not.toBeChecked();
  });

  it('rename in place: Enter saves, Escape cancels, a duplicate is refused and put back', async () => {
    const { user, mock } = await open();
    await ready();
    await user.click(screen.getByRole('button', { name: fill('shop.rename', { title: 'Piyoz' }) }));
    const input = screen.getByRole('textbox', { name: S['shop.renameLabel'] });
    expect(input).toHaveFocus();
    await user.clear(input);
    await user.type(input, 'Qizil  piyoz{Enter}');
    expect(screen.getByRole('checkbox', { name: 'Qizil piyoz' })).toBeInTheDocument();
    await waitFor(() => expect(mock.find('PATCH', /\/shopping\/items\/\d+$/).map((r) => r.body)).toEqual([{ title: 'Qizil piyoz' }]));
    expect(screen.getByRole('button', { name: fill('shop.rename', { title: 'Qizil piyoz' }) })).toHaveFocus();

    await user.click(screen.getByRole('button', { name: fill('shop.rename', { title: 'Choy' }) }));
    await user.type(screen.getByRole('textbox', { name: S['shop.renameLabel'] }), ' qora{Escape}');
    expect(screen.getByRole('checkbox', { name: 'Choy' })).toBeInTheDocument();
    expect(mock.find('PATCH', /\/shopping\/items\/\d+$/)).toHaveLength(1);

    await user.click(screen.getByRole('button', { name: fill('shop.rename', { title: 'Choy' }) }));
    const again = screen.getByRole('textbox', { name: S['shop.renameLabel'] });
    await user.clear(again);
    await user.type(again, 'sut{Enter}');
    expect(await screen.findByRole('alert')).toHaveTextContent(S['shop.err.duplicate']);
    await waitFor(() => expect(screen.getByRole('checkbox', { name: 'Choy' })).toBeInTheDocument());

    // Empty: said at once, nothing sent.
    await user.click(screen.getByRole('button', { name: fill('shop.rename', { title: 'Choy' }) }));
    await user.clear(screen.getByRole('textbox', { name: S['shop.renameLabel'] }));
    await user.keyboard('{Enter}');
    expect(screen.getByText(S['shop.err.titleRequired'])).toBeInTheDocument();
    expect(mock.find('PATCH', /\/shopping\/items\/\d+$/)).toHaveLength(2);
  });

  it('delete removes the thing', async () => {
    const { user, mock } = await open();
    await ready();
    await user.click(screen.getByRole('button', { name: fill('shop.delete', { title: 'Choy' }) }));
    expect(screen.queryByRole('checkbox', { name: 'Choy' })).toBeNull();
    await waitFor(() => expect(mock.find('DELETE', /\/shopping\/items\/\d+$/).map((r) => r.status)).toEqual([204]));
    expect(lastList(mock).items.map((i) => i.title)).not.toContain('Choy');
  });
});

describe('recording the bought things', () => {
  it('one expense: the amount, the last record’s account and category, no note sent (the server writes the titles)', async () => {
    const { user, mock } = await open();
    await ready();
    const { lastRecord } = lastList(mock);
    await user.click(screen.getByRole('button', { name: fill('shop.record.open', { count: 2 }) }));
    const sheet = await screen.findByRole('dialog', { name: S['shop.record.title'] });
    expect(within(sheet).getByRole('button', { name: 'Non' })).toHaveAttribute('aria-pressed', 'true');
    expect(within(sheet).getByRole('button', { name: 'Tuxum (10 ta)' })).toHaveAttribute('aria-pressed', 'true');
    expect(within(sheet).getByRole('textbox', { name: uz['tx.note'] })).toHaveValue('Non, Tuxum (10 ta)');
    const amount = within(sheet).getByRole('textbox', { name: S['shop.record.amount'] });
    await waitFor(() => expect(amount).toHaveFocus());
    await user.type(amount, '45000');
    await user.click(within(sheet).getByRole('button', { name: S['shop.record.submit'] }));
    expect(await screen.findByText(done(4_500_000))).toBeInTheDocument();
    const [post] = mock.find('POST', /\/shopping\/record$/);
    const body = post!.body as Record<string, unknown>;
    expect(Object.keys(body).sort()).toEqual(['accountId', 'amountMinor', 'categoryId', 'clientId', 'itemIds']);
    expect(body).toMatchObject({ amountMinor: 4_500_000, accountId: lastRecord!.accountId, categoryId: lastRecord!.categoryId });
    expect((body.itemIds as number[]).length).toBe(2);
    expect(post!.status).toBe(201);
    const tx = post!.response as { id: number; note: string };
    expect(tx.note).toBe('Non, Tuxum (10 ta)');
    expect(screen.getByRole('link', { name: S['shop.record.openTx'] })).toHaveAttribute('href', `/tx/${tx.id}`);
    expect(screen.queryByRole('dialog')).toBeNull();
    await waitFor(() => expect(screen.queryByRole('region', { name: S['shop.bought'] })).toBeNull());
    // The ledger refreshes: balances are asked again after the record.
    const index = mock.requests.indexOf(post!);
    await waitFor(() => expect(mock.requests.slice(index).some((r) => r.method === 'GET' && /\/accounts$/.test(r.path))).toBe(true));
  });

  it('a thing left out, an edited note and another day go as asked', async () => {
    const { user, mock } = await open();
    await ready();
    await user.click(screen.getByRole('button', { name: fill('shop.record.open', { count: 2 }) }));
    const sheet = await screen.findByRole('dialog', { name: S['shop.record.title'] });
    await user.click(within(sheet).getByRole('button', { name: 'Non' }));
    const note = within(sheet).getByRole('textbox', { name: uz['tx.note'] });
    expect(note).toHaveValue('Tuxum (10 ta)');
    await user.type(note, ' — Korzinka');
    await user.click(within(sheet).getByRole('button', { name: uz['date.yesterday'] }));
    await user.type(within(sheet).getByRole('textbox', { name: S['shop.record.amount'] }), '18000');
    await user.click(within(sheet).getByRole('button', { name: S['shop.record.submit'] }));
    await screen.findByText(done(1_800_000));
    const body = mock.find('POST', /\/shopping\/record$/)[0]!.body as Record<string, unknown>;
    expect(body).toMatchObject({ amountMinor: 1_800_000, note: 'Tuxum (10 ta) — Korzinka', occurredAt: '2026-11-14T07:00:00.000Z' });
    expect((body.itemIds as number[]).length).toBe(1);
    await waitFor(() => expect(titlesIn('shop.bought')).toEqual(['Non']));
  });

  it('nothing typed: the expense form’s checks, nothing sent', async () => {
    const { user, mock } = await open();
    await ready();
    await user.click(screen.getByRole('button', { name: fill('shop.record.open', { count: 2 }) }));
    const sheet = await screen.findByRole('dialog', { name: S['shop.record.title'] });
    await user.click(within(sheet).getByRole('button', { name: S['shop.record.submit'] }));
    expect(within(sheet).getByText(uz['tx.err.amountRequired'])).toBeInTheDocument();
    expect(mock.find('POST', /\/shopping\/record$/)).toEqual([]);
  });

  it('409 items_changed: the gone thing leaves the sheet, the list refreshes, the next try records the rest', async () => {
    const { user, mock } = await open();
    await ready();
    const non = lastList(mock).items.find((i) => i.title === 'Non')!;
    await user.click(screen.getByRole('button', { name: fill('shop.record.open', { count: 2 }) }));
    const sheet = await screen.findByRole('dialog', { name: S['shop.record.title'] });
    // Meanwhile another member clears «Non».
    const cleared = await mock.fetch(
      new Request(`http://app.test${mock.find('GET', /\/shopping$/)[0]!.path}/clear`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ itemIds: [non.id] }) }),
    );
    expect(cleared.status).toBe(204);
    await user.type(within(sheet).getByRole('textbox', { name: S['shop.record.amount'] }), '30000');
    await user.click(within(sheet).getByRole('button', { name: S['shop.record.submit'] }));
    expect(await within(sheet).findByText(fill('shop.record.changed', { count: 1 }))).toBeInTheDocument();
    expect(within(sheet).queryByRole('button', { name: 'Non' })).toBeNull();
    expect(mock.find('POST', /\/shopping\/record$/).map((r) => r.status)).toEqual([409]);
    await user.click(within(sheet).getByRole('button', { name: S['shop.record.submit'] }));
    await screen.findByText(done(3_000_000));
    const [first, second] = mock.find('POST', /\/shopping\/record$/);
    expect((first!.body as { itemIds: number[] }).itemIds).toHaveLength(2);
    expect((second!.body as { itemIds: number[] }).itemIds).toHaveLength(1);
    expect((second!.body as { clientId: string }).clientId).toBe((first!.body as { clientId: string }).clientId);
    expect(second!.status).toBe(201);
  });
});

describe('clearing without an expense', () => {
  it('asks first, explains that nothing is recorded, then takes the bought things off', async () => {
    const { user, mock } = await open();
    await ready();
    await user.click(screen.getByRole('button', { name: S['shop.clear.open'] }));
    const dialog = await screen.findByRole('alertdialog', { name: S['shop.clear.title'] });
    expect(within(dialog).getByText(fill('shop.clear.body', { count: 2 }))).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: S['shop.clear.confirm'] }));
    expect(await screen.findByText(S['shop.clear.done'])).toBeInTheDocument();
    expect(screen.queryByRole('region', { name: S['shop.bought'] })).toBeNull();
    const [post] = mock.find('POST', /\/shopping\/clear$/);
    expect((post!.body as { itemIds: number[] }).itemIds).toHaveLength(2);
    expect(mock.find('POST', /\/transactions$|\/shopping\/record$/)).toEqual([]);
  });
});

describe('a viewer', () => {
  it('sees the list and changes nothing', async () => {
    await open('/shopping', { role: 'viewer' });
    await ready();
    expect(screen.getByText(S['shop.readOnly'])).toBeInTheDocument();
    expect(screen.queryByRole('textbox', { name: S['shop.add.label'] })).toBeNull();
    for (const box of screen.getAllByRole('checkbox')) expect(box).toBeDisabled();
    expect(screen.queryByRole('button', { name: fill('shop.rename', { title: 'Sut' }) })).toBeNull();
    expect(screen.queryByRole('button', { name: fill('shop.delete', { title: 'Sut' }) })).toBeNull();
    expect(screen.queryByRole('button', { name: fill('shop.record.open', { count: 2 }) })).toBeNull();
    expect(screen.queryByRole('button', { name: S['shop.clear.open'] })).toBeNull();
    expect(screen.queryByRole('button', { name: fill('shop.frequent.add', { title: 'Guruch' }) })).toBeNull();
  });
});

describe('Home card', () => {
  it('how many to buy, the first few, how many bought; opens the list', async () => {
    const { user } = await open('/');
    const card = await screen.findByRole('link', { name: new RegExp(S['home.shopping.title']) });
    expect(card).toHaveTextContent(`${fill('home.shopping.toBuy', { count: 5 })} · ${fill('home.shopping.bought', { count: 2 })}`);
    expect(card).toHaveTextContent('Sut, Kartoshka 3 kg, Piyoz…');
    await user.click(card);
    await ready();
  });

  it('an empty list: a short invitation', async () => {
    await open('/', {}, override('GET', /\/shopping$/, () => jsonResponse(200, { items: [], frequent: [], lastRecord: null })));
    const card = await screen.findByRole('link', { name: new RegExp(S['home.shopping.title']) });
    expect(card).toHaveTextContent(S['home.shopping.empty']);
  });

  it('hidden when the list cannot be loaded', async () => {
    const { mock } = await open('/', {}, override('GET', /\/shopping$/, () => jsonResponse(500, { error: { code: 'internal', message: 'x' } })));
    await screen.findByText(uz['home.balance']);
    await waitFor(() => expect(mock.requests.length).toBeGreaterThan(3));
    expect(screen.queryByRole('link', { name: new RegExp(S['home.shopping.title']) })).toBeNull();
  });
});
