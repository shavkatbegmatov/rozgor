import { describe, expect, it } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import { uz } from '../../i18n/uz';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';

const fill = (key: string, params: Record<string, string>) => Object.entries(params).reduce((s, [k, v]) => s.replace(`{${k}}`, v), key);
const section = (title: string) => screen.getByRole('heading', { name: title }).closest('section')!;
const posts = (mock: ReturnType<typeof recordingMock>, pattern: RegExp) => mock.find('POST', pattern);

type Category = { id: number; name: string; systemKey: string | null };
function categoriesOf(mock: ReturnType<typeof recordingMock>): Category[] {
  return (mock.find('GET', /\/categories$/)[0]!.response as { items: Category[] }).items;
}

async function openDebt(mock: ReturnType<typeof recordingMock>, name: string, fetch: FetchLike = mock.fetch) {
  const user = userEvent.setup();
  renderWithApp(<App />, fetch, undefined, '/debts');
  await user.click(await screen.findByRole('link', { name: new RegExp(`^${name}`) }));
  await screen.findByRole('heading', { name, level: 1 });
  return user;
}

describe('debts list', () => {
  it('is reached from the Home card, which shows both directions per currency', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/');
    const card = (await screen.findByRole('heading', { name: uz['home.debts'] })).closest('section')!;
    await within(card).findByText('1 500 000 soʻm');
    expect(within(card).getByText(uz['debts.owedToUs'])).toBeInTheDocument();
    expect(within(card).getByText('300 $')).toBeInTheDocument(); // USD kept apart, never added
    expect(within(card).getByText('13 820 000 soʻm')).toBeInTheDocument();
    expect(within(card).getByText(fill(uz['home.debtsOverdue'], { count: '1' }))).toBeInTheDocument();

    await user.click(within(card).getByRole('link', { name: uz['home.debtsOpen'] }));
    expect(await screen.findByRole('heading', { name: uz['debts.title'], level: 1 })).toBeInTheDocument();
  });

  it('groups open debts with per-currency totals and marks overdue / due soon in words', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/debts');
    await screen.findByRole('link', { name: /^Aziz aka/ });

    const owed = section(uz['debts.owedToUs']);
    const owedLinks = within(owed).getAllByRole('link');
    expect(owedLinks.map((a) => a.textContent)).toEqual([expect.stringMatching(/^Sherzod/), expect.stringMatching(/^Aziz aka/)]);
    expect(within(owedLinks[0]!).getByText(uz['debts.overdue'])).toBeInTheDocument();
    expect(within(owedLinks[1]!).getByText(uz['debts.dueSoon'])).toBeInTheDocument();
    expect(within(owed).getByText(fill(uz['summary.total'], { amount: '300 $ · 1 500 000 soʻm' }))).toBeInTheDocument();

    const owe = section(uz['debts.weOwe']);
    expect(within(owe).getByRole('link', { name: /^Hamkorbank/ })).toBeInTheDocument();
    expect(within(owe).getByRole('link', { name: /^Baraka doʻkoni/ })).toBeInTheDocument();
    expect(within(owe).getByText(fill(uz['summary.total'], { amount: '13 820 000 soʻm' }))).toBeInTheDocument();

    const family = section(uz['debts.internal']);
    expect(within(family).getByText('Siz Jasurga 300 000 soʻm qarzdorsiz')).toBeInTheDocument();
    expect(within(family).getByText('Onam sizga 180 000 soʻm qarzdor')).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: /^Malika opa/ })).not.toBeInTheDocument();

    await user.click(screen.getByRole('radio', { name: uz['debts.closed'] }));
    expect(await screen.findByRole('link', { name: /^Malika opa/ })).toBeInTheDocument();
    await waitFor(() => expect(mock.find('GET', /\/debts$/).some((r) => r.query.get('state') === 'closed')).toBe(true));
  });
});

