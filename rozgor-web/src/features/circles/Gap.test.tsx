import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import type { MockOptions } from '../../api/mock';
import type { Account, Circle, Gap, GapCreate, GapDetail, GapPaymentCreate, Transaction } from '../../api/types';
import { uz } from '../../i18n/uz';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';
import { uzCircle } from './strings';

/**
 * Gaps (navbatli jamgʻarma) over the seeded mock (api/mockCircles.ts), the clock fixed to 15
 * November 2026, 12:00 in Tashkent. "Opa-singillar gapi": monthly, 1 000 000 soʻm, queue Ota-onam →
 * Akamlar → us ("Dilnoza va Jasur", id 100). Round 1 (21 October) is paid; round 2 (21 November,
 * the current one, to Akamlar) has Ota-onam's payment pending and ours not made; round 3
 * (21 December) is ours to receive. `circle: 'two'` makes Ota-onam the user's second household.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const U = { ...uz, ...uzCircle };
type Key = keyof typeof U;
const fill = (key: Key, params: Record<string, string | number> = {}) =>
  Object.entries(params).reduce<string>((s, [k, v]) => s.replace(`{${k}}`, String(v)), U[key]);

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

type Mock = ReturnType<typeof recordingMock>;
const get = async <T,>(mock: Mock, path: string): Promise<T> => (await (await mock.fetch(new Request(`http://app.test${path}`))).json()) as T;

async function open(route: string | ((mock: Mock) => Promise<string>), options: MockOptions = {}, wrap?: (inner: FetchLike) => FetchLike) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  const path = typeof route === 'string' ? route : await route(mock);
  renderWithApp(<App />, wrap ? wrap(mock.fetch) : mock.fetch, undefined, path);
  return { user, mock };
}

const override =
  (method: string, pattern: RegExp, respond: (request: Request) => Response | Promise<Response>) =>
  (inner: FetchLike): FetchLike =>
  async (request) =>
    request.method === method && pattern.test(new URL(request.url).pathname) ? respond(request) : inner(request);

/** The seeded gap's ids, as a bot link would carry them. */
async function seeded(mock: Mock) {
  const circle = (await get<{ items: Circle[] }>(mock, '/api/v1/circles')).items[0]!;
  const gap = (await get<{ items: Gap[] }>(mock, `/api/v1/circles/${circle.id}/gaps`)).items[0]!;
  return { circleId: circle.id, gapId: gap.id };
}
const gapPath = async (mock: Mock) => {
  const { circleId, gapId } = await seeded(mock);
  return `/circles/${circleId}/gaps/${gapId}`;
};

const focus = () => screen.getByTestId('gap-focus').closest('section')!;
const GAP_ACCOUNT = 'Gap: Opa-singillar gapi';
const accountsOf = (mock: Mock, hid: number) => get<{ items: Account[] }>(mock, `/api/v1/households/${hid}/accounts`).then((r) => r.items);
/** The ledger section of the gap screen («Gap hisobingiz»), once it is there. */
const ledgerList = () => screen.findByRole('list', { name: U['gap.ledger.title'] });
const payerRow = (scope: HTMLElement, householdId: number) => within(scope).getAllByRole('listitem').find((li) => li.dataset.household === String(householdId))!;

async function openGap(options: MockOptions = {}, wrap?: (inner: FetchLike) => FetchLike) {
  const r = await open(gapPath, options, wrap);
  await screen.findByRole('heading', { level: 1, name: 'Opa-singillar gapi' });
  return r;
}

