/** Phase 2 in the transaction screens: confirmation, purposes and loans between members, fees, new types. */
import { describe, expect, it } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import { uz } from '../../i18n/uz';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';

const fill = (key: string, params: Record<string, string>) => Object.entries(params).reduce((s, [k, v]) => s.replace(`{${k}}`, v), key);
const NBSP = String.fromCharCode(0xa0);
/** Accessible names keep the no-break spaces of money; compare with plain spaces. */
const byName = (text: string) => (name: string) => name.split(NBSP).join(' ').includes(text);
const confirmSection = () => screen.getByRole('list', { name: uz['confirm.title'] });

describe('confirmation', () => {
  it('Home lists what waits for me, says the balance already counts it, and accepts', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/');
    const list = await screen.findByRole('list', { name: uz['confirm.title'] });
    expect(screen.getByText(uz['confirm.hint'])).toBeInTheDocument();
    expect(within(list).getByText(new RegExp(fill(uz['confirm.by'], { name: 'Jasur' })))).toBeInTheDocument();
    expect(mock.find('GET', /\/transactions$/).some((r) => r.query.get('awaitingMe') === 'true')).toBe(true);

    await user.click(within(list).getByRole('button', { name: byName(`${uz['confirm.accept']}: ${uz['tx.type.transfer']}, 300 000 soʻm`) }));
    await waitFor(() => expect(mock.find('POST', /\/confirm$/)).toHaveLength(1));
    expect(mock.find('POST', /\/confirm$/)[0]).toMatchObject({ body: { accept: true }, status: 200, response: { confirmStatus: 'confirmed' } });
    await waitFor(() => expect(screen.queryByRole('list', { name: uz['confirm.title'] })).not.toBeInTheDocument());
  });

  it('rejecting asks first and explains that nothing is deleted', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/');
    await screen.findByRole('list', { name: uz['confirm.title'] });
    await user.click(within(confirmSection()).getByRole('button', { name: byName(`${uz['confirm.reject']}:`) }));
    const dialog = await screen.findByRole('alertdialog', { name: uz['confirm.rejectTitle'] });
    expect(within(dialog).getByText(fill(uz['confirm.rejectBody'], { name: 'Jasur' }))).toBeInTheDocument();
    expect(mock.find('POST', /\/confirm$/)).toHaveLength(0);
    await user.click(within(dialog).getByRole('button', { name: uz['confirm.reject'] }));
    await waitFor(() => expect(mock.find('POST', /\/confirm$/)[0]).toMatchObject({ body: { accept: false }, status: 200 }));
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument());
  });

  it('409 (already decided) is explained', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const decided: FetchLike = async (req) =>
      req.method === 'POST' && new URL(req.url).pathname.endsWith('/confirm') ? jsonResponse(409, { error: { code: 'conflict', message: 'x' } }) : mock.fetch(req);
    renderWithApp(<App />, decided, undefined, '/');
    await screen.findByRole('list', { name: uz['confirm.title'] });
    const awaiting = () => mock.find('GET', /\/transactions$/).filter((r) => r.query.get('awaitingMe') === 'true').length;
    const before = awaiting();
    await user.click(within(confirmSection()).getByRole('button', { name: byName(`${uz['confirm.accept']}:`) }));
    expect(await screen.findByText(uz['confirm.err.decided'])).toBeInTheDocument();
    // The section is refetched at once, not left with stale buttons until some later refresh.
    await waitFor(() => expect(awaiting()).toBeGreaterThan(before));
  });

  it('409 on its own page: refetched, the buttons go, and it says it was already decided', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    let decidedMeanwhile = false;
    const decided: FetchLike = async (req) => {
      if (req.method === 'POST' && new URL(req.url).pathname.endsWith('/confirm')) {
        // Decided in the bot meanwhile: the server state changes, this screen does not know yet.
        decidedMeanwhile = true;
        await mock.fetch(new Request(req.url, { method: 'POST', body: JSON.stringify({ accept: false }), headers: req.headers }));
        return jsonResponse(409, { error: { code: 'conflict', message: 'x' } });
      }
      return mock.fetch(req);
    };
    renderWithApp(<App />, decided, undefined, '/history?type=transfer');
    await user.click((await screen.findByText(uz['tx.badge.pending'])).closest('a')!);
    await user.click(await screen.findByRole('button', { name: byName(`${uz['confirm.accept']}:`) }));
    expect(decidedMeanwhile).toBe(true);
    expect(await screen.findByText(uz['confirm.err.decided'])).toBeInTheDocument();
    expect(await screen.findByText(fill(uz['confirm.rejectedByYou'], { name: 'Jasur' }))).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: byName(`${uz['confirm.accept']}:`) })).not.toBeInTheDocument();
  });

  it('history marks pending and rejected; my rejected transfer says so and can be fixed or deleted', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/history?type=transfer');
    const pending = (await screen.findByText(uz['tx.badge.pending'])).closest('a')!;
    expect(within(pending).getByText(/qarzga/)).toBeInTheDocument();
    const rejected = screen.getByText(uz['tx.badge.rejected']).closest('a')!;
    expect(within(rejected).getByText(new RegExp(uz['purpose.household']))).toBeInTheDocument();

    await user.click(rejected);
    expect(await screen.findByText(fill(uz['confirm.rejectedInfo'], { name: 'Jasur' }))).toBeInTheDocument();
    expect(screen.getByRole('button', { name: uz['tx.delete'] })).toBeInTheDocument();
    // Fixing the amount sends it back for confirmation.
    const amount = screen.getByLabelText(uz['tx.amount']);
    await user.clear(amount);
    await user.type(amount, '200000');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/transactions\/\d+$/)).toHaveLength(1));
    expect(mock.find('PATCH', /\/transactions\/\d+$/)[0]).toMatchObject({ body: { amountMinor: 20_000_000 }, response: { confirmStatus: 'pending' } });
  });

  it('the transaction waiting for me can be confirmed from its own page too', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/history?type=transfer');
    await user.click((await screen.findByText(uz['tx.badge.pending'])).closest('a')!);
    expect(await screen.findByText(uz['confirm.awaitingYou'])).toBeInTheDocument();
    expect(screen.getByText(uz['tx.internalLoanInfo'])).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: byName(`${uz['confirm.accept']}:`) }));
    // I confirmed it myself: "Siz", not my own name.
    expect(await screen.findByText(uz['confirm.confirmedByYou'])).toBeInTheDocument();
    expect(screen.queryByText(fill(uz['confirm.confirmedInfo'], { name: 'Dilnoza' }))).not.toBeInTheDocument();
  });
});

