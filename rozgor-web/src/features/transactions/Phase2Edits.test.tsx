/** Phase 2, second pass: rejected transactions on Home, a transfer's fee, editing what a transfer means. */
import { describe, expect, it } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import { uz } from '../../i18n/uz';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';

const fill = (key: string, params: Record<string, string>) => Object.entries(params).reduce((s, [k, v]) => s.replace(`{${k}}`, v), key);

type Tx = { id: number; type: string; relatedId: number | null; occurredAt: string };

async function householdId(fetch: FetchLike): Promise<number> {
  const me = (await (await fetch(new Request('http://app.test/api/v1/me'))).json()) as { households: { id: number }[] };
  return me.households[0]!.id;
}

/** The seeded card-to-card transfer with a fee. */
async function seededFee(fetch: FetchLike) {
  const hid = await householdId(fetch);
  const res = await fetch(new Request(`http://app.test/api/v1/households/${hid}/transactions?type=expense&limit=100`));
  const fee = ((await res.json()) as { items: Tx[] }).items.find((x) => x.relatedId !== null)!;
  return { hid, fee, transferId: fee.relatedId! };
}

describe('rejected transactions on Home', () => {
  it('lists my transactions the recipient rejected; each opens its page to be fixed or deleted', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/');
    const section = (await screen.findByRole('heading', { name: uz['rejected.title'] })).closest('section')!;
    expect(within(section).getByText(uz['rejected.hint'])).toBeInTheDocument();
    expect(mock.find('GET', /\/transactions$/).some((r) => r.query.get('rejectedMine') === 'true')).toBe(true);
    const links = within(section).getAllByRole('link');
    expect(links).toHaveLength(1);
    expect(within(links[0]!).getByText(uz['tx.badge.rejected'])).toBeInTheDocument();
    expect(within(links[0]!).getByText(new RegExp(uz['purpose.household']))).toBeInTheDocument();
    await user.click(links[0]!);
    expect(await screen.findByText(fill(uz['confirm.rejectedInfo'], { name: 'Jasur' }))).toBeInTheDocument();
    expect(screen.getByRole('button', { name: uz['tx.delete'] })).toBeInTheDocument();
  });

  it('is absent when nothing of mine was rejected', async () => {
    const mock = recordingMock();
    const noneRejected: FetchLike = async (req) =>
      new URL(req.url).searchParams.get('rejectedMine') === 'true' ? jsonResponse(200, { items: [], nextCursor: null }) : mock.fetch(req);
    renderWithApp(<App />, noneRejected, undefined, '/');
    await screen.findByRole('list', { name: uz['confirm.title'] });
    expect(screen.queryByRole('heading', { name: uz['rejected.title'] })).not.toBeInTheDocument();
  });
});

describe('a transfer’s fee', () => {
  it('is loaded by relatedId and shown on the transfer’s own page (no history loaded)', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const { fee, transferId } = await seededFee(mock.fetch);
    const before = mock.requests.length;
    renderWithApp(<App />, mock.fetch, undefined, `/tx/${transferId}`);
    const link = (await screen.findByText(fill(uz['tx.feeInfo'], { amount: '5 000 soʻm' }))).closest('a')!;
    expect(link.getAttribute('href')).toBe(`/tx/${fee.id}`);
    const lists = mock.requests.slice(before).filter((r) => r.method === 'GET' && r.path.endsWith('/transactions'));
    expect(lists.map((r) => r.query.toString())).toEqual([`relatedId=${transferId}&limit=10`]);
    // Deleting the transfer says the fee goes too.
    await user.click(screen.getByRole('button', { name: uz['tx.delete'] }));
    const dialog = await screen.findByRole('alertdialog', { name: uz['tx.deleteConfirmTitle'] });
    expect(within(dialog).getByText(`${uz['tx.deleteConfirmBody']} ${fill(uz['tx.deleteWithFee'], { amount: '5 000 soʻm' })}`)).toBeInTheDocument();
  });

  it('history pairs it with the transfer when the two fall on different pages', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const { hid, fee } = await seededFee(mock.fetch);
    // Where the fee sits in the unfiltered history: make the first page end exactly with it.
    const all: Tx[] = [];
    let cursor: string | null = null;
    do {
      const url: string = `http://app.test/api/v1/households/${hid}/transactions?limit=100${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`;
      const page = (await (await mock.fetch(new Request(url))).json()) as { items: Tx[]; nextCursor: string | null };
      all.push(...page.items);
      cursor = page.nextCursor;
    } while (cursor);
    const index = all.findIndex((x) => x.id === fee.id);
    expect(all[index + 1]!.id).toBe(fee.relatedId); // the transfer comes right after its fee
    const paged: FetchLike = async (req) => {
      const url = new URL(req.url);
      if (req.method === 'GET' && url.pathname.endsWith('/transactions') && [...url.searchParams.keys()].every((k) => k === 'limit' || k === 'cursor')) {
        url.searchParams.set('limit', String(index + 1));
        return mock.fetch(new Request(url, req));
      }
      return mock.fetch(req);
    };
    renderWithApp(<App />, paged, undefined, '/history');
    const feeOf = fill(uz['tx.feeOf'], { amount: '−5 000 soʻm' });
    expect((await screen.findByText(uz['tx.badge.fee'])).closest('a')!.getAttribute('href')).toBe(`/tx/${fee.id}`);
    expect(screen.queryByText(feeOf)).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: uz['history.loadMore'] }));
    const transfer = (await screen.findByText(feeOf)).closest('a')!;
    expect(transfer.getAttribute('href')).toBe(`/tx/${fee.relatedId}`);
  });
});

