import { describe, expect, it } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { uz } from '../../i18n/uz';
import { recordingMock, renderWithApp } from '../../test/render';

const nav = () => screen.getByRole('navigation', { name: uz['nav.label'] });

describe('role gating (contract role table)', () => {
  it('viewer: reads everything, is offered no write action, and the form is read-only', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ role: 'viewer' });
    renderWithApp(<App />, mock.fetch, undefined, '/');
    expect(await screen.findByText(uz['home.balance'], { selector: 'p' })).toBeInTheDocument();
    expect(within(nav()).queryByRole('link', { name: uz['nav.add'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: uz['tx.type.expense'] })).not.toBeInTheDocument();

    await user.click(within(nav()).getByRole('link', { name: uz['nav.accounts'] }));
    await screen.findByRole('heading', { name: uz['accounts.title'] });
    expect(screen.queryByRole('link', { name: uz['accounts.add'] })).not.toBeInTheDocument();
    // Rows lead to the account's history rather than to management.
    const humo = await screen.findByRole('link', { name: /Humo karta/ });
    expect(humo.getAttribute('href')).toMatch(/^\/history\?account=\d+$/);

    await user.click(within(nav()).getByRole('link', { name: uz['nav.history'] }));
    await screen.findByRole('heading', { name: uz['date.today'] });
    const row = screen.getAllByRole('link').find((a) => a.getAttribute('href')?.startsWith('/tx/'))!;
    await user.click(row);
    const amount = await screen.findByLabelText(uz['tx.amount']);
    expect(amount).toBeDisabled();
    expect(screen.queryByRole('button', { name: uz['common.save'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: uz['tx.delete'] })).not.toBeInTheDocument();
    expect(mock.requests.filter((r) => r.status === 403)).toHaveLength(0);
  });

  it('viewer opening /tx/new directly gets an explanation, not a form', async () => {
    renderWithApp(<App />, recordingMock({ role: 'viewer' }).fetch, undefined, '/tx/new');
    expect(await screen.findByText(uz['tx.noAccess'])).toBeInTheDocument();
    expect(screen.queryByLabelText(uz['tx.amount'])).not.toBeInTheDocument();
  });

  it('proxy: records transactions, does not manage accounts or categories', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ role: 'proxy' });
    renderWithApp(<App />, mock.fetch, undefined, '/accounts');
    await screen.findByRole('link', { name: /Humo karta/ });
    expect(within(nav()).getByRole('link', { name: uz['nav.add'] })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: uz['accounts.add'] })).not.toBeInTheDocument();

    await user.click(within(nav()).getByRole('link', { name: uz['nav.settings'] }));
    await user.click(await screen.findByRole('link', { name: uz['categories.title'] }));
    await screen.findByRole('heading', { name: uz['categories.title'] });
    expect(screen.queryByRole('button', { name: uz['categories.add'] })).not.toBeInTheDocument();
    expect(await screen.findByRole('button', { name: /Oziq-ovqat/ })).toBeDisabled();
  });

  it('adult: manages accounts and categories, but not members or invites', async () => {
    const user = userEvent.setup();
    renderWithApp(<App />, recordingMock({ role: 'adult' }).fetch, undefined, '/accounts');
    expect(await screen.findByRole('link', { name: uz['accounts.add'] })).toBeInTheDocument();
    await user.click(within(nav()).getByRole('link', { name: uz['nav.settings'] }));
    await user.click(await screen.findByRole('link', { name: /Karimovlar oilasi/ }));
    await screen.findByText('Jasur');
    expect(screen.queryByRole('button', { name: uz['invite.create'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: uz['member.addVirtual'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: uz['household.edit'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /boshqarish/ })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: uz['household.leave'] })).toBeInTheDocument();
  });

  it('owner: cannot manage another owner (no button for that row)', async () => {
    const user = userEvent.setup();
    // Make Jasur a second owner: his row stops being manageable (contract: 403 for another owner).
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/settings');
    await user.click(await screen.findByRole('link', { name: /Karimovlar oilasi/ }));
    await user.click(await screen.findByRole('button', { name: 'Jasur: boshqarish' }));
    const sheet = await screen.findByRole('dialog', { name: 'Jasur' });
    await user.click(within(sheet).getByRole('radio', { name: uz['role.owner'] }));
    await user.click(within(sheet).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Jasur: boshqarish' })).not.toBeInTheDocument());
    expect(screen.getByRole('button', { name: 'Dilnoza: boshqarish' })).toBeInTheDocument();
  });

  it('proxy: opening and adjustment rows are read-only (no save, no delete); the server agrees with 403', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ role: 'proxy' });
    renderWithApp(<App />, mock.fetch, undefined, '/history?type=adjustment');
    await user.click(await screen.findByRole('link', { name: new RegExp(uz['tx.type.adjustment']) }));
    const amount = await screen.findByLabelText(uz['tx.amount']);
    expect(amount).toBeDisabled();
    expect(screen.getByText(new RegExp(uz['tx.balanceEntryManagersOnly']))).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: uz['common.save'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: uz['tx.delete'] })).not.toBeInTheDocument();

    // The mock follows the contract: balance entries are 403 for a proxy.
    const hid = (mock.find('GET', /\/households\/\d+$/)[0]!.response as { id: number }).id;
    const adjustment = (mock.find('GET', /\/transactions\/\d+$/)[0]!.response as { id: number }).id;
    const patch = async (txId: number, body: unknown) =>
      (await mock.fetch(new Request(`http://app.test/api/v1/households/${hid}/transactions/${txId}`, { method: 'PATCH', body: JSON.stringify(body) }))).status;
    expect(await patch(adjustment, { note: 'x' })).toBe(403);
    const del = await mock.fetch(new Request(`http://app.test/api/v1/households/${hid}/transactions/${adjustment}`, { method: 'DELETE' }));
    expect(del.status).toBe(403);
  });
});
