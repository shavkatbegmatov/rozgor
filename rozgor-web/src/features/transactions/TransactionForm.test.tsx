import { describe, expect, it } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { uz } from '../../i18n/uz';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';
import type { FetchLike } from '../../api/client';

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;

async function openForm(fetch: FetchLike, route = '/tx/new') {
  const user = userEvent.setup();
  renderWithApp(<App />, fetch, undefined, route);
  const amount = await screen.findByLabelText(uz['tx.amount']);
  await screen.findByRole('radio', { name: 'Oziq-ovqat' });
  return { user, amount };
}

describe('transaction form', () => {
  it('records an expense as amount → category → save, with digit grouping and a clientId', async () => {
    const mock = recordingMock();
    const { user, amount } = await openForm(mock.fetch);

    await user.type(amount, '150000');
    expect(amount).toHaveValue('150 000');
    await user.click(screen.getByRole('radio', { name: 'Oziq-ovqat' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));

    await waitFor(() => expect(mock.find('POST', /\/transactions$/)).toHaveLength(1));
    const [post] = mock.find('POST', /\/transactions$/);
    const body = post!.body as Record<string, unknown>;
    expect(post!.status).toBe(201);
    expect(body).toMatchObject({ type: 'expense', amountMinor: 15_000_000 });
    expect(body.clientId).toMatch(UUID);
    expect(typeof body.accountId).toBe('number');
    expect(typeof body.categoryId).toBe('number');
    // Saved → back to home (opened directly, so the fallback route).
    expect(await screen.findByText(uz['home.balance'], { selector: 'p' })).toBeInTheDocument();
  });

  it('shows field errors and sends nothing when amount and category are missing', async () => {
    const mock = recordingMock();
    const { user } = await openForm(mock.fetch);
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    expect(await screen.findByText(uz['tx.err.amountRequired'])).toBeInTheDocument();
    expect(screen.getByText(uz['tx.err.categoryRequired'])).toBeInTheDocument();
    expect(mock.find('POST', /\/transactions$/)).toHaveLength(0);
  });

  it('refuses letters while typing the amount', async () => {
    const { user, amount } = await openForm(recordingMock().fetch);
    await user.type(amount, '12a3');
    expect(amount).toHaveValue('123');
  });

  it('reuses the same clientId when the first attempt fails and the user taps save again', async () => {
    const mock = recordingMock();
    let failNext = true;
    const flaky: FetchLike = async (req) => {
      if (failNext && req.method === 'POST' && new URL(req.url).pathname.endsWith('/transactions')) {
        failNext = false;
        await req.clone().text().then((text) => mock.requests.push({ method: 'POST', path: '/failed', query: new URLSearchParams(), body: JSON.parse(text) as unknown, status: 0, response: null }));
        throw new TypeError('Failed to fetch');
      }
      return mock.fetch(req);
    };
    const { user, amount } = await openForm(flaky);
    await user.type(amount, '25000');
    await user.click(screen.getByRole('radio', { name: 'Transport' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    expect(await screen.findByText(uz['error.network'])).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)).toHaveLength(1));
    const first = mock.requests.find((r) => r.path === '/failed')!.body as { clientId: string };
    const second = mock.find('POST', /\/transactions$/)[0]!.body as { clientId: string };
    expect(second.clientId).toBe(first.clientId);
  });

  it('an edited retry after a lost response gets a new clientId and saves the corrected amount', async () => {
    const mock = recordingMock();
    let loseNext = true;
    // The first POST reaches the server and is saved, but the answer never arrives.
    const lossy: FetchLike = async (req) => {
      const res = await mock.fetch(req);
      if (loseNext && req.method === 'POST' && new URL(req.url).pathname.endsWith('/transactions')) {
        loseNext = false;
        throw new TypeError('Failed to fetch');
      }
      return res;
    };
    const { user, amount } = await openForm(lossy);
    await user.type(amount, '25000');
    await user.click(screen.getByRole('radio', { name: 'Transport' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    expect(await screen.findByText(uz['error.network'])).toBeInTheDocument();

    // The user notices a typo and corrects the amount before saving again.
    await user.clear(amount);
    await user.type(amount, '26000');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)).toHaveLength(2));
    const [first, second] = mock.find('POST', /\/transactions$/);
    expect((second!.body as { clientId: string }).clientId).not.toBe((first!.body as { clientId: string }).clientId);
    expect(second!.status).toBe(201);
    expect((second!.response as { amountMinor: number }).amountMinor).toBe(2_600_000);
    expect(await screen.findByText(uz['home.balance'], { selector: 'p' })).toBeInTheDocument();
  });

  it('409 conflict on a reused clientId is an error, never a success; the next save uses a fresh key', async () => {
    const mock = recordingMock();
    let conflictNext = true;
    const conflicting: FetchLike = async (req) => {
      if (conflictNext && req.method === 'POST' && new URL(req.url).pathname.endsWith('/transactions')) {
        conflictNext = false;
        const body = JSON.parse(await req.clone().text()) as unknown;
        mock.requests.push({ method: 'POST', path: '/conflict', query: new URLSearchParams(), body, status: 409, response: null });
        return jsonResponse(409, { error: { code: 'conflict', message: 'clientId' } });
      }
      return mock.fetch(req);
    };
    const { user, amount } = await openForm(conflicting);
    await user.type(amount, '9000');
    await user.click(screen.getByRole('radio', { name: 'Transport' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    expect(await screen.findByText(uz['tx.err.conflict'])).toBeInTheDocument();
    expect(screen.getByLabelText(uz['tx.amount'])).toBeInTheDocument(); // still on the form

    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)).toHaveLength(1));
    const conflicted = mock.requests.find((r) => r.path === '/conflict')!.body as { clientId: string };
    const retried = mock.find('POST', /\/transactions$/)[0]!;
    expect((retried.body as { clientId: string }).clientId).not.toBe(conflicted.clientId);
    expect(retried.status).toBe(201);
  });

  it('moving a transaction to an account in another currency asks for the amount again and sends it', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/history?type=expense');
    await screen.findByRole('heading', { name: uz['date.today'] });
    const rows = screen.getAllByRole('link').filter((a) => a.getAttribute('href')?.startsWith('/tx/'));
    await user.click(rows[0]!);
    const amount = await screen.findByLabelText(uz['tx.amount']);
    expect(amount).not.toHaveValue('');

    const accounts = screen.getByRole('radiogroup', { name: uz['tx.account'] });
    await user.click(within(accounts).getByRole('radio', { name: /^Dollar jamgʻarma/ }));
    expect(amount).toHaveValue('');
    expect(screen.getByText(uz['tx.currencyMoved'].replace('{currency}', 'USD'))).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    expect(await screen.findByText(uz['tx.err.amountRequired'])).toBeInTheDocument();
    expect(mock.find('PATCH', /\/transactions\/\d+$/)).toHaveLength(0);

    await user.type(amount, '12');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/transactions\/\d+$/)).toHaveLength(1));
    const patch = mock.find('PATCH', /\/transactions\/\d+$/)[0]!;
    expect(patch.body).toMatchObject({ amountMinor: 1_200 });
    expect(patch.status).toBe(200);
    expect(patch.response).toMatchObject({ currency: 'USD', amountMinor: 1_200 });
  });

  it('subcategories appear after choosing a parent', async () => {
    const mock = recordingMock();
    const { user, amount } = await openForm(mock.fetch);
    await user.type(amount, '8000');
    await user.click(screen.getByRole('radio', { name: 'Oziq-ovqat' }));
    const sub = screen.getByRole('radiogroup', { name: uz['tx.subcategory'] });
    await user.click(within(sub).getByRole('radio', { name: 'Non va sut' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)).toHaveLength(1));
    const list = mock.find('GET', /\/categories$/)[0]!.response as { items: { id: number; name: string }[] };
    const nonVaSut = list.items.find((c) => c.name === 'Non va sut')!;
    expect(mock.find('POST', /\/transactions$/)[0]!.body).toMatchObject({ categoryId: nonVaSut.id, amountMinor: 800_000 });
  });

  it('cross-currency transfer asks for the arrived amount', async () => {
    const mock = recordingMock();
    const { user, amount } = await openForm(mock.fetch);
    await user.click(screen.getByRole('radio', { name: new RegExp(uz['tx.type.transfer']) }));
    const from = screen.getByRole('radiogroup', { name: uz['tx.fromAccount'] });
    await user.click(within(from).getByRole('radio', { name: /^Dollar jamgʻarma/ }));
    const to = screen.getByRole('radiogroup', { name: uz['tx.toAccount'] });
    await user.click(within(to).getByRole('radio', { name: /^Humo karta/ }));
    await user.type(amount, '50');

    const arrived = screen.getByLabelText(uz['tx.toAmount']);
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    expect(await screen.findByText(uz['tx.err.toAmountRequired'])).toBeInTheDocument();
    expect(mock.find('POST', /\/transactions$/)).toHaveLength(0);

    await user.type(arrived, '634000');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)).toHaveLength(1));
    expect(mock.find('POST', /\/transactions$/)[0]!.body).toMatchObject({
      type: 'transfer',
      amountMinor: 5_000,
      toAmountMinor: 63_400_000,
    });
  });

  it('same-currency transfer has no second amount field', async () => {
    const { user } = await openForm(recordingMock().fetch);
    await user.click(screen.getByRole('radio', { name: new RegExp(uz['tx.type.transfer']) }));
    const from = screen.getByRole('radiogroup', { name: uz['tx.fromAccount'] });
    await user.click(within(from).getByRole('radio', { name: /^Uzcard/ }));
    const to = screen.getByRole('radiogroup', { name: uz['tx.toAccount'] });
    await user.click(within(to).getByRole('radio', { name: /^Roʻzgʻor uchun/ }));
    expect(screen.queryByLabelText(uz['tx.toAmount'])).not.toBeInTheDocument();
  });

  it('adds linked cashback on a new expense and cross-links parent & cashback in view/delete', async () => {
    const mock = recordingMock();
    const { user, amount } = await openForm(mock.fetch);
    await user.type(amount, '80000');
    await user.click(screen.getByRole('radio', { name: 'Oziq-ovqat' }));
    const accs = screen.getByRole('radiogroup', { name: uz['tx.account'] });
    await user.click(within(accs).getByRole('radio', { name: /^Humo karta/ }));
    await user.click(screen.getByRole('button', { name: uz['tx.cashbackAdd'] }));
    await user.type(screen.getByLabelText(uz['tx.cashback']), '4000');
    const cbAccs = screen.getByRole('radiogroup', { name: uz['tx.cashbackAccount'] });
    await user.click(within(cbAccs).getByRole('radio', { name: /^Uzcard/ }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));

    await waitFor(() => expect(mock.find('POST', /\/transactions$/)).toHaveLength(1));
    const post = mock.find('POST', /\/transactions$/)[0]!;
    expect(post.body).toMatchObject({ type: 'expense', amountMinor: 8_000_000, cashbackMinor: 400_000 });
    const expenseId = (post.response as { id: number }).id;

    // Fetch created transactions to find the linked cashback income row.
    const me = (await (await mock.fetch(new Request('http://app.test/api/v1/me'))).json()) as { households: { id: number }[] };
    const hid = me.households[0]!.id;
    const relRes = (await (await mock.fetch(new Request(`http://app.test/api/v1/households/${hid}/transactions?relatedId=${expenseId}`))).json()) as {
      items: { id: number; relatedId: number | null; amountMinor: number }[];
    };
    const cashbackTx = relRes.items[0]!;
    expect(cashbackTx.relatedId).toBe(expenseId);
    expect(cashbackTx.amountMinor).toBe(400_000);

    // Parent expense shows linked cashback and delete warning mentions cashback.
    const { unmount } = renderWithApp(<App />, mock.fetch, undefined, `/tx/${expenseId}`);
    // A fresh App renders the whole edit screen (lazy chunk, lookups): under a full parallel run that
    // takes longer than findBy's default second.
    const cbLink = await screen.findByRole('link', { name: /Keshbek: \+4\s?000/ }, { timeout: 5000 });
    expect(cbLink).toHaveAttribute('href', `/tx/${cashbackTx.id}`);
    await user.click(screen.getByRole('button', { name: uz['tx.delete'] }));
    const dialog = await screen.findByRole('alertdialog', { name: uz['tx.deleteConfirmTitle'] });
    expect(within(dialog).getByText(/keshbegi ham oʻchadi/)).toBeInTheDocument();
    unmount();

    // Cashback row shows link back to parent expense.
    renderWithApp(<App />, mock.fetch, undefined, `/tx/${cashbackTx.id}`);
    const parentLink = await screen.findByRole('link', { name: new RegExp(uz['tx.cashbackIncomeInfo']) }, { timeout: 5000 });
    expect(parentLink).toHaveAttribute('href', `/tx/${expenseId}`);
  });
});