describe('opening a debt', () => {
  it('shop credit with an inline counterparty and no first movement', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/debts/new?variant=shop');
    const form = await screen.findByRole('form', { name: uz['debt.new.title'] });
    expect(within(form).getByRole('radio', { name: new RegExp(`^${uz['debt.variant.shop']}`) })).toHaveAttribute('aria-checked', 'true');
    await user.click(within(form).getByRole('radio', { name: `+ ${uz['debt.counterpartyNew']}` }));
    await user.type(within(form).getByLabelText(uz['debt.cpName']), 'Oybek doʻkoni');
    expect(within(form).getByRole('radio', { name: uz['cp.kind.shop'] })).toHaveAttribute('aria-checked', 'true');
    await user.type(within(form).getByLabelText(uz['debt.cpPhone']), '+998 90 111 22 33');
    await user.click(within(form).getByRole('button', { name: uz['debt.create'] }));

    await waitFor(() => expect(posts(mock, /\/debts$/)).toHaveLength(1));
    const [post] = posts(mock, /\/debts$/);
    expect(post!.status).toBe(201);
    expect(post!.body).toMatchObject({ direction: 'borrowed', currency: 'UZS', counterparty: { name: 'Oybek doʻkoni', kind: 'shop', phone: '+998901112233' } });
    expect(post!.body).not.toHaveProperty('initial');
    expect(post!.body).not.toHaveProperty('counterpartyId');
    // Saved → the new debt's page (replacing the form).
    expect(await screen.findByRole('heading', { name: 'Oybek doʻkoni', level: 1 })).toBeInTheDocument();
    expect(screen.getByText(uz['debt.left.settled'])).toBeInTheDocument();
  });

  it('a bank loan with the first movement and a monthly plan (amount and day together)', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/debts/new');
    const form = await screen.findByRole('form', { name: uz['debt.new.title'] });
    await user.click(within(form).getByRole('radio', { name: new RegExp(`^${uz['debt.variant.bank']}`) }));
    await user.click(within(form).getByRole('radio', { name: /^Hamkorbank/ }));
    await user.type(within(form).getByLabelText(uz['debt.amount']), '5000000');
    const accounts = within(form).getByRole('radiogroup', { name: uz['debt.accountBorrowed'] });
    await user.click(within(accounts).getByRole('radio', { name: /^Uzcard/ }));

    // The plan is on for a bank loan: both fields are required.
    await user.click(within(form).getByRole('button', { name: uz['debt.create'] }));
    expect(await within(form).findByText(uz['debt.err.planAmountRequired'])).toBeInTheDocument();
    expect(within(form).getByText(uz['debt.err.planDayRequired'])).toBeInTheDocument();
    expect(posts(mock, /\/debts$/)).toHaveLength(0);

    await user.type(within(form).getByLabelText(uz['debt.planAmount']), '480000');
    await user.selectOptions(within(form).getByLabelText(uz['debt.planDay']), '10');
    await user.click(within(form).getByRole('button', { name: uz['debt.create'] }));
    await waitFor(() => expect(posts(mock, /\/debts$/)).toHaveLength(1));
    const body = posts(mock, /\/debts$/)[0]!.body as Record<string, unknown>;
    // Money moving now ("Hozir", the default): the account goes with the first movement.
    expect(body).toMatchObject({ direction: 'borrowed', planAmountMinor: 48_000_000, planDay: 10, initial: { amountMinor: 500_000_000, accountId: expect.any(Number) as number } });
    expect(typeof body.counterpartyId).toBe('number');
    expect(body).not.toHaveProperty('currency');
    expect(await screen.findByText('5 000 000 soʻm')).toBeInTheDocument();
  });

  it('needs a counterparty, and an account once an amount is typed', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/debts/new');
    const form = await screen.findByRole('form', { name: uz['debt.new.title'] });
    await user.type(within(form).getByLabelText(uz['debt.amount']), '100000');
    await user.click(within(form).getByRole('button', { name: uz['debt.create'] }));
    expect(await within(form).findByText(uz['debt.err.counterpartyRequired'])).toBeInTheDocument();
    expect(within(form).getByText(uz['debt.err.accountRequired'])).toBeInTheDocument();
    expect(posts(mock, /\/debts$/)).toHaveLength(0);
  });

  it('409 limit_reached is explained', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const limited: FetchLike = async (req) =>
      req.method === 'POST' && new URL(req.url).pathname.endsWith('/debts')
        ? jsonResponse(409, { error: { code: 'limit_reached', message: 'x', details: { limit: 'debts' } } })
        : mock.fetch(req);
    renderWithApp(<App />, limited, undefined, '/debts/new');
    const form = await screen.findByRole('form', { name: uz['debt.new.title'] });
    await user.click(within(form).getByRole('radio', { name: /^Aziz aka/ }));
    await user.click(within(form).getByRole('button', { name: uz['debt.create'] }));
    expect(await screen.findByText(uz['debt.err.limit'])).toBeInTheDocument();
    expect(screen.getByRole('form', { name: uz['debt.new.title'] })).toBeInTheDocument();
  });
});