describe('transfers between members', () => {
  async function openTransfer(mock: ReturnType<typeof recordingMock>) {
    const user = userEvent.setup();
    renderWithApp(<App />, mock.fetch, undefined, '/tx/new?type=transfer');
    const amount = await screen.findByLabelText(uz['tx.amount']);
    const pick = async (group: string, name: RegExp) => user.click(within(screen.getByRole('radiogroup', { name: group })).getByRole('radio', { name }));
    return { user, amount, pick };
  }

  it('asks what the money is only when the accounts belong to two members; a loan sends internalDebt', async () => {
    const mock = recordingMock();
    const { user, amount, pick } = await openTransfer(mock);
    await pick(uz['tx.fromAccount'], /^Humo karta/);
    await pick(uz['tx.toAccount'], /^Roʻzgʻor uchun/);
    expect(screen.queryByRole('radiogroup', { name: uz['tx.purpose.label'] })).not.toBeInTheDocument();

    await pick(uz['tx.toAccount'], /^Uzcard/);
    const purpose = screen.getByRole('radiogroup', { name: uz['tx.purpose.label'] });
    expect(within(purpose).getAllByRole('radio').map((r) => r.textContent)).toEqual(
      ['purpose.household', 'purpose.allowance', 'purpose.gift', 'purpose.other', 'purpose.lend', 'purpose.repay'].map((k) => uz[k as keyof typeof uz]),
    );
    await user.click(within(purpose).getByRole('radio', { name: uz['purpose.lend'] }));
    expect(screen.getByText('Jasur bu pulni Dilnozaga qaytarishi kerak boʻladi.')).toBeInTheDocument();
    await user.type(amount, '400000');
    await user.type(screen.getByLabelText(uz['tx.fee']), '4000');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));

    await waitFor(() => expect(mock.find('POST', /\/transactions$/)).toHaveLength(1));
    const post = mock.find('POST', /\/transactions$/)[0]!;
    expect(post.body).toMatchObject({ type: 'transfer', amountMinor: 40_000_000, internalDebt: 'lend', feeMinor: 400_000 });
    expect(post.body).not.toHaveProperty('purpose');
    // Jasur is a real member on the other side: he is asked to confirm.
    expect(post.response).toMatchObject({ confirmStatus: 'pending' });
  });

  it('a plain purpose is sent as purpose; switching to a same-owner account drops it', async () => {
    const mock = recordingMock();
    const { user, amount, pick } = await openTransfer(mock);
    await pick(uz['tx.fromAccount'], /^Humo karta/);
    await pick(uz['tx.toAccount'], /^Uzcard/);
    await user.click(screen.getByRole('radio', { name: uz['purpose.allowance'] }));
    expect(screen.getByText(uz['tx.purpose.hint.allowance'])).toBeInTheDocument();
    await pick(uz['tx.toAccount'], /^Roʻzgʻor uchun/);
    await user.type(amount, '1000');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)).toHaveLength(1));
    expect(mock.find('POST', /\/transactions$/)[0]!.body).not.toHaveProperty('purpose');
  });

  it('"bu qarz" on an expense paid for another member', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/tx/new?type=expense');
    const amount = await screen.findByLabelText(uz['tx.amount']);
    await user.click(within(screen.getByRole('radiogroup', { name: uz['tx.account'] })).getByRole('radio', { name: /^Humo karta/ }));
    expect(screen.queryByRole('checkbox', { name: /Bu qarz/ })).not.toBeInTheDocument(); // my own expense
    await user.click(within(screen.getByRole('radiogroup', { name: uz['tx.member'] })).getByRole('radio', { name: 'Onam' }));
    const loan = screen.getByRole('checkbox', { name: /Bu qarz: Onam Dilnozaga qaytaradi/ });
    await user.click(loan);
    await user.type(amount, '45000');
    await user.click(screen.getByRole('radio', { name: 'Salomatlik' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)).toHaveLength(1));
    expect(mock.find('POST', /\/transactions$/)[0]!.body).toMatchObject({ type: 'expense', internalDebt: 'lend', amountMinor: 4_500_000 });
  });
});