describe('gap in the circle', () => {
  it('the circle lists the gap with its current round, apart from the pots', async () => {
    const { user } = await open('/circles');
    await user.click(await screen.findByRole('link', { name: /Katta oila/ }));
    await screen.findByRole('heading', { level: 1, name: 'Katta oila' });
    const gaps = await screen.findByRole('list', { name: U['gap.list'] });
    const row = within(gaps).getByRole('link', { name: /Opa-singillar gapi/ });
    expect(row).toHaveTextContent(fill('gap.listLine', { round: 2, label: 'Akamlar', date: '21-noyabr' }));
    expect(row).toHaveTextContent(fill('gap.progress', { confirmed: 0, payers: 2 }));
    // Not among the pots (listPots leaves gaps out).
    expect(within(screen.getByRole('list', { name: U['pot.list'] })).queryByText('Opa-singillar gapi')).toBeNull();
    await user.click(row);
    await screen.findByRole('heading', { level: 1, name: 'Opa-singillar gapi' });
  });

  it('the gap: the current round with who paid, and every round with its state', async () => {
    await openGap();
    const summary = screen.getByRole('region', { name: U['gap.summary'] });
    expect(summary).toHaveTextContent(fill('gap.schedule.monthly', { day: 21 }));
    expect(summary).toHaveTextContent(fill('gap.participants', { count: 3 }));
    expect(summary.textContent).toMatch(/Har navbatda oluvchiga: 2.000.000.soʻm/);
    const current = focus();
    expect(within(current).getByRole('heading', { name: U['gap.current'] })).toBeInTheDocument();
    expect(current).toHaveTextContent(fill('gap.recipient', { label: 'Akamlar' }));
    expect(current).toHaveTextContent(fill('gap.due', { date: '21-noyabr' }));
    expect(current).toHaveTextContent(fill('gap.pendingCount', { count: 1 }));
    const payments = within(current).getByRole('list', { name: U['gap.payments'] });
    expect(payerRow(payments, 9002)).toHaveTextContent(U['gap.status.pending']);
    expect(payerRow(payments, 100)).toHaveTextContent(U['gap.status.none']);
    // Not ours to decide (Akamlar receive); ours to pay.
    expect(within(payments).queryByRole('button', { name: /^Tasdiqlash/ })).toBeNull();
    expect(within(payerRow(payments, 100)).getByRole('button', { name: fill('gap.payLabel', { label: 'Dilnoza va Jasur', round: 2 }) })).toBeInTheDocument();
    const rounds = within(screen.getByRole('list', { name: U['gap.rounds'] })).getAllByRole('listitem');
    expect(rounds.map((li) => li.dataset.state)).toEqual(['paid', 'current', 'upcoming']);
    expect(rounds[2]).toHaveTextContent(fill('gap.roundRow', { round: 3, label: 'Dilnoza va Jasur' }));
    // Only two of three rounds could still move (round 1 is past, round 2 has a payment): no queue editing.
    expect(screen.queryByRole('button', { name: U['gap.queue.edit'] })).toBeNull();
  });

  it('Toʻladim: our payment of the current round — one request however many taps', async () => {
    const { user, mock } = await openGap();
    await user.click(within(payerRow(focus(), 100)).getByRole('button', { name: fill('gap.payLabel', { label: 'Dilnoza va Jasur', round: 2 }) }));
    const sheet = await screen.findByRole('dialog', { name: fill('gap.payTitle', { round: 2, from: 'Dilnoza va Jasur', to: 'Akamlar' }) });
    expect(sheet).toHaveTextContent(fill('gap.payHint', { to: 'Akamlar' }));
    // Not an expense: recording it in the household ledger (as a transfer) is asked, not assumed.
    expect(sheet).toHaveTextContent(U['gap.payNoLedger']);
    expect(within(sheet).getByRole('checkbox', { name: new RegExp(U['gap.record.pay']) })).not.toBeChecked();
    expect(screen.queryByRole('list', { name: U['gap.ledger.title'] })).toBeNull();
    const save = within(sheet).getByRole('button', { name: U['gap.paySubmit'] });
    await user.click(save);
    await user.click(save).catch(() => undefined);
    expect(await screen.findByText(fill('gap.payDone', { label: 'Dilnoza va Jasur', to: 'Akamlar' }))).toBeInTheDocument();
    const posts = mock.find('POST', /\/payments$/);
    expect(posts).toHaveLength(1);
    expect(posts[0]!.status).toBe(201);
    const body = posts[0]!.body as GapPaymentCreate;
    // The recipient shown (Akamlar) travels with it: a queue that moved meanwhile is refused.
    expect(body).toMatchObject({ round: 2, fromHouseholdId: 100, toHouseholdId: 9001 });
    expect(body.clientId).toMatch(/^[0-9a-f-]{36}$/);
    expect(body).not.toHaveProperty('record');
    await waitFor(() => expect(payerRow(focus(), 100)).toHaveTextContent(U['gap.status.pending']));
    expect(within(payerRow(focus(), 100)).queryByRole('button', { name: /toʻladim$/ })).toBeNull();
  });

  it('a payment to one of my households: confirmed through the pot`s confirm, with the version shown', async () => {
    // Ota-onam (my second household here) pays round 3 ahead; ours receives it and confirms.
    const { user, mock } = await openGap({ circle: 'two' });
    await user.click(screen.getByRole('button', { name: fill('gap.roundToggle', { round: 3 }) }));
    const round3 = screen.getAllByRole('list', { name: U['gap.payments'] }).at(-1)!;
    const parents = within(round3).getAllByRole('listitem').find((li) => li.textContent.includes('Ota-onam'))!;
    await user.click(within(parents).getByRole('button', { name: fill('gap.payLabel', { label: 'Ota-onam', round: 3 }) }));
    const sheet = await screen.findByRole('dialog');
    await user.click(within(sheet).getByRole('button', { name: U['gap.paySubmit'] }));
    await waitFor(() => expect(mock.find('POST', /\/payments$/)[0]?.status).toBe(201));
    const entryId = (mock.find('POST', /\/payments$/)[0]!.response as { id: number }).id;

    const pending = await waitFor(() => {
      const list = screen.getAllByRole('list', { name: U['gap.payments'] }).at(-1)!;
      const row = within(list).getAllByRole('listitem').find((li) => li.textContent.includes('Ota-onam'))!;
      expect(row.dataset.status).toBe('pending');
      return row;
    });
    // The pot received is not an income: "also record" is a transfer, not the pot's income.
    expect(within(pending).getByRole('checkbox', { name: new RegExp(U['gap.record.receive']) })).not.toBeChecked();
    expect(within(pending).queryByRole('checkbox', { name: new RegExp(U['entry.confirm.record']) })).toBeNull();
    await user.click(within(pending).getByRole('button', { name: /^Tasdiqlash/ }));
    await waitFor(() => expect(mock.find('POST', /\/confirm$/)[0]?.status).toBe(200));
    const confirm = mock.find('POST', /\/confirm$/)[0]!;
    expect(confirm.path).toMatch(new RegExp(`/pots/\\d+/entries/${entryId}/confirm$`));
    expect(confirm.body).toEqual({ accept: true, updatedAt: NOW.toISOString() });
    await waitFor(() => {
      const list = screen.getAllByRole('list', { name: U['gap.payments'] }).at(-1)!;
      expect(within(list).getAllByRole('listitem').find((li) => li.textContent.includes('Ota-onam'))!.dataset.status).toBe('confirmed');
    });
  });

  it('Toʻladim with "also record": a transfer into the household`s gap account, whose balance the gap shows', async () => {
    const { user, mock } = await openGap();
    const humo = (await accountsOf(mock, 100)).find((a) => a.name === 'Humo karta')!;
    await user.click(within(payerRow(focus(), 100)).getByRole('button', { name: fill('gap.payLabel', { label: 'Dilnoza va Jasur', round: 2 }) }));
    const sheet = await screen.findByRole('dialog');
    await user.click(within(sheet).getByRole('checkbox', { name: new RegExp(U['gap.record.pay']) }));
    const select = await within(sheet).findByRole('combobox', { name: uz['record.account'] });
    // The household's active accounts in soʻm; no gap account yet.
    expect(within(select).queryByRole('option', { name: new RegExp(GAP_ACCOUNT) })).toBeNull();
    await user.selectOptions(select, within(select).getByRole('option', { name: /^Humo karta/ }));
    await user.click(within(sheet).getByRole('button', { name: U['gap.paySubmit'] }));
    await screen.findByText(fill('gap.payDone', { label: 'Dilnoza va Jasur', to: 'Akamlar' }));
    const post = mock.find('POST', /\/payments$/)[0]!;
    expect(post.status).toBe(201);
    expect((post.body as GapPaymentCreate).record).toEqual({ accountId: humo.id });

    // Humo → «Gap: Opa-singillar gapi», a transfer: neither an expense nor an income.
    const gapAccount = (await accountsOf(mock, 100)).find((a) => a.name === GAP_ACCOUNT)!;
    expect(gapAccount).toMatchObject({ type: 'other', currency: 'UZS', ownerMemberId: null, balanceMinor: 100_000_000 });
    const txs = (await get<{ items: Transaction[] }>(mock, `/api/v1/households/100/transactions?accountId=${gapAccount.id}`)).items;
    expect(txs).toHaveLength(1);
    expect(txs[0]).toMatchObject({ type: 'transfer', accountId: humo.id, toAccountId: gapAccount.id, amountMinor: 100_000_000, note: 'Opa-singillar gapi' });

    // The gap shows it as the household's position; the line opens the account.
    const ledger = await ledgerList();
    const line = within(ledger).getByRole('link');
    expect(line.textContent).toMatch(/«Gap: Opa-singillar gapi» hisobi: 1.000.000.soʻm/);
    expect(line.getAttribute('href')).toBe(`/accounts/${gapAccount.id}`);
  });

  it('confirming with "also record": out of the gap account into the account picked; each household its own line', async () => {
    // Ota-onam (my second household) pays round 3 ahead and records it; we confirm and record it.
    const { user, mock } = await openGap({ circle: 'two' });
    const parentsId = (await get<{ items: Circle[] }>(mock, '/api/v1/circles')).items[0]!.households.find((h) => h.label === 'Ota-onam')!.householdId;
    await user.click(screen.getByRole('button', { name: fill('gap.roundToggle', { round: 3 }) }));
    const round3 = () => screen.getAllByRole('list', { name: U['gap.payments'] }).at(-1)!;
    const parentsRow = () => within(round3()).getAllByRole('listitem').find((li) => li.textContent.includes('Ota-onam'))!;
    await user.click(within(parentsRow()).getByRole('button', { name: fill('gap.payLabel', { label: 'Ota-onam', round: 3 }) }));
    const sheet = await screen.findByRole('dialog');
    await user.click(within(sheet).getByRole('checkbox', { name: new RegExp(U['gap.record.pay']) }));
    // The account list is Ota-onam's, not ours.
    const select = await within(sheet).findByRole('combobox', { name: uz['record.account'] });
    const parentsCash = (await accountsOf(mock, parentsId)).find((a) => a.name === 'Naqd pul')!;
    expect(within(select).getAllByRole('option').map((o) => (o as HTMLOptionElement).value)).toEqual(['', String(parentsCash.id)]);
    await user.click(within(sheet).getByRole('button', { name: U['gap.paySubmit'] }));
    await waitFor(() => expect(mock.find('POST', /\/payments$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/payments$/)[0]!.body).toMatchObject({ fromHouseholdId: parentsId, record: { accountId: parentsCash.id } });

    const pending = await waitFor(() => {
      expect(parentsRow().dataset.status).toBe('pending');
      return parentsRow();
    });
    await user.click(within(pending).getByRole('checkbox', { name: new RegExp(U['gap.record.receive']) }));
    const into = await within(pending).findByRole('combobox', { name: uz['record.accountIn'] });
    const humo = (await accountsOf(mock, 100)).find((a) => a.name === 'Humo karta')!;
    await user.selectOptions(into, String(humo.id));
    await user.click(within(pending).getByRole('button', { name: /^Tasdiqlash/ }));
    await waitFor(() => expect(mock.find('POST', /\/confirm$/)[0]?.status).toBe(200));
    expect(mock.find('POST', /\/confirm$/)[0]!.body).toEqual({ accept: true, updatedAt: NOW.toISOString(), gapRecord: { accountId: humo.id } });

    // Ota-onam gave 1 000 000, we received it: +1 000 000 and −1 000 000, each household its line.
    const ours = (await accountsOf(mock, 100)).find((a) => a.name === GAP_ACCOUNT)!;
    expect(ours.balanceMinor).toBe(-100_000_000);
    await waitFor(async () => expect(within(await ledgerList()).getAllByRole('listitem')).toHaveLength(2));
    const lines = within(await ledgerList()).getAllByRole('listitem');
    expect(lines.map((li) => li.textContent)).toEqual([
      expect.stringMatching(/^Dilnoza va Jasur: «Gap: Opa-singillar gapi» hisobi — −1.000.000.soʻm/),
      expect.stringMatching(/^Ota-onam: «Gap: Opa-singillar gapi» hisobi — 1.000.000.soʻm/),
    ]);
    // The household on screen opens its own account; the other one's is a plain line.
    expect(within(lines[0]!).getByRole('link').getAttribute('href')).toBe(`/accounts/${ours.id}`);
    expect(within(lines[1]!).queryByRole('link')).toBeNull();
  });

  it('a recording refused: the gap account itself picked, or archived', async () => {
    let answer: { code: string; details: { fields: Record<string, string> } } = { code: 'validation_failed', details: { fields: { 'record.accountId': 'gap_account' } } };
    const wrap = override('POST', /\/gaps\/\d+\/payments$/, () => jsonResponse(422, { error: { message: 'x', ...answer } }));
    const { user } = await openGap({}, wrap);
    await user.click(within(payerRow(focus(), 100)).getByRole('button', { name: fill('gap.payLabel', { label: 'Dilnoza va Jasur', round: 2 }) }));
    const sheet = await screen.findByRole('dialog');
    await user.click(within(sheet).getByRole('checkbox', { name: new RegExp(U['gap.record.pay']) }));
    await within(sheet).findByRole('combobox', { name: uz['record.account'] });
    await user.click(within(sheet).getByRole('button', { name: U['gap.paySubmit'] }));
    expect(await within(sheet).findByRole('alert')).toHaveTextContent(U['gap.err.gapAccount']);
    answer = { code: 'archived', details: { fields: { record: 'archived' } } };
    await user.click(within(sheet).getByRole('button', { name: U['gap.paySubmit'] }));
    await waitFor(() => expect(within(sheet).getByRole('alert')).toHaveTextContent(U['gap.err.ledgerArchived']));
  });

  it('a gap`s pot link (Home, the bot) opens the gap screen', async () => {
    await open(async (mock) => {
      const { circleId, gapId } = await seeded(mock);
      return `/circles/${circleId}/pots/${gapId}`;
    });
    expect(await screen.findByRole('heading', { level: 1, name: 'Opa-singillar gapi' })).toBeInTheDocument();
    expect(screen.getByRole('region', { name: U['gap.summary'] })).toBeInTheDocument();
  });

  it('a gap half paid cannot be closed: it says when it can', async () => {
    await openGap();
    expect(screen.getByText(U['gap.closeLater'])).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: U['gap.close'] })).toBeNull();
    expect(screen.queryByRole('button', { name: U['gap.cancel'] })).toBeNull();
  });

  it('a gap nobody paid yet is cancelled (asked first); a closed gap offers no payments and can be reopened', async () => {
    const { user, mock } = await open(async (mock) => {
      const { circleId } = await seeded(mock);
      const created = await mock.fetch(
        new Request(`http://app.test/api/v1/circles/${circleId}/gaps`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ title: 'Bekor gap', householdId: 100, contributionMinor: 10_000, startsOn: '2026-12-05', queue: [100, 9001] }),
        }),
      );
      const { id } = (await created.json()) as { id: number };
      return `/circles/${circleId}/gaps/${id}`;
    });
    await screen.findByRole('heading', { level: 1, name: 'Bekor gap' });
    await user.click(screen.getByRole('button', { name: U['gap.cancel'] }));
    const dialog = await screen.findByRole('alertdialog', { name: U['gap.close.title'] });
    expect(dialog).toHaveTextContent(U['gap.close.unfinished']);
    await user.click(within(dialog).getByRole('button', { name: U['gap.cancel'] }));
    await screen.findByText(U['gap.closedBanner']);
    expect(mock.find('PATCH', /\/gaps\/\d+$/)[0]!.body).toEqual({ closed: true });
    expect(screen.queryByRole('button', { name: /toʻladim$/ })).toBeNull();
    await user.click(screen.getByRole('button', { name: U['gap.reopen'] }));
    expect(await screen.findByRole('button', { name: U['gap.cancel'] })).toBeInTheDocument();
    expect(mock.find('PATCH', /\/gaps\/\d+$/)[1]!.body).toEqual({ closed: false });
  });

  it('a queue that moved since the round was shown: nothing is recorded, the user is told', async () => {
    const wrap = override('POST', /\/gaps\/\d+\/payments$/, () =>
      jsonResponse(409, { error: { code: 'conflict', message: 'x', details: { reason: 'recipient_changed' } } }),
    );
    const { user } = await openGap({}, wrap);
    await user.click(within(payerRow(focus(), 100)).getByRole('button', { name: fill('gap.payLabel', { label: 'Dilnoza va Jasur', round: 2 }) }));
    const sheet = await screen.findByRole('dialog');
    await user.click(within(sheet).getByRole('button', { name: U['gap.paySubmit'] }));
    expect(await within(sheet).findByRole('alert')).toHaveTextContent(U['gap.err.recipientChanged']);
  });

  it('Home: a gap payment to my household offers the transfer, never the gap account itself, and opens the gap', async () => {
    const post = (mock: Mock, path: string, body: unknown) =>
      mock.fetch(new Request(`http://app.test${path}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }));
    let ids = { circleId: 0, gapId: 0, entryId: 0, humo: 0, cash: 0 };
    const { user, mock } = await open(
      async (mock) => {
        const { circleId, gapId } = await seeded(mock);
        const gap = await get<GapDetail>(mock, `/api/v1/circles/${circleId}/gaps/${gapId}`);
        const accounts = await accountsOf(mock, 100);
        const humo = accounts.find((a) => a.name === 'Humo karta')!.id;
        const cash = accounts.find((a) => a.name === 'Naqd pul')!.id;
        // We pay round 2 and record it (our gap account opens) …
        const ours = await post(mock, `/api/v1/circles/${circleId}/gaps/${gapId}/payments`, { round: 2, fromHouseholdId: 100, toHouseholdId: gap.rounds[1]!.recipientHouseholdId, record: { accountId: humo } });
        expect(ours.status).toBe(201);
        // … and Ota-onam (my second household here) pays round 3 ahead, to us.
        const round3 = gap.rounds[2]!;
        const parents = round3.payments.find((p) => p.canPay)!.householdId;
        const paid = await post(mock, `/api/v1/circles/${circleId}/gaps/${gapId}/payments`, { round: 3, fromHouseholdId: parents, toHouseholdId: round3.recipientHouseholdId });
        expect(paid.status).toBe(201);
        ids = { circleId, gapId, entryId: ((await paid.json()) as { id: number }).id, humo, cash };
        return '/';
      },
      { circle: 'two' },
    );
    const list = await screen.findByRole('list', { name: U['home.circle.pendingTitle'] });
    const item = within(list)
      .getAllByRole('listitem')
      .find((li) => li.textContent.includes('Opa-singillar gapi'))!;
    // A transfer through the gap account, not the pot's "also record as income".
    expect(within(item).queryByRole('checkbox', { name: new RegExp(U['entry.confirm.record']) })).toBeNull();
    await user.click(within(item).getByRole('checkbox', { name: new RegExp(U['gap.record.receive']) }));
    const into = await within(item).findByRole('combobox', { name: uz['record.accountIn'] });
    const options = within(into).getAllByRole('option').map((o) => o.textContent);
    expect(options.some((o) => o.startsWith('Humo karta'))).toBe(true);
    expect(options.some((o) => o.startsWith(GAP_ACCOUNT))).toBe(false);
    await user.selectOptions(into, String(ids.cash));
    await user.click(within(item).getByRole('button', { name: /^Tasdiqlash/ }));
    await waitFor(() => expect(mock.find('POST', /\/confirm$/)[0]?.status).toBe(200));
    const confirm = mock.find('POST', /\/confirm$/)[0]!;
    expect(confirm.path).toBe(`/api/v1/circles/${ids.circleId}/pots/${ids.gapId}/entries/${ids.entryId}/confirm`);
    expect(confirm.body).toMatchObject({ accept: true, gapRecord: { accountId: ids.cash } });
    // Paid 1 000 000, received 1 000 000: the gap account is back to zero.
    expect((await accountsOf(mock, 100)).find((a) => a.name === GAP_ACCOUNT)!.balanceMinor).toBe(0);
  });

  it('Home: a gap payment links to the gap screen', async () => {
    const { user } = await open(
      async (mock) => {
        // Ota-onam (my second household here) pays round 3 ahead, to us.
        const { circleId, gapId } = await seeded(mock);
        const gap = await get<GapDetail>(mock, `/api/v1/circles/${circleId}/gaps/${gapId}`);
        const round3 = gap.rounds[2]!;
        const parents = round3.payments.find((p) => p.canPay)!.householdId;
        const paid = await mock.fetch(
          new Request(`http://app.test/api/v1/circles/${circleId}/gaps/${gapId}/payments`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ round: 3, fromHouseholdId: parents, toHouseholdId: round3.recipientHouseholdId }),
          }),
        );
        expect(paid.status).toBe(201);
        return '/';
      },
      { circle: 'two' },
    );
    const list = await screen.findByRole('list', { name: U['home.circle.pendingTitle'] });
    const item = within(list)
      .getAllByRole('listitem')
      .find((li) => li.textContent.includes('Opa-singillar gapi'))!;
    expect(within(item).getByRole('link').getAttribute('href')).toMatch(/\/circles\/\d+\/gaps\/\d+$/);
    await user.click(within(item).getByRole('link'));
    expect(await screen.findByRole('heading', { level: 1, name: 'Opa-singillar gapi' })).toBeInTheDocument();
  });
});

