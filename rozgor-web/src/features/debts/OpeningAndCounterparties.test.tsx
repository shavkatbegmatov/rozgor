/** Old debts (debt_opening), "Ustama" and managing counterparties. */
import { describe, expect, it } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { uz } from '../../i18n/uz';
import { recordingMock, renderWithApp } from '../../test/render';

const fill = (key: string, params: Record<string, string>) => Object.entries(params).reduce((s, [k, v]) => s.replace(`{${k}}`, v), key);
type Mock = ReturnType<typeof recordingMock>;

const accountBalances = async (mock: Mock) => {
  const me = (await (await mock.fetch(new Request('http://app.test/api/v1/me'))).json()) as { households: { id: number }[] };
  const hid = me.households[0]!.id;
  const res = await mock.fetch(new Request(`http://app.test/api/v1/households/${hid}/accounts?includeArchived=true`));
  const { items } = (await res.json()) as { items: { id: number; balanceMinor: number }[] };
  return { hid, balances: Object.fromEntries(items.map((a) => [a.id, a.balanceMinor])) };
};

async function openDebt(mock: Mock, name: string) {
  const user = userEvent.setup();
  renderWithApp(<App />, mock.fetch, undefined, '/debts');
  await user.click(await screen.findByRole('link', { name: new RegExp(`^${name}`) }));
  await screen.findByRole('heading', { name, level: 1 });
  return user;
}