describe('editing what a transfer means', () => {
  it('purpose → loan: sends internalDebt and clears the purpose; says the other side is asked again', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/history?type=transfer');
    await user.click((await screen.findByText(uz['tx.badge.rejected'])).closest('a')!);
    const purpose = await screen.findByRole('radiogroup', { name: uz['tx.purpose.label'] });
    expect(within(purpose).getByRole('radio', { name: uz['purpose.household'] })).toHaveAttribute('aria-checked', 'true');
    expect(screen.getByText(uz['tx.edit.purposeHint'])).toBeInTheDocument();
    await user.click(within(purpose).getByRole('radio', { name: uz['purpose.loan'] }));
    expect(screen.getByText(`${uz['tx.edit.loanChanged']} ${fill(uz['tx.edit.reconfirm'], { name: 'Jasur' })}`)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/transactions\/\d+$/)).toHaveLength(1));
    const patch = mock.find('PATCH', /\/transactions\/\d+$/)[0]!;
    expect(patch.body).toEqual({ internalDebt: 'lend', purpose: null });
    expect(patch.response).toMatchObject({ purpose: null, debtId: expect.any(Number) as number, confirmStatus: 'pending' });
  });

  it('a loan unlinked: exactly { internalDebt: null }', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/history?type=transfer');
    await user.click((await screen.findByText(uz['tx.badge.pending'])).closest('a')!);
    const purpose = await screen.findByRole('radiogroup', { name: uz['tx.purpose.label'] });
    const lend = within(purpose).getByRole('radio', { name: uz['purpose.loan'] });
    expect(lend).toHaveAttribute('aria-checked', 'true');
    await user.click(lend);
    expect(lend).toHaveAttribute('aria-checked', 'false');
    expect(screen.getByText(new RegExp(uz['tx.edit.loanChanged']))).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/transactions\/\d+$/)).toHaveLength(1));
    const patch = mock.find('PATCH', /\/transactions\/\d+$/)[0]!;
    expect(patch.body).toEqual({ internalDebt: null });
    expect(patch.response).toMatchObject({ debtId: null, debtDeltaMinor: null });
  });

  it('a linked transfer is described by its effect, not guessed as lend or repay', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/history?type=transfer');
    // Jasur → me, 300 000, linked to our pair: I owe Jasur 300 000 today.
    await user.click((await screen.findByText(uz['tx.badge.pending'])).closest('a')!);
    const purpose = await screen.findByRole('radiogroup', { name: uz['tx.purpose.label'] });
    expect(within(purpose).getByRole('radio', { name: uz['purpose.loan'] })).toHaveAttribute('aria-checked', 'true');
    expect(within(purpose).queryByRole('radio', { name: uz['purpose.repay'] })).not.toBeInTheDocument();
    expect(within(purpose).queryByRole('radio', { name: uz['purpose.lend'] })).not.toBeInTheDocument();
    const text = (s: string) => (_: string, el: Element | null) => el?.tagName === 'P' && (el.textContent ?? '').split(String.fromCharCode(0xa0)).join(' ') === s;
    expect(
      screen.getByText(text('Qarz qoldigʻi Jasur foydasiga 300 000 soʻm oʻzgaradi: Dilnoza shuncha koʻproq qarzdor boʻladi yoki Jasur shuncha kamroq qarzdor boʻladi.')),
    ).toBeInTheDocument();
    expect(screen.getByText(text('Saqlangach: Siz Jasurga 300 000 soʻm qarzdorsiz'))).toBeInTheDocument();
    // Halving it: the position after saving follows, from today's balance.
    const amount = screen.getByLabelText(uz['tx.amount']);
    await user.clear(amount);
    await user.type(amount, '100000');
    expect(screen.getByText(text('Saqlangach: Siz Jasurga 100 000 soʻm qarzdorsiz'))).toBeInTheDocument();
  });

  it('an expense paid for Onam: "bu qarz" can be switched off on edit', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/history?q=dorilari');
    await user.click((await screen.findByText(/Onamning dorilari/)).closest('a')!);
    const loan = await screen.findByRole('checkbox', { name: /Bu qarz: Onam Dilnozaga qaytaradi/ });
    expect(loan).toBeChecked();
    await user.click(loan);
    // Onam is a virtual member: nobody is asked to confirm.
    expect(screen.getByText(uz['tx.edit.loanChanged'])).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/transactions\/\d+$/)).toHaveLength(1));
    expect(mock.find('PATCH', /\/transactions\/\d+$/)[0]!.body).toEqual({ internalDebt: null });
  });
});