describe('gap form and queue', () => {
  async function openForm() {
    const r = await open(async (mock) => `/circles/${(await seeded(mock)).circleId}/gaps/new`);
    const form = await screen.findByRole('form', { name: U['gap.newTitle'] });
    return { ...r, form };
  }

  it('creating a gap: checks first, then the order chosen; the new gap opens', async () => {
    const { user, mock, form } = await openForm();
    await user.click(within(form).getByRole('button', { name: U['gap.create'] }));
    expect(within(form).getByText(U['gap.err.title'])).toBeInTheDocument();
    expect(within(form).getByText(U['gap.err.contribution'])).toBeInTheDocument();
    expect(mock.find('POST', /\/gaps$/)).toHaveLength(0);

    await user.type(within(form).getByLabelText(U['gap.field.title']), 'Qoʻshnilar gapi');
    await user.type(within(form).getByLabelText(U['gap.field.contribution']), '500000');
    // A monthly gap on the 30th cannot happen every month.
    const date = within(form).getByLabelText(U['gap.field.startsOn']);
    fireEvent.change(date, { target: { value: '2026-11-30' } });
    await user.click(within(form).getByRole('button', { name: U['gap.create'] }));
    expect(within(form).getByText(U['gap.err.day'])).toBeInTheDocument();
    expect(mock.find('POST', /\/gaps$/)).toHaveLength(0);
    fireEvent.change(date, { target: { value: '2026-11-20' } });

    // The queue: everyone in circle order; Ota-onam moves up one place.
    const queue = within(form).getByRole('list', { name: U['gap.field.queue'] });
    expect(within(queue).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['1.Dilnoza va Jasur', '2.Akamlar', '3.Ota-onam']);
    expect(within(queue).getByRole('button', { name: fill('gap.queue.up', { label: 'Dilnoza va Jasur' }) })).toBeDisabled();
    await user.click(within(queue).getByRole('button', { name: fill('gap.queue.up', { label: 'Ota-onam' }) }));
    expect(within(queue).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['1.Dilnoza va Jasur', '2.Ota-onam', '3.Akamlar']);

    await user.dblClick(within(form).getByRole('button', { name: U['gap.create'] }));
    await screen.findByRole('heading', { level: 1, name: 'Qoʻshnilar gapi' });
    const posts = mock.find('POST', /\/gaps$/);
    expect(posts).toHaveLength(1);
    expect(posts[0]!.body as GapCreate).toEqual({
      title: 'Qoʻshnilar gapi',
      householdId: 100,
      currency: 'UZS',
      contributionMinor: 50_000_000,
      period: 'monthly',
      startsOn: '2026-11-20',
      remindDaysBefore: 3,
      queue: [100, 9002, 9001],
    });
    expect(screen.getByRole('region', { name: U['gap.summary'] }).textContent).toMatch(/Har navbatda oluvchiga: 1.000.000.soʻm/);
  });

  it('two households alone are the least: one is not enough', async () => {
    const { user, mock, form } = await openForm();
    await user.type(within(form).getByLabelText(U['gap.field.title']), 'Ikki kishilik');
    await user.type(within(form).getByLabelText(U['gap.field.contribution']), '100000');
    await user.click(within(form).getByRole('checkbox', { name: 'Akamlar' }));
    await user.click(within(form).getByRole('checkbox', { name: 'Ota-onam' }));
    await user.click(within(form).getByRole('button', { name: U['gap.create'] }));
    expect(within(form).getByText(U['gap.err.queue'])).toBeInTheDocument();
    expect(mock.find('POST', /\/gaps$/)).toHaveLength(0);
  });

  it('queue editing moves only the rounds still to come; a round locked meanwhile is explained', async () => {
    // A new gap starting today: round 1 is due today (locked), rounds 2 and 3 can still move.
    let refuse = false;
    const wrap = override('PATCH', /\/gaps\/\d+$/, () => jsonResponse(422, { error: { code: 'validation_failed', message: 'x', details: { fields: { queue: 'locked' } } } }));
    const { user, mock, form } = await (async () => {
      const user = userEvent.setup();
      const mock = recordingMock();
      const { circleId } = await seeded(mock);
      renderWithApp(<App />, (request) => (refuse ? wrap(mock.fetch)(request) : mock.fetch(request)), undefined, `/circles/${circleId}/gaps/new`);
      return { user, mock, form: await screen.findByRole('form', { name: U['gap.newTitle'] }) };
    })();
    await user.type(within(form).getByLabelText(U['gap.field.title']), 'Navbat sinovi');
    await user.type(within(form).getByLabelText(U['gap.field.contribution']), '100000');
    await user.click(within(form).getByRole('button', { name: U['gap.create'] }));
    await screen.findByRole('heading', { level: 1, name: 'Navbat sinovi' });

    await user.click(screen.getByRole('button', { name: U['gap.queue.edit'] }));
    const sheet = await screen.findByRole('dialog', { name: U['gap.queue.edit'] });
    const rows = within(sheet).getAllByRole('listitem');
    expect(rows.map((li) => li.dataset.locked)).toEqual(['true', 'false', 'false']);
    expect(within(rows[0]!).queryByRole('button')).toBeNull();
    expect(rows[0]).toHaveTextContent(U['gap.queue.locked']);
    // Akamlar cannot move ahead of the locked first round.
    expect(within(sheet).getByRole('button', { name: fill('gap.queue.up', { label: 'Akamlar' }) })).toBeDisabled();
    await user.click(within(sheet).getByRole('button', { name: fill('gap.queue.down', { label: 'Akamlar' }) }));
    const moved = within(sheet).getAllByRole('listitem');
    expect(moved[1]).toHaveTextContent('Ota-onam');
    expect(moved[2]).toHaveTextContent('Akamlar');

    // The server refuses (a round locked meanwhile): said so; the order is kept to try again.
    refuse = true;
    await user.click(within(sheet).getByRole('button', { name: uz['common.save'] }));
    expect(await within(sheet).findByRole('alert')).toHaveTextContent(U['gap.err.queueLocked']);
    refuse = false;
    await user.click(within(sheet).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    const patches = mock.find('PATCH', /\/gaps\/\d+$/);
    expect(patches.at(-1)).toMatchObject({ body: { queue: [100, 9002, 9001] }, status: 200 });
    const rounds = within(screen.getByRole('list', { name: U['gap.rounds'] })).getAllByRole('listitem');
    expect(rounds[1]).toHaveTextContent(fill('gap.roundRow', { round: 2, label: 'Ota-onam' }));
  });
});
