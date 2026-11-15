import { beforeEach, describe, expect, it } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { uz } from '../../i18n/uz';
import { recordingMock, renderWithApp } from '../../test/render';

const nav = () => screen.getByRole('navigation', { name: uz['nav.label'] });
const fill = (template: string, params: Record<string, string>) => template.replace(/\{(\w+)\}/g, (_, k: string) => params[k] ?? '');

beforeEach(() => {
  window.localStorage.clear();
});

describe('children’s mode: the child’s app', () => {
  it('home: the wallet large, the two actions, the goal in words, recent entries — and only child tabs', async () => {
    const mock = recordingMock({ role: 'child' });
    renderWithApp(<App />, mock.fetch, undefined, '/');
    expect(await screen.findByRole('heading', { name: fill(uz['kids.hello'], { name: 'Sardor' }) })).toBeInTheDocument();

    // Balance = the sum of the child's own accounts as the server reports them.
    const wallet = await screen.findByRole('region', { name: uz['kids.wallet'] });
    await within(wallet).findByText('Kopilka');
    const accounts = mock.find('GET', /\/accounts$/).at(-1)!.response as { items: { name: string; balanceMinor: number }[] };
    expect(accounts.items.map((a) => a.name).sort()).toEqual(['Choʻntak puli', 'Kopilka']);
    const total = accounts.items.reduce((s, a) => s + a.balanceMinor, 0) / 100;
    expect(wallet).toHaveTextContent(`${total.toLocaleString('ru-RU').replace(/\s/g, ' ')} soʻm`);

    const main = screen.getByRole('main');
    expect(within(main).getByRole('link', { name: new RegExp(uz['kids.spent']) })).toHaveAttribute('href', '/tx/new?type=expense');
    expect(within(main).getByRole('link', { name: new RegExp(uz['kids.received']) })).toHaveAttribute('href', '/tx/new?type=income');
    expect(await screen.findByText('Velosiped: 120 000 / 900 000 soʻm — yana 780 000 soʻm')).toBeInTheDocument();

    // Only what a child can use.
    const links = within(nav()).getAllByRole('link').map((a) => a.getAttribute('href'));
    expect(links).toEqual(['/', '/history', '/tx/new?type=expense', '/goal', '/settings']);
    expect(screen.queryByText(uz['nav.accounts'])).not.toBeInTheDocument();
    // Nothing of the family's finances was even asked for.
    await screen.findByText('muzqaymoq');
    expect(mock.requests.filter((r) => r.status === 403)).toEqual([]);
    expect(mock.requests.some((r) => /\/(debts|budgets|utilities|properties|recurring|counterparties|analytics|gifts|circles)/.test(r.path))).toBe(false);
  });

  it('pocket money waits for "Oldim": the parent’s name, never the source account', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ role: 'child' });
    renderWithApp(<App />, mock.fetch, undefined, '/');
    const text = fill(uz['kids.gavePocket'], { name: 'Jasur', amount: '20 000 soʻm' });
    expect(await screen.findByText(text)).toBeInTheDocument();
    expect(screen.queryByText('Uzcard')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: uz['kids.gotIt'] }));
    await waitFor(() => expect(mock.find('POST', /\/confirm$/)).toHaveLength(1));
    expect(mock.find('POST', /\/confirm$/)[0]!.body).toEqual({ accept: true });
    await waitFor(() => expect(screen.queryByText(text)).not.toBeInTheDocument());
  });

  it('"Olmadim" asks first, then rejects', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ role: 'child' });
    renderWithApp(<App />, mock.fetch, undefined, '/');
    await user.click(await screen.findByRole('button', { name: uz['kids.notGot'] }));
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog).toHaveTextContent(fill(uz['kids.notGotBody'], { name: 'Jasur' }));
    await user.click(within(dialog).getByRole('button', { name: uz['kids.notGot'] }));
    await waitFor(() => expect(mock.find('POST', /\/confirm$/)[0]?.body).toEqual({ accept: false }));
  });

  it('an entry made by a parent is read-only and says who made it', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ role: 'child' });
    renderWithApp(<App />, mock.fetch, undefined, '/history');
    const row = (await screen.findByText('maktab oshxonasi')).closest('a')!;
    await waitFor(() => expect(row).toHaveTextContent(fill(uz['kids.tx.by'], { name: 'Dilnoza' })));
    await user.click(row);
    expect(await screen.findByText(fill(uz['kids.tx.readOnly'], { name: 'Dilnoza' }))).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: uz['common.save'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: uz['tx.delete'] })).not.toBeInTheDocument();
  });

  it.each(['/accounts', '/budgets', '/debts', '/kids', '/settings/categories', '/utilities', '/circles', '/summary', '/goals'])(
    'typing an adult URL (%s) leads nowhere',
    async (route) => {
      const mock = recordingMock({ role: 'child' });
      renderWithApp(<App />, mock.fetch, undefined, route);
      expect(await screen.findByRole('heading', { name: uz['kids.notFound'] })).toBeInTheDocument();
      expect(screen.getByRole('link', { name: uz['kids.toWallet'] })).toHaveAttribute('href', '/');
      expect(mock.requests.filter((r) => r.status === 403)).toEqual([]);
    },
  );

  it('the entry form: short, friendly categories with an "all" expander, saved as the child’s own', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ role: 'child' });
    renderWithApp(<App />, mock.fetch, undefined, '/tx/new?type=expense');
    const amount = await screen.findByLabelText(uz['kids.amount']);
    const group = screen.getByRole('radiogroup', { name: uz['tx.category'] });
    expect(within(group).getAllByRole('radio').length).toBeLessThanOrEqual(6);
    expect(screen.queryByLabelText(uz['tx.member'])).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: uz['kids.allCategories'] }));
    expect(await screen.findByRole('radio', { name: 'Kommunal' })).toBeInTheDocument();
    await user.click(screen.getByRole('radio', { name: 'Kafe va restoran' }));
    await user.type(amount, '8000');
    await user.type(screen.getByLabelText(uz['kids.note']), 'non');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)).toHaveLength(1));
    const post = mock.find('POST', /\/transactions$/)[0]!;
    expect(post.status).toBe(201);
    const body = post.body as Record<string, unknown>;
    expect(body).toMatchObject({ type: 'expense', amountMinor: 800_000, note: 'non' });
    for (const key of ['memberId', 'debtId', 'internalDebt', 'feeMinor', 'utilityServiceId']) expect(body).not.toHaveProperty(key);
    const accounts = mock.find('GET', /\/accounts$/).at(-1)!.response as { items: { id: number }[] };
    expect(accounts.items.map((a) => a.id)).toContain(body.accountId);
  });

  it('moving money between the child’s own two accounts', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ role: 'child' });
    renderWithApp(<App />, mock.fetch, undefined, '/tx/new?type=transfer');
    await user.type(await screen.findByLabelText(uz['kids.amount']), '5000');
    await user.click(within(screen.getByRole('radiogroup', { name: uz['tx.toAccount'] })).getByRole('radio', { name: 'Kopilka' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/transactions$/)[0]!.body).toMatchObject({ type: 'transfer', amountMinor: 500_000 });
  });

  it('the child edits and deletes what they entered themselves', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ role: 'child' });
    renderWithApp(<App />, mock.fetch, undefined, '/history');
    await user.click((await screen.findByText('muzqaymoq')).closest('a')!);
    const amount = await screen.findByLabelText(uz['kids.amount']);
    await user.clear(amount);
    await user.type(amount, '9000');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/transactions\/\d+$/)[0]?.status).toBe(200));
    expect(mock.find('PATCH', /\/transactions\/\d+$/)[0]!.body).toEqual({ amountMinor: 900_000 });
  });

  it('their goal: created on their own account', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ role: 'child' });
    renderWithApp(<App />, mock.fetch, undefined, '/goal');
    expect(await screen.findByText('Velosiped: 120 000 / 900 000 soʻm — yana 780 000 soʻm')).toBeInTheDocument();
    await user.click(screen.getByRole('link', { name: uz['kids.goal.editLabel'].replace('{title}', 'Velosiped') }));
    const target = await screen.findByLabelText(uz['kids.goal.target']);
    await user.clear(target);
    await user.type(target, '1000000');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/goals\/\d+$/)[0]?.status).toBe(200));
    expect(mock.find('PATCH', /\/goals\/\d+$/)[0]!.body).toEqual({ targetMinor: 100_000_000 });
  });

  it('a user who is a child here and an adult there gets the right app for each', async () => {
    const user = userEvent.setup();
    renderWithApp(<App />, recordingMock({ role: 'child', secondHousehold: true }).fetch, undefined, '/settings');
    await user.click(await screen.findByRole('button', { name: uz['home.select'].replace('{name}', 'Ijaradagi uy') }));
    // The adult app: the household's own tabs and the add button.
    expect(await screen.findByRole('link', { name: uz['nav.accounts'] })).toBeInTheDocument();
    expect(within(nav()).getByRole('link', { name: uz['nav.add'] })).toHaveAttribute('href', '/tx/new');
    expect(await screen.findByRole('link', { name: /Ijaradagi uy/ })).toHaveAttribute('href', expect.stringMatching(/^\/households\/\d+$/));
    // And back: the switch in the adult settings leads to the child's app again.
    await user.click(within(nav()).getByRole('link', { name: uz['nav.settings'] }));
    await user.click(await screen.findByRole('button', { name: uz['home.select'].replace('{name}', 'Karimovlar oilasi') }));
    expect(await screen.findByRole('link', { name: uz['kids.nav.goal'] })).toBeInTheDocument();
  });
});
