import { beforeEach, describe, expect, it } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { receiptContentOf, receiptSample } from '../../api/mockSmart';
import { uz } from '../../i18n/uz';
import { minorToInput } from '../../lib/amount';
import { receiptLinesFit } from '../../lib/receipt';
import { recordingMock, renderWithApp } from '../../test/render';
import { formatQuantity, receiptFetchProblem, receiptItemInputs } from './model';
import { ApiError } from '../../api/errors';

// Chekdagi mahsulotlar: the mock answers fetchReceipt with a SYNTHETIC receipt (mockSmart.ts); the
// /epi sample stands for one the tax system gives no usable answer for.

beforeEach(() => {
  window.localStorage.clear();
  window.sessionStorage.clear();
});

const ref2 = 'UZ191211501019:11864:20261114121540:309186447523';
const posts = (mock: ReturnType<typeof recordingMock>) => mock.find('POST', /\/transactions$/);

async function openDraft(link: string, options: Parameters<typeof recordingMock>[0] = {}) {
  const user = userEvent.setup();
  const mock = recordingMock({ smartSeed: true, ...options });
  renderWithApp(<App />, mock.fetch, undefined, '/tx/receipt');
  await user.type(await screen.findByLabelText(uz['smart.receipt.link']), link);
  await user.click(screen.getByRole('button', { name: uz['smart.receipt.check'] }));
  const amount = await screen.findByLabelText(uz['tx.amount']);
  return { user, mock, amount };
}

