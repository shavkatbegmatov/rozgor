/**
 * Real networks answer out of order. These tests stagger the mock's responses so that refetches
 * triggered by a mutation land in an unlucky order; navigation after save / delete / archive must
 * still happen, and a deleted transaction must never be fetched again.
 */
import { describe, expect, it } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { MockRequestInfo } from '../../api/mock';
import { uz } from '../../i18n/uz';
import { recordingMock, renderWithApp, type RecordedRequest } from '../../test/render';

const TX_ONE = /\/transactions\/\d+$/;
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

/**
 * A list request of the History screen. `…/transactions` is also what a transfer's own screen asks
 * for its linked rows (`relatedId`); that lookup is refetched after a write too and answers before
 * the list does, so it must not be mistaken for the list.
 */
const isHistoryList = (r: RecordedRequest) => r.method === 'GET' && /\/transactions$/.test(r.path) && !r.query.has('relatedId');

/** Links to existing transactions (`/tx/<id>`), in screen order; not the "new transaction" link. */
const rowLinks = () => screen.queryAllByRole('link').filter((a) => /^\/tx\/\d+$/.test(a.getAttribute('href') ?? ''));
const hasRow = (id: string) => rowLinks().some((a) => a.getAttribute('href') === `/tx/${id}`);

/** Mutations answer at once; the detail refetch is quick; lookups are slow; lists slower. */
function staggered({ method, path }: MockRequestInfo): number {
  if (method !== 'GET') return 0;
  if (TX_ONE.test(path)) return 5;
  if (/\/(accounts|categories)$/.test(path)) return 25;
  if (/\/transactions$|\/summary$/.test(path)) return 40;
  return 0;
}

async function openFirstRow(route: string) {
  const user = userEvent.setup();
  const mock = recordingMock({ latencyMs: staggered });
  renderWithApp(<App />, mock.fetch, undefined, route);
  // Not the "today" heading: a filtered history need not have a row dated today.
  const row = await waitFor(() => {
    const first = rowLinks()[0];
    if (!first) throw new Error('no transaction rows yet');
    return first;
  });
  const id = row.getAttribute('href')!.slice(4);
  await user.click(row);
  return { user, mock, id };
}

describe('navigation after a mutation, with staggered responses', () => {
  it('saving an edit goes back even when the edited transaction is refetched first', async () => {
    const { user, mock } = await openFirstRow('/history?type=expense');
    const amount = await screen.findByLabelText(uz['tx.amount']);
    await user.clear(amount);
    await user.type(amount, '7777');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));

    expect(await screen.findByRole('heading', { name: uz['history.title'] })).toBeInTheDocument();
    expect(mock.find('PATCH', TX_ONE)[0]).toMatchObject({ status: 200, body: { amountMinor: 777_700 } });
    // Let every refetch land: still on History, the form did not come back.
    await sleep(80);
    expect(screen.getByRole('heading', { name: uz['history.title'] })).toBeInTheDocument();
    expect(screen.queryByLabelText(uz['tx.amount'])).not.toBeInTheDocument();
  });

  // Both kinds are asked for by name: what tops the unfiltered history follows the calendar (the
  // seeded household gets its weekly transfer on Mondays), and only a transfer's screen has the
  // `relatedId` lookup — a second `…/transactions` response, back before the list's own.
  it.each(['expense', 'transfer'] as const)('deleting a transaction (%s) goes back and never refetches it (no "Topilmadi")', async (type) => {
    const { user, mock, id } = await openFirstRow(`/history?type=${type}`);
    await user.click(await screen.findByRole('button', { name: uz['tx.delete'] }));
    const dialog = await screen.findByRole('alertdialog', { name: uz['tx.deleteConfirmTitle'] });
    await user.click(within(dialog).getByRole('button', { name: uz['tx.delete'] }));

    expect(await screen.findByRole('heading', { name: uz['history.title'] })).toBeInTheDocument();
    const deletedAt = mock.requests.findIndex((r) => r.method === 'DELETE');
    expect(mock.requests[deletedAt]!.status).toBe(204);
    // History shows the deleted row until its own refetch is back and rendered. Wait for exactly
    // that — however long the list takes — rather than for a fixed time after a response.
    await waitFor(
      () => {
        expect(mock.requests.slice(deletedAt + 1).some(isHistoryList)).toBe(true);
        expect(hasRow(id)).toBe(false);
      },
      { timeout: 3000 },
    );
    // Let anything still in flight land, then check nothing asked for the deleted row.
    await sleep(80);
    const refetched = mock.requests.slice(deletedAt + 1).filter((r) => r.method === 'GET' && r.path.endsWith(`/transactions/${id}`));
    expect(refetched).toEqual([]);
    expect(screen.queryByText(uz['error.not_found'])).not.toBeInTheDocument();
    expect(hasRow(id)).toBe(false);
  });

  it('archiving an account goes to the list even when the accounts refetch lands first', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({
      latencyMs: ({ method, path }) => (method === 'GET' && path.endsWith('/accounts') ? 5 : method === 'GET' ? 40 : 0),
    });
    renderWithApp(<App />, mock.fetch, undefined, '/accounts');
    await user.click(await screen.findByRole('link', { name: /Roʻzgʻor uchun/ }));
    await user.click(await screen.findByRole('button', { name: uz['account.archive'] }));
    const dialog = await screen.findByRole('alertdialog');
    await user.click(within(dialog).getByRole('button', { name: uz['account.archive'] }));

    expect(await screen.findByRole('heading', { name: uz['accounts.title'] })).toBeInTheDocument();
    await sleep(80);
    expect(screen.getByRole('heading', { name: uz['accounts.title'] })).toBeInTheDocument();
    expect(mock.find('PATCH', /\/accounts\/\d+$/)[0]).toMatchObject({ status: 200, body: { archived: true } });
  });
});