describe('debt detail: movements in plain words', () => {
  it('lent: "Qaytardi" is debt_in to an account; overpaying is refused before sending', async () => {
    const mock = recordingMock();
    const user = await openDebt(mock, 'Aziz aka');
    expect(screen.getByText(uz['debt.left.lent'])).toBeInTheDocument();
    expect(screen.getByText('1 500 000 soʻm')).toBeInTheDocument();
    // Its movements come from the history filtered by the debt.
    await waitFor(() => expect(mock.find('GET', /\/transactions$/).some((r) => r.query.get('debtId') !== null)).toBe(true));
    expect(await screen.findByRole('link', { name: new RegExp(uz['debtTx.lentOut']) })).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: uz['debt.action.lentRepaid'] }));
    const sheet = await screen.findByRole('dialog', { name: uz['debt.action.lentRepaid'] });
    expect(within(sheet).getByText(fill(uz['debt.actionHint.lentRepaid'], { name: 'Aziz aka' }))).toBeInTheDocument();
    await user.type(within(sheet).getByLabelText(uz['tx.amount']), '2000000');
    await user.click(within(within(sheet).getByRole('radiogroup', { name: uz['tx.toAccount'] })).getByRole('radio', { name: /^Humo karta/ }));
    await user.click(within(sheet).getByRole('button', { name: uz['debt.action.lentRepaid'] }));
    expect(await within(sheet).findByText(fill(uz['debt.err.overpay'], { amount: '1 500 000 soʻm' }))).toBeInTheDocument();
    expect(posts(mock, /\/transactions$/)).toHaveLength(0);

    await user.clear(within(sheet).getByLabelText(uz['tx.amount']));
    await user.type(within(sheet).getByLabelText(uz['tx.amount']), '100000');
    await user.click(within(sheet).getByRole('button', { name: uz['debt.action.lentRepaid'] }));
    await waitFor(() => expect(posts(mock, /\/transactions$/)).toHaveLength(1));
    const post = posts(mock, /\/transactions$/)[0]!;
    expect(post.status).toBe(201);
    expect(post.body).toMatchObject({ type: 'debt_in', amountMinor: 10_000_000, debtId: expect.any(Number) as number, accountId: expect.any(Number) as number });
    expect(post.body).not.toHaveProperty('categoryId');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(await screen.findByText('1 400 000 soʻm')).toBeInTheDocument();
  });

  it('lent: "Yana berdim" is debt_out; "Kechdim" writes off the rest, then the debt can be closed and reopened', async () => {
    const mock = recordingMock();
    const user = await openDebt(mock, 'Aziz aka');
    const close = screen.getByRole('button', { name: uz['debt.close'] });
    expect(close).toBeDisabled();
    expect(screen.getByText(fill(uz['debt.closeUnavailable'], { repaid: uz['debt.action.lentRepaid'], writeOff: uz['debt.action.lentWriteOff'] }))).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: uz['debt.action.lentMore'] }));
    let sheet = await screen.findByRole('dialog', { name: uz['debt.action.lentMore'] });
    await user.type(within(sheet).getByLabelText(uz['tx.amount']), '50000');
    await user.click(within(within(sheet).getByRole('radiogroup', { name: uz['tx.fromAccount'] })).getByRole('radio', { name: /^Humo karta/ }));
    await user.click(within(sheet).getByRole('button', { name: uz['debt.action.lentMore'] }));
    await waitFor(() => expect(posts(mock, /\/transactions$/)).toHaveLength(1));
    expect(posts(mock, /\/transactions$/)[0]!.body).toMatchObject({ type: 'debt_out', amountMinor: 5_000_000 });
    expect(await screen.findByText('1 550 000 soʻm')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: uz['debt.action.lentWriteOff'] }));
    sheet = await screen.findByRole('dialog', { name: uz['debt.action.lentWriteOff'] });
    // The write-off category is preselected; "Hammasi" fills in the whole balance.
    expect(within(sheet).getByRole('radio', { name: 'Qarzdan kechish' })).toHaveAttribute('aria-checked', 'true');
    expect(within(sheet).queryByRole('radiogroup', { name: uz['tx.fromAccount'] })).not.toBeInTheDocument();
    await user.click(within(sheet).getByRole('button', { name: uz['debt.action.all'] }));
    expect(within(sheet).getByLabelText(uz['tx.amount'])).toHaveValue('1 550 000');
    await user.click(within(sheet).getByRole('button', { name: uz['debt.action.lentWriteOff'] }));
    await waitFor(() => expect(posts(mock, /\/transactions$/)).toHaveLength(2));
    const writeOff = categoriesOf(mock).find((c) => c.systemKey === 'debt_writeoff')!;
    const body = posts(mock, /\/transactions$/)[1]!.body as Record<string, unknown>;
    expect(body).toMatchObject({ type: 'debt_charge', amountMinor: 155_000_000, categoryId: writeOff.id });
    expect(body).not.toHaveProperty('accountId');

    expect(await screen.findByText(uz['debt.left.settled'])).toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole('button', { name: uz['debt.close'] })).toBeEnabled());
    await user.click(screen.getByRole('button', { name: uz['debt.close'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/debts\/\d+$/)).toHaveLength(1));
    expect(mock.find('PATCH', /\/debts\/\d+$/)[0]).toMatchObject({ body: { closed: true }, status: 200 });
    expect(await screen.findByText(uz['debt.closedInfo'])).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: uz['debt.action.lentMore'] })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: uz['debt.reopen'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/debts\/\d+$/)[1]).toMatchObject({ body: { closed: false }, status: 200 }));
  });

  it('borrowed: "Nasiyaga xarid" (category, no account), "Qaytardim" (debt_out), "Yana oldim" (debt_in), "Kechildi" (income category)', async () => {
    const mock = recordingMock();
    const user = await openDebt(mock, 'Baraka doʻkoni');
    expect(screen.getByText(uz['debt.left.borrowed'])).toBeInTheDocument();
    const categories = categoriesOf(mock);

    await user.click(screen.getByRole('button', { name: uz['debt.action.borrowedPurchase'] }));
    let sheet = await screen.findByRole('dialog', { name: uz['debt.action.borrowedPurchase'] });
    await user.type(within(sheet).getByLabelText(uz['tx.amount']), '80000');
    await user.click(within(sheet).getByRole('button', { name: uz['debt.action.borrowedPurchase'] }));
    expect(await within(sheet).findByText(uz['tx.err.categoryRequired'])).toBeInTheDocument();
    await user.click(within(sheet).getByRole('radio', { name: 'Oziq-ovqat' }));
    await user.click(within(sheet).getByRole('button', { name: uz['debt.action.borrowedPurchase'] }));
    await waitFor(() => expect(posts(mock, /\/transactions$/)).toHaveLength(1));
    const food = categories.find((c) => c.name === 'Oziq-ovqat')!;
    const purchase = posts(mock, /\/transactions$/)[0]!.body as Record<string, unknown>;
    expect(purchase).toMatchObject({ type: 'debt_charge', categoryId: food.id, amountMinor: 8_000_000 });
    expect(purchase).not.toHaveProperty('accountId');
    expect(await screen.findByText('350 000 soʻm')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: uz['debt.action.borrowedRepaid'] }));
    sheet = await screen.findByRole('dialog', { name: uz['debt.action.borrowedRepaid'] });
    await user.type(within(sheet).getByLabelText(uz['tx.amount']), '100000');
    await user.click(within(within(sheet).getByRole('radiogroup', { name: uz['tx.fromAccount'] })).getByRole('radio', { name: /^Humo karta/ }));
    await user.click(within(sheet).getByRole('button', { name: uz['debt.action.borrowedRepaid'] }));
    await waitFor(() => expect(posts(mock, /\/transactions$/)).toHaveLength(2));
    expect(posts(mock, /\/transactions$/)[1]!.body).toMatchObject({ type: 'debt_out', amountMinor: 10_000_000 });
    expect(await screen.findByText('250 000 soʻm')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: uz['debt.action.borrowedMore'] }));
    sheet = await screen.findByRole('dialog', { name: uz['debt.action.borrowedMore'] });
    expect(within(sheet).getByText('Baraka doʻkonidan yana qarz oldingiz: qarz oshadi.')).toBeInTheDocument();
    await user.type(within(sheet).getByLabelText(uz['tx.amount']), '20000');
    await user.click(within(within(sheet).getByRole('radiogroup', { name: uz['tx.toAccount'] })).getByRole('radio', { name: /^Humo karta/ }));
    await user.click(within(sheet).getByRole('button', { name: uz['debt.action.borrowedMore'] }));
    await waitFor(() => expect(posts(mock, /\/transactions$/)).toHaveLength(3));
    expect(posts(mock, /\/transactions$/)[2]!.body).toMatchObject({ type: 'debt_in', amountMinor: 2_000_000 });
    expect(await screen.findByText('270 000 soʻm')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: uz['debt.action.borrowedForgiven'] }));
    sheet = await screen.findByRole('dialog', { name: uz['debt.action.borrowedForgiven'] });
    expect(within(sheet).getByRole('radio', { name: 'Kechilgan qarz' })).toHaveAttribute('aria-checked', 'true');
    await user.type(within(sheet).getByLabelText(uz['tx.amount']), '70000');
    await user.click(within(sheet).getByRole('button', { name: uz['debt.action.borrowedForgiven'] }));
    await waitFor(() => expect(posts(mock, /\/transactions$/)).toHaveLength(4));
    const forgiven = categories.find((c) => c.systemKey === 'debt_forgiven')!;
    expect(posts(mock, /\/transactions$/)[3]!.body).toMatchObject({ type: 'debt_charge', categoryId: forgiven.id, amountMinor: 7_000_000 });
    expect(await screen.findByText('200 000 soʻm')).toBeInTheDocument();
  });

  it('server 422 out_of_range and 422 archived get debt-specific messages; archived says which thing', async () => {
    const mock = recordingMock();
    let next: 'out_of_range' | 'archived' | 'archived:debtId' | 'archived:accountId' = 'out_of_range';
    const failing: FetchLike = async (req) => {
      if (req.method === 'POST' && new URL(req.url).pathname.endsWith('/transactions')) {
        if (next === 'out_of_range') return jsonResponse(422, { error: { code: 'validation_failed', message: 'x', details: { fields: { amountMinor: 'out_of_range' } } } });
        const field = next.split(':')[1];
        return jsonResponse(422, { error: { code: 'archived', message: 'x', ...(field ? { details: { fields: { [field]: 'archived' } } } : {}) } });
      }
      return mock.fetch(req);
    };
    const user = await openDebt(mock, 'Aziz aka', failing);
    await user.click(screen.getByRole('button', { name: uz['debt.action.lentRepaid'] }));
    const sheet = await screen.findByRole('dialog', { name: uz['debt.action.lentRepaid'] });
    await user.type(within(sheet).getByLabelText(uz['tx.amount']), '1000');
    await user.click(within(within(sheet).getByRole('radiogroup', { name: uz['tx.toAccount'] })).getByRole('radio', { name: /^Humo karta/ }));
    await user.click(within(sheet).getByRole('button', { name: uz['debt.action.lentRepaid'] }));
    expect(await within(sheet).findByText(uz['debt.err.overpayServer'])).toBeInTheDocument();
    // No details, and nothing the form picked is archived or closed: not claimed to be the debt.
    next = 'archived';
    await user.click(within(sheet).getByRole('button', { name: uz['debt.action.lentRepaid'] }));
    expect(await within(sheet).findByText(uz['debt.err.archivedUnknown'])).toBeInTheDocument();
    expect(within(sheet).queryByText(uz['debt.err.closed'])).not.toBeInTheDocument();
    next = 'archived:accountId';
    await user.click(within(sheet).getByRole('button', { name: uz['debt.action.lentRepaid'] }));
    expect(await within(sheet).findByText(uz['tx.err.accountArchived'])).toBeInTheDocument();
    next = 'archived:debtId';
    await user.click(within(sheet).getByRole('button', { name: uz['debt.action.lentRepaid'] }));
    expect(await within(sheet).findByText(uz['debt.err.closed'])).toBeInTheDocument();
  });

  it('edits the due date and the plan; the plan fields go together', async () => {
    const mock = recordingMock();
    const user = await openDebt(mock, 'Hamkorbank');
    expect(screen.getByText(fill(uz['debt.info.planValue'], { day: '15', amount: '1 450 000 soʻm' }))).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: uz['debt.edit'] }));
    const sheet = await screen.findByRole('dialog', { name: uz['debt.edit'] });
    await user.click(within(sheet).getByRole('checkbox', { name: new RegExp(uz['debt.plan']) }));
    await user.clear(within(sheet).getByLabelText(uz['debt.dueOn']));
    await user.click(within(sheet).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/debts\/\d+$/)).toHaveLength(1));
    expect(mock.find('PATCH', /\/debts\/\d+$/)[0]).toMatchObject({ body: { dueOn: null, planAmountMinor: null, planDay: null }, status: 200 });
    expect(await screen.findByText(uz['debt.planOff'])).toBeInTheDocument();
  });

  it('an internal debt shows who owes whom from my side and how to pay it back', async () => {
    const mock = recordingMock();
    const user = userEvent.setup();
    renderWithApp(<App />, mock.fetch, undefined, '/debts');
    await user.click((await screen.findByText('Siz Jasurga 300 000 soʻm qarzdorsiz')).closest('a')!);
    expect(await screen.findByRole('heading', { name: uz['debt.internal.title'], level: 1 })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: uz['debt.internal.repay'] }).getAttribute('href')).toMatch(/^\/tx\/new\?type=transfer&loan=repay/);
    expect(screen.queryByRole('button', { name: uz['debt.close'] })).not.toBeInTheDocument();
  });

  it('"pay it back" prefills my account and Jasur’s, in the debt currency, and says so', async () => {
    const mock = recordingMock();
    const user = userEvent.setup();
    renderWithApp(<App />, mock.fetch, undefined, '/debts');
    await user.click((await screen.findByText('Siz Jasurga 300 000 soʻm qarzdorsiz')).closest('a')!);
    await screen.findByRole('heading', { name: uz['debt.internal.title'], level: 1 });
    const accounts = (mock.find('GET', /\/accounts$/)[0]!.response as { items: { id: number; name: string; ownerMemberId: number | null; currency: string }[] }).items;
    const members = (mock.find('GET', /\/households\/\d+$/)[0]!.response as { members: { id: number; displayName: string }[] }).members;
    const owner = (name: string) => members.find((m) => m.displayName === name)!.id;
    // My first UZS account ("Naqd pul") → Jasur's first UZS account ("Uzcard").
    const from = accounts.find((a) => a.ownerMemberId === owner('Dilnoza') && a.currency === 'UZS')!;
    const to = accounts.find((a) => a.ownerMemberId === owner('Jasur') && a.currency === 'UZS')!;
    const link = screen.getByRole('link', { name: uz['debt.internal.repay'] });
    expect(link.getAttribute('href')).toBe(`/tx/new?type=transfer&loan=repay&from=${from.id}&to=${to.id}`);
    expect(screen.getByText(fill(uz['debt.internal.repayAccounts'], { fromOwner: 'Dilnoza', from: 'Naqd pul', toOwner: 'Jasur', to: 'Uzcard' }))).toBeInTheDocument();

    await user.click(link);
    const fromGroup = await screen.findByRole('radiogroup', { name: uz['tx.fromAccount'] });
    expect(within(fromGroup).getByRole('radio', { name: /^Naqd pul/, checked: true })).toBeInTheDocument();
    expect(within(screen.getByRole('radiogroup', { name: uz['tx.toAccount'] })).getByRole('radio', { name: /^Uzcard/ })).toHaveAttribute('aria-checked', 'true');
    expect(within(screen.getByRole('radiogroup', { name: uz['tx.purpose.label'] })).getByRole('radio', { name: uz['purpose.repay'] })).toHaveAttribute('aria-checked', 'true');
  });
});