describe('receipt content from the tax system', () => {
  it('only on the press: the total and the shop fill the form, the lines are shown and saved with the expense', async () => {
    const { user, mock, amount } = await openDraft(receiptSample(2));
    expect(amount).toHaveValue('');
    // Nothing was asked of the tax system before the press.
    expect(mock.find('POST', /receipts\/fetch$/)).toHaveLength(0);
    await user.click(screen.getByRole('button', { name: uz['smart.receipt.fetch'] }));
    const content = receiptContentOf(ref2)!;
    await waitFor(() => expect(screen.getByLabelText(uz['tx.amount'])).toHaveValue(minorToInput(content.totalMinor, 'UZS')));
    expect(mock.find('POST', /receipts\/fetch$/)[0]!.body).toEqual({ receiptRef: ref2 });
    expect(screen.getByText(uz['smart.receipt.items'].replace('{count}', '3'))).toBeInTheDocument();
    expect(screen.getByText('Pishloq 45% (namuna)')).toBeInTheDocument();
    expect(screen.getByText(uz['smart.receipt.itemsSaved'])).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: uz['smart.receipt.fetch'] })).not.toBeInTheDocument();
    await user.click(screen.getByRole('radio', { name: 'Oziq-ovqat' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(posts(mock)[0]?.status).toBe(201));
    const body = posts(mock)[0]!.body as { amountMinor: number; receiptRef: string; note: string; receiptItems: Record<string, unknown>[] };
    expect(body).toMatchObject({ type: 'expense', amountMinor: content.totalMinor, receiptRef: ref2, note: 'Namuna doʻkoni' });
    expect(body.receiptItems).toHaveLength(3);
    // The server owns position and unit price: never sent.
    for (const item of body.receiptItems) {
      expect(item).not.toHaveProperty('position');
      expect(item).not.toHaveProperty('unitPriceMinor');
    }
    expect(body.receiptItems[1]).toMatchObject({ name: 'Pishloq 45% (namuna)', quantity: 0.29, totalMinor: 2_348_709 });
  });

  it('no usable answer: explained, and the amount is typed as before (no lines sent)', async () => {
    const { user, mock, amount } = await openDraft(receiptSample(3));
    await user.click(screen.getByRole('button', { name: uz['smart.receipt.fetch'] }));
    expect(await screen.findByText(uz['smart.receipt.fetchFailed'])).toBeInTheDocument();
    expect(mock.find('POST', /receipts\/fetch$/)[0]!.status).toBe(502);
    expect(amount).toHaveValue('');
    await user.type(amount, '27000');
    await user.click(screen.getByRole('radio', { name: 'Oziq-ovqat' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(posts(mock)[0]?.status).toBe(201));
    expect(posts(mock)[0]!.body).not.toHaveProperty('receiptItems');
    expect(posts(mock)[0]!.body).toMatchObject({ amountMinor: 2_700_000 });
  });

  it('a transaction saved with lines shows them on its screen; one without lines shows none', async () => {
    const mock = recordingMock({ smartSeed: true });
    const me = (await (await mock.fetch(new Request('http://app.test/api/v1/me'))).json()) as { households: { id: number }[] };
    const hid = me.households[0]!.id;
    const base = `http://app.test/api/v1/households/${hid}`;
    const accounts = (await (await mock.fetch(new Request(`${base}/accounts`))).json()) as { items: { id: number; currency: string }[] };
    const categories = (await (await mock.fetch(new Request(`${base}/categories`))).json()) as { items: { id: number; kind: string }[] };
    const content = receiptContentOf(ref2)!;
    const created = await mock.fetch(
      new Request(`${base}/transactions`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          type: 'expense',
          amountMinor: content.totalMinor,
          accountId: accounts.items.find((a) => a.currency === 'UZS')!.id,
          categoryId: categories.items.find((c) => c.kind === 'expense')!.id,
          receiptRef: ref2,
          receiptItems: receiptItemInputs(content),
        }),
      }),
    );
    const tx = (await created.json()) as { id: number };
    renderWithApp(<App />, mock.fetch, undefined, `/tx/${tx.id}`);
    expect(await screen.findByText(uz['smart.receipt.items'].replace('{count}', '3'))).toBeInTheDocument();
    expect(screen.getByText('Sut 1 l (namuna)')).toBeInTheDocument();
    expect(mock.find('GET', /\/receipt-items$/)).toHaveLength(1);
  });

  it('a receipt recorded with a typed amount has no lines to show', async () => {
    const mock = recordingMock({ smartSeed: true });
    const me = (await (await mock.fetch(new Request('http://app.test/api/v1/me'))).json()) as { households: { id: number }[] };
    const hid = me.households[0]!.id;
    const list = (await (await mock.fetch(new Request(`http://app.test/api/v1/households/${hid}/transactions?limit=100&q=Korzinka`))).json()) as {
      items: { id: number; receiptRef: string | null }[];
    };
    const tx = list.items.find((t) => t.receiptRef)!;
    renderWithApp(<App />, mock.fetch, undefined, `/tx/${tx.id}`);
    await screen.findByRole('link', { name: uz['tx.openReceipt'] });
    // The server says there are none (hasReceiptItems: false): the lines are never asked for.
    expect((mock.find('GET', new RegExp(`/transactions/${tx.id}$`)).at(-1)!.response as { hasReceiptItems: boolean }).hasReceiptItems).toBe(false);
    expect(mock.find('GET', /\/receipt-items$/)).toHaveLength(0);
    expect(screen.queryByText(/Chekdagi mahsulotlar/)).not.toBeInTheDocument();
  });

  it('fetching after picking keeps the category, the account and a typed note; the total and lines arrive', async () => {
    const { user, mock } = await openDraft(receiptSample(2));
    await user.click(screen.getByRole('radio', { name: 'Oziq-ovqat' }));
    const note = screen.getByLabelText(uz['tx.note']);
    await user.type(note, 'Bozor');
    // Another account than the default one.
    const accountRadios = () => within(screen.getByRole('radiogroup', { name: uz['tx.account'] })).getAllByRole('radio');
    const index = accountRadios().findIndex((a) => !(a as HTMLInputElement).checked);
    await user.click(accountRadios()[index]!);
    const other = accountRadios()[index]!;
    expect(other).toBeChecked();
    await user.click(screen.getByRole('button', { name: uz['smart.receipt.fetch'] }));
    const content = receiptContentOf(ref2)!;
    await waitFor(() => expect(screen.getByLabelText(uz['tx.amount'])).toHaveValue(minorToInput(content.totalMinor, 'UZS')));
    expect(screen.getByRole('radio', { name: 'Oziq-ovqat' })).toBeChecked();
    expect(screen.getByLabelText(uz['tx.note'])).toHaveValue('Bozor');
    // The same form (not started again): the very element is still in the page and still checked.
    expect(other).toBeInTheDocument();
    expect(accountRadios()[index]).toBe(other);
    expect(other).toBeChecked();
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(posts(mock)[0]?.status).toBe(201));
    expect(posts(mock)[0]!.body).toMatchObject({ amountMinor: content.totalMinor, note: 'Bozor' });
    expect((posts(mock)[0]!.body as { receiptItems?: unknown[] }).receiptItems).toHaveLength(3);
  });

  it('lines that no longer explain a changed amount are not sent; the amount is saved', async () => {
    const { user, mock } = await openDraft(receiptSample(2));
    await user.click(screen.getByRole('button', { name: uz['smart.receipt.fetch'] }));
    const amount = screen.getByLabelText(uz['tx.amount']);
    await waitFor(() => expect(amount).not.toHaveValue(''));
    await user.clear(amount);
    await user.type(amount, '1000');
    await user.click(screen.getByRole('radio', { name: 'Oziq-ovqat' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(posts(mock)[0]?.status).toBe(201));
    expect(posts(mock)[0]!.body).toMatchObject({ amountMinor: 100_000, receiptRef: ref2 });
    expect(posts(mock)[0]!.body).not.toHaveProperty('receiptItems');
  });
});

