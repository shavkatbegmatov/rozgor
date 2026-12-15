import { describe, expect, it } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { uz } from '../../i18n/uz';
import { recordingMock, renderWithApp } from '../../test/render';

describe('accounts', () => {
  it('groups accounts: mine, shared, other members; archived hidden behind a toggle', async () => {
    const user = userEvent.setup();
    renderWithApp(<App />, recordingMock().fetch, undefined, '/accounts');
    expect(await screen.findByRole('heading', { name: uz['accounts.mine'] })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: uz['accounts.shared'] })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Jasur hisoblari' })).toBeInTheDocument();
    expect(screen.queryByText('Eski Visa')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: uz['accounts.archived'].replace('{count}', '1') }));
    expect(screen.getByText('Eski Visa')).toBeInTheDocument();
    // USD stays USD: the shared group shows one total per currency.
    expect(screen.getByText(/\$.*·|·.*\$/)).toBeInTheDocument();
  });

  it('creates a card account with an opening balance', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/accounts/new');
    const form = await screen.findByRole('form', { name: uz['account.new.title'] });
    await user.type(within(form).getByLabelText(uz['account.name']), 'Kapitalbank');
    await user.click(within(form).getByRole('radio', { name: uz['account.type.card'] }));
    await user.type(within(form).getByLabelText(uz['account.last4']), '55a55');
    expect(within(form).getByLabelText(uz['account.last4'])).toHaveValue('5555');
    await user.click(within(form).getByRole('radio', { name: uz['account.ownerShared'] }));
    await user.type(within(form).getByLabelText(uz['account.opening']), '2500000');
    await user.click(within(form).getByRole('button', { name: uz['account.create'] }));

    await waitFor(() => expect(mock.find('POST', /\/accounts$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/accounts$/)[0]!.body).toEqual({
      name: 'Kapitalbank',
      type: 'card',
      currency: 'UZS',
      ownerMemberId: null,
      cardLast4: '5555',
      openingBalanceMinor: 250_000_000,
      allowNegative: false,
    });
    const row = await screen.findByRole('link', { name: /Kapitalbank/ });
    expect(row).toHaveTextContent('2 500 000 soʻm');
    expect(row).toHaveTextContent('•••• 5555');
  });

  it('adjusts the balance to the counted amount; the server records the difference', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/accounts');
    await user.click(await screen.findByRole('link', { name: /Humo karta/ }));
    await user.click(await screen.findByRole('button', { name: uz['account.adjust'] }));
    const sheet = await screen.findByRole('dialog', { name: uz['account.adjust'] });
    const amount = within(sheet).getByLabelText(uz['account.actualBalance']);
    const before = (amount as HTMLInputElement).value;
    expect(before).toMatch(/^\d{1,3}( \d{3})*$/);
    await user.clear(amount);
    await user.type(amount, '1000000');
    await user.click(within(sheet).getByRole('button', { name: uz['account.adjustSubmit'] }));

    await waitFor(() => expect(mock.find('POST', /\/adjust$/)[0]?.status).toBe(200));
    expect(mock.find('POST', /\/adjust$/)[0]!.body).toEqual({ actualBalanceMinor: 100_000_000 });
    const result = mock.find('POST', /\/adjust$/)[0]!.response as { account: { balanceMinor: number }; transaction: { type: string } | null };
    expect(result.account.balanceMinor).toBe(100_000_000);
    expect(result.transaction?.type).toBe('adjustment');
    expect(await screen.findByRole('status')).toHaveTextContent(/Balans toʻgʻrilandi/);
    expect(screen.getByText('1 000 000 soʻm')).toBeInTheDocument();
  });

  it('archives an account after confirmation', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/accounts');
    await user.click(await screen.findByRole('link', { name: /Roʻzgʻor uchun/ }));
    await user.click(await screen.findByRole('button', { name: uz['account.archive'] }));
    const dialog = await screen.findByRole('alertdialog');
    await user.click(within(dialog).getByRole('button', { name: uz['account.archive'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/accounts\/\d+$/)[0]?.body).toEqual({ archived: true }));
    expect(await screen.findByRole('heading', { name: uz['accounts.title'] })).toBeInTheDocument();
  });
});