describe('entering a debt that already existed', () => {
  it('"Avvaldan bor": only the outstanding amount, no account; no account balance changes; shown as such', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const before = await accountBalances(mock);
    renderWithApp(<App />, mock.fetch, undefined, '/debts/new');
    const form = await screen.findByRole('form', { name: uz['debt.new.title'] });
    await user.click(within(form).getByRole('radio', { name: `+ ${uz['debt.counterpartyNew']}` }));
    await user.type(within(form).getByLabelText(uz['debt.cpName']), 'Rustam');

    const start = within(form).getByRole('radiogroup', { name: uz['debt.start.label'] });
    expect(within(start).getByRole('radio', { name: uz['debt.start.now'] })).toHaveAttribute('aria-checked', 'true');
    expect(within(form).getByText(uz['debt.start.nowHintLent'])).toBeInTheDocument();
    await user.click(within(start).getByRole('radio', { name: uz['debt.start.existing'] }));
    // The consequence in words, and no account to pick.
    expect(within(form).getByText(uz['debt.start.existingHint'])).toBeInTheDocument();
    expect(within(form).queryByRole('radiogroup', { name: uz['debt.accountLent'] })).not.toBeInTheDocument();

    // The amount is required here.
    await user.click(within(form).getByRole('button', { name: uz['debt.create'] }));
    expect(await within(form).findByText(uz['debt.err.existingAmountRequired'])).toBeInTheDocument();
    expect(mock.find('POST', /\/debts$/)).toHaveLength(0);

    await user.type(within(form).getByLabelText(uz['debt.amountExisting']), '1200000');
    await user.click(within(form).getByRole('button', { name: uz['debt.create'] }));
    await waitFor(() => expect(mock.find('POST', /\/debts$/)).toHaveLength(1));
    const post = mock.find('POST', /\/debts$/)[0]!;
    expect(post.status).toBe(201);
    expect(post.body).toMatchObject({ direction: 'lent', currency: 'UZS', counterparty: { name: 'Rustam' }, initial: { amountMinor: 120_000_000 } });
    expect((post.body as { initial: object }).initial).not.toHaveProperty('accountId');

    // The debt's page: the balance, and the starting balance among its movements with a clear label.
    expect(await screen.findByRole('heading', { name: 'Rustam', level: 1 })).toBeInTheDocument();
    expect(screen.getByText(uz['debt.left.lent'])).toBeInTheDocument();
    const row = (await screen.findByText(uz['debtTx.opening'])).closest('a')!;
    expect(within(row).getByText(uz['tx.badge.noAccount'])).toBeInTheDocument();
    // No money moved: unsigned.
    expect(within(row).getByText('1 200 000 soʻm')).toBeInTheDocument();
    expect((await accountBalances(mock)).balances).toEqual(before.balances);
  });

  it('a starting balance can be added later on the debt’s page; history labels it and opens it', async () => {
    const mock = recordingMock();
    const user = await openDebt(mock, 'Aziz aka');
    const before = await accountBalances(mock);
    await user.click(screen.getByRole('button', { name: uz['debt.opening.add'] }));
    const sheet = await screen.findByRole('dialog', { name: uz['debt.action.opening'] });
    expect(within(sheet).getByText(fill(uz['debt.actionHint.openingLent'], { name: 'Aziz aka' }))).toBeInTheDocument();
    expect(within(sheet).queryByRole('radiogroup')).not.toBeInTheDocument(); // no account, no category
    await user.type(within(sheet).getByLabelText(uz['debt.amountExisting']), '200000');
    await user.click(within(sheet).getByRole('button', { name: uz['debt.action.opening'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)).toHaveLength(1));
    const post = mock.find('POST', /\/transactions$/)[0]!;
    expect(post.status).toBe(201);
    expect(post.body).toMatchObject({ type: 'debt_opening', amountMinor: 20_000_000, debtId: expect.any(Number) as number });
    expect(post.body).not.toHaveProperty('accountId');
    expect(post.body).not.toHaveProperty('categoryId');
    expect(await screen.findByText('1 700 000 soʻm')).toBeInTheDocument();
    expect((await accountBalances(mock)).balances).toEqual(before.balances);

    // Among the debt's movements it has its own label, and its page says what it is.
    await user.click(await screen.findByRole('link', { name: new RegExp(uz['debtTx.opening']) }));
    expect(await screen.findByText(uz['tx.openingDebtInfo'])).toBeInTheDocument();
    expect(screen.getByRole('link', { name: new RegExp(fill(uz['tx.debtLink'], { name: 'Aziz aka' })) })).toBeInTheDocument();
    expect(screen.queryByRole('radiogroup', { name: uz['tx.account'] })).not.toBeInTheDocument();
  });

  it('history: the type filter lists debt_opening rows', async () => {
    const mock = recordingMock();
    const { hid } = await accountBalances(mock);
    const debts = (await (await mock.fetch(new Request(`http://app.test/api/v1/households/${hid}/debts`))).json()) as { items: { id: number; counterpartyId: number | null }[] };
    const debtId = debts.items.find((d) => d.counterpartyId !== null)!.id;
    await mock.fetch(new Request(`http://app.test/api/v1/households/${hid}/transactions`, { method: 'POST', body: JSON.stringify({ type: 'debt_opening', amountMinor: 5_000_000, debtId }) }));
    renderWithApp(<App />, mock.fetch, undefined, '/history?type=debt_opening');
    const row = (await screen.findByText(uz['debtTx.opening'])).closest('a')!;
    expect(within(row).getByText('50 000 soʻm')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: fill(uz['history.removeFilter'], { name: uz['tx.type.debt_opening'] }) })).toBeInTheDocument();
  });
});