describe('receipt content helpers', () => {
  it('the lines go back without what the server computes', () => {
    const inputs = receiptItemInputs(receiptContentOf(ref2)!);
    expect(inputs).toHaveLength(3);
    expect(Object.keys(inputs[0]!).sort()).toEqual(['barcode', 'discountMinor', 'name', 'productCode', 'quantity', 'totalMinor', 'unit', 'vatMinor', 'vatPercent']);
  });

  it('a problem is told apart: too many requests, no usable answer, anything else', () => {
    expect(receiptFetchProblem(new ApiError(429, 'rate_limited', 'x'))).toBe('busy');
    expect(receiptFetchProblem(new ApiError(502, 'receipt_fetch_failed', 'x'))).toBe('failed');
    expect(receiptFetchProblem(new ApiError(503, 'receipt_fetch_disabled', 'x'))).toBe('failed');
    expect(receiptFetchProblem(new ApiError(403, 'forbidden', 'x'))).toBe('other');
    expect(receiptFetchProblem(new TypeError('offline'))).toBe('other');
  });

  it('lines fit an amount within 1% (at least one soʻm), like the server', () => {
    const lines = (extra: number) => [{ totalMinor: 21_000_000 }, { totalMinor: 606_700 + extra }];
    expect(receiptLinesFit(21_606_700, lines(0))).toBe(true);
    expect(receiptLinesFit(21_606_700, lines(216_067))).toBe(true);
    expect(receiptLinesFit(21_606_700, lines(-216_067))).toBe(true);
    expect(receiptLinesFit(21_606_700, lines(216_068))).toBe(false);
    expect(receiptLinesFit(21_606_700, lines(-216_068))).toBe(false);
    expect(receiptLinesFit(5_000, [{ totalMinor: 5_100 }])).toBe(true);
    expect(receiptLinesFit(5_000, [{ totalMinor: 5_101 }])).toBe(false);
  });

  it('quantities read like people write them', () => {
    expect(formatQuantity(2)).toBe('2');
    expect(formatQuantity(0.29)).toBe('0.29');
    expect(formatQuantity(1.2346)).toBe('1.235');
  });
});
