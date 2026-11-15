import { beforeEach, describe, expect, it } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { uz } from '../../i18n/uz';
import { recordingMock, renderWithApp } from '../../test/render';

beforeEach(() => {
  window.localStorage.clear();
});

const sardorSection = async () => {
  const heading = await screen.findByRole('heading', { name: 'Sardor', level: 2 });
  return heading.closest('section')!;
};

describe('"Bolalar" for parents', () => {
  it('is reachable from home and settings when the household has children', async () => {
    const user = userEvent.setup();
    renderWithApp(<App />, recordingMock().fetch, undefined, '/');
    const link = await screen.findByRole('link', { name: new RegExp(uz['home.kids']) });
    expect(link).toHaveAttribute('href', '/kids');
    await user.click(screen.getByRole('link', { name: uz['nav.settings'] }));
    expect(await screen.findByRole('link', { name: uz['settings.kids'] })).toHaveAttribute('href', '/kids');
  });

  it('each child: wallet balance, goal progress, last entries', async () => {
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/kids');
    const section = await sardorSection();
    const accounts = mock.find('GET', /\/accounts$/).at(-1)!.response as { items: { name: string; ownerMemberId: number | null; balanceMinor: number }[] };
    const wallet = accounts.items.find((a) => a.name === 'Choʻntak puli')!;
    expect(section).toHaveTextContent('Choʻntak puli');
    expect(section).toHaveTextContent(`${(wallet.balanceMinor / 100).toLocaleString('ru-RU').replace(/\s/g, ' ')} soʻm`);
    // The seeded "Futbol toʻpi" goal on his pocket money is reached.
    expect(await within(section).findByText(/Futbol toʻpi/)).toBeInTheDocument();
    expect(await within(section).findByText(/maktab oshxonasi/)).toBeInTheDocument();
    expect(within(section).getByText(uz['kids.parents.virtual'])).toBeInTheDocument();
  });

  it('"Choʻntak puli berish" opens a transfer from my account to the child’s wallet, purpose allowance', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/kids');
    const section = await sardorSection();
    await user.click(within(section).getByRole('link', { name: uz['kids.parents.allowance'] }));
    const amount = await screen.findByLabelText(uz['tx.amount']);
    expect(screen.getByRole('radio', { name: uz['tx.type.transfer'], checked: true })).toBeInTheDocument();
    const to = screen.getByRole('radiogroup', { name: uz['tx.toAccount'] });
    expect(within(to).getByRole('radio', { checked: true })).toHaveTextContent('Choʻntak puli');
    expect(screen.getByRole('radio', { name: uz['purpose.allowance'], checked: true })).toBeInTheDocument();
    await user.type(amount, '20000');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)[0]?.status).toBe(201));
    const accounts = mock.find('GET', /\/accounts$/).at(-1)!.response as { items: { id: number; name: string; ownerMemberId: number | null }[] };
    const body = mock.find('POST', /\/transactions$/)[0]!.body as Record<string, unknown>;
    expect(body).toMatchObject({ type: 'transfer', amountMinor: 2_000_000, purpose: 'allowance' });
    expect(accounts.items.find((a) => a.id === body.toAccountId)?.name).toBe('Choʻntak puli');
    const me = mock.find('GET', /\/households\/\d+$/).at(-1)!.response as { myMemberId: number };
    expect(accounts.items.find((a) => a.id === body.accountId)?.ownerMemberId).toBe(me.myMemberId);
  });

  it('inviting a child (or taking over a virtual child) says what the child will and will not see', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/kids');
    const section = await sardorSection();
    await user.click(within(section).getByRole('button', { name: uz['kids.parents.connect'] }));
    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent(uz['invite.childExplain']);
    await user.click(within(dialog).getByRole('button', { name: uz['invite.createSubmit'] }));
    await waitFor(() => expect(mock.find('POST', /\/invites$/)[0]?.status).toBe(201));
    const members = (mock.find('GET', /\/households\/\d+$/).at(-1)!.response as { members: { id: number; displayName: string }[] }).members;
    expect(mock.find('POST', /\/invites$/)[0]!.body).toMatchObject({ role: 'child', memberId: members.find((m) => m.displayName === 'Sardor')!.id });
    expect(await screen.findByTestId('invite-link')).toHaveTextContent(/^https:\/\/t\.me\//);
  });

  it('a new child invite from the same screen', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/kids');
    await user.click(await screen.findByRole('button', { name: uz['kids.parents.invite'] }));
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: uz['invite.createSubmit'] }));
    await waitFor(() => expect(mock.find('POST', /\/invites$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/invites$/)[0]!.body).toEqual({ role: 'child', expiresInHours: 72, maxUses: 1 });
  });

  it('changing a member’s role to and from child (owner only)', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/kids');
    // Bobur (proxy, uses Telegram) into children's mode.
    await user.click(await screen.findByRole('button', { name: uz['kids.parents.makeChildLabel'].replace('{name}', 'Bobur') }));
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog).toHaveTextContent(uz['invite.childExplain']);
    await user.click(within(dialog).getByRole('button', { name: uz['kids.parents.makeChild'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/members\/\d+$/)[0]?.status).toBe(200));
    expect(mock.find('PATCH', /\/members\/\d+$/)[0]!.body).toEqual({ role: 'child' });
    // Sardor (virtual) back out: adult is the only choice for a virtual member.
    const section = await sardorSection();
    await user.click(within(section).getByRole('button', { name: uz['kids.parents.changeRole'] }));
    const sheet = await screen.findByRole('dialog');
    expect(within(sheet).getAllByRole('radio').map((r) => r.textContent)).toEqual([uz['role.adult']]);
    await user.click(within(sheet).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/members\/\d+$/)[1]?.body).toEqual({ role: 'adult' }));
  });

  it('an adult sees the children but neither invites nor changes roles', async () => {
    renderWithApp(<App />, recordingMock({ role: 'adult' }).fetch, undefined, '/kids');
    const section = await sardorSection();
    expect(within(section).getByRole('link', { name: uz['kids.parents.allowance'] })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: uz['kids.parents.invite'] })).not.toBeInTheDocument();
    expect(within(section).queryByRole('button', { name: uz['kids.parents.changeRole'] })).not.toBeInTheDocument();
  });

  it('a proxy or viewer is not shown the screen', async () => {
    renderWithApp(<App />, recordingMock({ role: 'viewer' }).fetch, undefined, '/kids');
    expect(await screen.findByText(uz['error.forbidden'])).toBeInTheDocument();
  });
});
