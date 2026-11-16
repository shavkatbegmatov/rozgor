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
import { recordingMock, renderWithApp } from '../../test/render';

const TX_ONE = /\/transactions\/\d+$/;
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

/** Mutations answer at once; the detail refetch is quick; lookups are slow; lists slower. */
function staggered({ method, path }: MockRequestInfo): number {
  if (method !== 'GET') return 0;
  if (TX_ONE.test(path)) return 5;
  if (/\/(accounts|categories)$/.test(path)) return 25;
  if (/\/transactions$|\/summary$/.test(path)) return 40;
  return 0;
}

/** History rows only: `/tx/new`, `/tx/bank` and the like are links too. */
const txLinks = () => screen.queryAllByRole('link').filter((a) => /^\/tx\/\d+$/.test(a.getAttribute('href') ?? ''));

async function openFirstRow(route: string) {
  const user = userEvent.setup();
  const mock = recordingMock({ latencyMs: staggered });
  renderWithApp(<App />, mock.fetch, undefined, route);
  // The seed is relative to the current time, so the first row is not always from today.
  const row = await waitFor(() => {
    const [first] = txLinks();
    expect(first).toBeDefined();
    return first!;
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

  // A transfer's screen also loads its fee (`GET /transactions?relatedId=`), so deleting one
  // refetches two transaction lists, and the fee's can land before History's.
  it.each([
    ['an expense', '/history?type=expense'],
    ['a transfer', '/history?type=transfer'],
  ])('deleting %s goes back and never refetches the deleted transaction (no "Topilmadi")', async (_kind, route) => {
    const { user, mock, id } = await openFirstRow(route);
    await user.click(await screen.findByRole('button', { name: uz['tx.delete'] }));
    const dialog = await screen.findByRole('alertdialog', { name: uz['tx.deleteConfirmTitle'] });
    await user.click(within(dialog).getByRole('button', { name: uz['tx.delete'] }));

    expect(await screen.findByRole('heading', { name: uz['history.title'] })).toBeInTheDocument();
    const deletedAt = mock.requests.findIndex((r) => r.method === 'DELETE');
    expect(mock.requests[deletedAt]!.status).toBe(204);
    // Wait until History shows the list as the server has it now: rows are back and the deleted
    // one is not among them. "Some GET /transactions came back" is not enough — it may be the fee's.
    await waitFor(() => {
      const hrefs = txLinks().map((a) => a.getAttribute('href'));
      expect(hrefs.length).toBeGreaterThan(0);
      expect(hrefs).not.toContain(`/tx/${id}`);
    });
    // Let any straggler land, then check nothing asked for the deleted row.
    await sleep(40);
    const refetched = mock.requests.slice(deletedAt + 1).filter((r) => r.method === 'GET' && r.path.endsWith(`/transactions/${id}`));
    expect(refetched).toEqual([]);
    expect(screen.queryByText(uz['error.not_found'])).not.toBeInTheDocument();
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