describe('"Ustama" on a debt owed to us', () => {
  it('is an income-category charge without an account, and raises what they owe', async () => {
    const mock = recordingMock();
    const user = await openDebt(mock, 'Aziz aka');
    await user.click(screen.getByRole('button', { name: uz['debt.action.lentSurcharge'] }));
    const sheet = await screen.findByRole('dialog', { name: uz['debt.action.lentSurcharge'] });
    expect(within(sheet).getByText(fill(uz['debt.actionHint.lentSurcharge'], { name: 'Aziz aka' }))).toBeInTheDocument();
    expect(within(sheet).getByRole('radio', { name: 'Boshqa daromad' })).toHaveAttribute('aria-checked', 'true');
    expect(within(sheet).queryByRole('radiogroup', { name: uz['tx.toAccount'] })).not.toBeInTheDocument();
    await user.type(within(sheet).getByLabelText(uz['tx.amount']), '50000');
    await user.click(within(sheet).getByRole('button', { name: uz['debt.action.lentSurcharge'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)).toHaveLength(1));
    const categories = (mock.find('GET', /\/categories$/)[0]!.response as { items: { id: number; systemKey: string | null }[] }).items;
    const body = mock.find('POST', /\/transactions$/)[0]!.body;
    expect(body).toMatchObject({ type: 'debt_charge', amountMinor: 5_000_000, categoryId: categories.find((c) => c.systemKey === 'other_income')!.id });
    expect(body).not.toHaveProperty('accountId');
    expect(await screen.findByText('1 550 000 soʻm')).toBeInTheDocument();
    expect(await screen.findByRole('link', { name: new RegExp(uz['debtTx.surcharge']) })).toBeInTheDocument();
  });
});

describe('counterparties', () => {
  it('are reached from Debts; rename and clear the phone (only the changes and the kind are sent)', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/debts');
    await user.click(await screen.findByRole('link', { name: uz['cp.title'] }));
    expect(await screen.findByRole('heading', { name: uz['cp.title'], level: 1 })).toBeInTheDocument();
    await user.click(await screen.findByRole('button', { name: /^Aziz aka/ }));
    const sheet = await screen.findByRole('dialog', { name: uz['cp.editTitle'] });
    const name = within(sheet).getByLabelText(uz['debt.cpName']);
    expect(name).toHaveValue('Aziz aka');
    await user.clear(name);
    await user.type(name, 'Aziz Karimov');
    await user.clear(within(sheet).getByLabelText(uz['debt.cpPhone']));
    await user.click(within(sheet).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/counterparties\/\d+$/)).toHaveLength(1));
    expect(mock.find('PATCH', /\/counterparties\/\d+$/)[0]).toMatchObject({ body: { kind: 'person', name: 'Aziz Karimov', phone: null }, status: 200 });
    expect(Object.keys(mock.find('PATCH', /\/counterparties\/\d+$/)[0]!.body as object).sort()).toEqual(['kind', 'name', 'phone']);
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(await screen.findByRole('button', { name: /^Aziz Karimov/ })).toBeInTheDocument();
  });

  it('archived: not offered for a new debt, but its debts keep the name', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const { unmount } = renderWithApp(<App />, mock.fetch, undefined, '/debts/counterparties');
    await user.click(await screen.findByRole('button', { name: /^Sherzod/ }));
    const sheet = await screen.findByRole('dialog', { name: uz['cp.editTitle'] });
    expect(within(sheet).getByText(uz['cp.archiveHint'])).toBeInTheDocument();
    await user.click(within(sheet).getByRole('button', { name: uz['cp.archive'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/counterparties\/\d+$/)).toHaveLength(1));
    expect(mock.find('PATCH', /\/counterparties\/\d+$/)[0]).toMatchObject({ body: { kind: 'person', archived: true }, status: 200 });
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    const row = await screen.findByRole('button', { name: /^Sherzod/ });
    expect(within(row).getByText(uz['cp.archived'])).toBeInTheDocument();
    unmount();

    const second = renderWithApp(<App />, mock.fetch, undefined, '/debts/new');
    const form = await screen.findByRole('form', { name: uz['debt.new.title'] });
    expect(within(form).getByRole('radio', { name: /^Aziz aka/ })).toBeInTheDocument();
    expect(within(form).queryByRole('radio', { name: /^Sherzod/ })).not.toBeInTheDocument();
    second.unmount();

    renderWithApp(<App />, mock.fetch, undefined, '/debts');
    expect((await screen.findAllByRole('link', { name: /^Sherzod/ })).length).toBeGreaterThan(0);
  });

  it('a debt’s page links to its counterparty', async () => {
    const mock = recordingMock();
    const user = await openDebt(mock, 'Baraka doʻkoni');
    await user.click(screen.getByRole('link', { name: fill(uz['cp.editLink'], { name: 'Baraka doʻkoni' }) }));
    const sheet = await screen.findByRole('dialog', { name: uz['cp.editTitle'] });
    expect(within(sheet).getByLabelText(uz['debt.cpName'])).toHaveValue('Baraka doʻkoni');
    expect(within(sheet).getByLabelText(uz['cp.note'])).toHaveValue('mahalla doʻkoni');
  });

  it('a viewer sees the list but cannot edit', async () => {
    const viewer = recordingMock({ role: 'viewer' });
    renderWithApp(<App />, viewer.fetch, undefined, '/debts/counterparties?edit=1');
    expect(await screen.findAllByText('Hamkorbank')).not.toHaveLength(0);
    expect(screen.queryByRole('button', { name: /^Hamkorbank/ })).not.toBeInTheDocument();
  });
});