describe('debts: role gating', () => {
  it('viewer sees debts and their movements but is offered nothing to change', async () => {
    const mock = recordingMock({ role: 'viewer' });
    const user = userEvent.setup();
    renderWithApp(<App />, mock.fetch, undefined, '/debts');
    await screen.findByRole('link', { name: /^Aziz aka/ });
    expect(screen.queryByRole('link', { name: uz['debts.add'] })).not.toBeInTheDocument();
    await user.click(screen.getByRole('link', { name: /^Aziz aka/ }));
    await screen.findByRole('heading', { name: 'Aziz aka', level: 1 });
    expect(screen.getByText(uz['debt.readOnly'])).toBeInTheDocument();
    for (const key of ['debt.action.lentMore', 'debt.action.lentRepaid', 'debt.action.lentWriteOff', 'debt.close', 'debt.edit'] as const) {
      expect(screen.queryByRole('button', { name: uz[key] })).not.toBeInTheDocument();
    }
    expect(await screen.findByRole('link', { name: new RegExp(uz['debtTx.lentOut']) })).toBeInTheDocument();
    expect(mock.requests.filter((r) => r.status === 403)).toHaveLength(0);
  });

  it('viewer opening /debts/new gets an explanation; the server agrees with 403', async () => {
    const mock = recordingMock({ role: 'viewer' });
    renderWithApp(<App />, mock.fetch, undefined, '/debts/new');
    expect(await screen.findByText(uz['debt.readOnly'])).toBeInTheDocument();
    const hid = (mock.find('GET', /\/households\/\d+$/)[0]!.response as { id: number }).id;
    const res = await mock.fetch(new Request(`http://app.test/api/v1/households/${hid}/debts`, { method: 'POST', body: JSON.stringify({ direction: 'lent', counterparty: { name: 'X' } }) }));
    expect(res.status).toBe(403);
  });

  it('proxy may record debts and movements', async () => {
    const mock = recordingMock({ role: 'proxy' });
    await openDebt(mock, 'Aziz aka');
    expect(screen.getByRole('button', { name: uz['debt.action.lentRepaid'] })).toBeEnabled();
  });
});