describe('history: phase 2 types', () => {
  it('labels debt movements by direction with the right sign, and debt_charge under its category', async () => {
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/history?type=debt_in');
    const rows = (await screen.findAllByText(uz['debtTx.lentIn'])).map((el) => el.closest('a')!);
    const repaid = rows.find((a) => a.textContent?.includes('Aziz aka'))!;
    expect(within(repaid).getByText('+500 000 soʻm')).toBeInTheDocument();
    const loan = screen.getByText(uz['debtTx.borrowedIn']).closest('a')!;
    expect(within(loan).getByText('+15 000 000 soʻm')).toBeInTheDocument();
  });

  it('debt_out and debt_charge rows', async () => {
    const mock = recordingMock();
    const { unmount } = renderWithApp(<App />, mock.fetch, undefined, '/history?type=debt_out');
    const lent = (await screen.findAllByText(uz['debtTx.lentOut']))[0]!.closest('a')!;
    expect(within(lent).getByText(/^−/)).toBeInTheDocument();
    expect(screen.getAllByText(uz['debtTx.borrowedOut']).length).toBeGreaterThan(0);
    unmount();

    renderWithApp(<App />, recordingMock().fetch, undefined, '/history?type=debt_charge');
    const purchase = (await screen.findByText(`${uz['debtTx.purchase']} · Oziq-ovqat`)).closest('a')!;
    expect(within(purchase).getByText(/Baraka doʻkoni/)).toBeInTheDocument();
    expect(within(purchase).getByText('−350 000 soʻm')).toBeInTheDocument();
  });

  it('shows the fee with its transfer, and the fee row points back to the transfer', async () => {
    const user = userEvent.setup();
    renderWithApp(<App />, recordingMock().fetch, undefined, '/history');
    const transfer = (await screen.findByText(fill(uz['tx.feeOf'], { amount: '−5 000 soʻm' }))).closest('a')!;
    expect(within(transfer).getByText(uz['tx.type.transfer'])).toBeInTheDocument();
    const feeRow = screen.getByText(uz['tx.badge.fee']).closest('a')!;
    await user.click(feeRow);
    expect(await screen.findByText(uz['tx.feeExpenseInfo'])).toBeInTheDocument();
    expect(screen.getByRole('link', { name: new RegExp(uz['tx.openTransfer']) }).getAttribute('href')).toBe(transfer.getAttribute('href'));
  });

  it('a debt movement opens for editing with a link to its debt', async () => {
    const user = userEvent.setup();
    renderWithApp(<App />, recordingMock().fetch, undefined, '/history?type=debt_charge');
    await user.click((await screen.findByText(`${uz['debtTx.purchase']} · Oziq-ovqat`)).closest('a')!);
    expect(await screen.findByRole('heading', { name: uz['tx.edit.debt'] })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: new RegExp(fill(uz['tx.debtLink'], { name: 'Baraka doʻkoni' })) })).toBeInTheDocument();
    expect(screen.queryByRole('radiogroup', { name: uz['tx.account'] })).not.toBeInTheDocument();
    expect(screen.getByRole('radio', { name: 'Oziq-ovqat' })).toHaveAttribute('aria-checked', 'true');
  });
});
