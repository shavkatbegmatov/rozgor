import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { createMockFetch } from '../../api/mock';
import { uz } from '../../i18n/uz';
import { recordingMock, renderWithApp } from '../../test/render';
import { uzUtil } from '../utilities/strings';
import { uzPocket } from './strings';

/**
 * Pocket money end to end over the seeded mock. The clock is fixed (Date only — timers stay real)
 * to Sunday 15 November 2026, 12:00 in Tashkent: the seed's weekly rule (Dilnoza's Humo card →
 * Sardor's "Choʻntak puli", 50 000 soʻm, every Sunday) is due today, the next date is the 22nd.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const TODAY = '2026-11-15';
const U = { ...uz, ...uzUtil, ...uzPocket };
type Key = keyof typeof U;
const fill = (key: Key, params: Record<string, string | number> = {}) => Object.entries(params).reduce<string>((s, [k, v]) => s.replace(`{${k}}`, String(v)), U[key]);

beforeEach(() => {
  window.localStorage.clear();
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

async function open(route: string, options: Parameters<typeof recordingMock>[0] = {}) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  renderWithApp(<App />, mock.fetch, undefined, route);
  return { user, mock };
}

type AccountRow = { id: number; name: string; ownerMemberId: number | null };
const accountsOf = (mock: ReturnType<typeof recordingMock>) => (mock.find('GET', /\/accounts$/).at(-1)!.response as { items: AccountRow[] }).items;
const ruleRow = () => screen.findByRole('link', { name: fill('pocket.openLabel', { name: 'Sardor' }) });

describe('pocket money list', () => {
  it('shows who, how much, when and from where; due today', async () => {
    await open('/pocket-money');
    const row = await ruleRow();
    expect(row).toHaveTextContent('Sardor');
    expect(row).toHaveTextContent('50 000 soʻm');
    expect(row).toHaveTextContent(fill('rec.every.week', { day: U['weekday.0'] }));
    expect(row).toHaveTextContent(fill('pocket.route', { from: 'Humo karta', to: 'Choʻntak puli' }));
    expect(row).toHaveTextContent(U['due.today']);
    expect(screen.getByRole('button', { name: fill('pocket.payLabel', { name: 'Sardor' }) })).toBeInTheDocument();
  });

  it('"Oʻtkazish": one allowance transfer for the date on screen, then the next date', async () => {
    const { user, mock } = await open('/pocket-money');
    await ruleRow();
    await user.click(screen.getByRole('button', { name: fill('pocket.payLabel', { name: 'Sardor' }) }));
    await waitFor(() => expect(mock.find('POST', /\/pay$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/pay$/)[0]!.body).toEqual({ dueOn: TODAY });
    const payment = mock.find('POST', /\/pay$/)[0]!.response as { created: boolean; transaction: Record<string, unknown>; rule: { nextDueOn: string } };
    expect(payment.created).toBe(true);
    expect(payment.transaction).toMatchObject({ type: 'transfer', amountMinor: 5_000_000, purpose: 'allowance', confirmStatus: 'none' });
    expect(payment.rule.nextDueOn).toBe('2026-11-22');
    expect(await screen.findByRole('status')).toHaveTextContent(fill('pocket.donePaid', { name: 'Sardor', amount: '50 000 soʻm', date: '22-noyabr' }));
    // Not due any more: no buttons, the row says when.
    await waitFor(() => expect(screen.queryByRole('button', { name: fill('pocket.payLabel', { name: 'Sardor' }) })).not.toBeInTheDocument());
    expect(await ruleRow()).toHaveTextContent(fill('due.inDays', { days: 7 }));
    // The ledger is refreshed (accounts and history are refetched).
    await waitFor(() => expect(mock.find('GET', /\/accounts$/).length).toBeGreaterThan(1));
  });

  it('a second "Oʻtkazish" for the same date (paid meanwhile in the bot) moves no money', async () => {
    const { user, mock } = await open('/pocket-money');
    await ruleRow();
    const list = mock.find('GET', /\/pocket-money$/)[0]!;
    const rule = (list.response as { items: { id: number }[] }).items[0]!;
    const path = list.path + `/${rule.id}/pay`;
    // Another parent pressed the bot's button first; this screen still shows today's date.
    const first = await mock.fetch(new Request(`http://app.test${path}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ dueOn: TODAY }) }));
    expect(first.status).toBe(201);
    const firstTx = ((await first.json()) as { transaction: { id: number } }).transaction.id;
    await user.click(screen.getByRole('button', { name: fill('pocket.payLabel', { name: 'Sardor' }) }));
    await waitFor(() => expect(mock.find('POST', /\/pay$/)[1]?.status).toBe(200));
    const again = mock.find('POST', /\/pay$/)[1]!.response as { created: boolean; transaction: { id: number } };
    expect(again.created).toBe(false);
    expect(again.transaction.id).toBe(firstTx);
    expect(await screen.findByRole('status')).toHaveTextContent(fill('pocket.doneAlready', { name: 'Sardor', date: '22-noyabr' }));
  });

  it('"Oʻtkazib yuborish" moves the date without a transfer', async () => {
    const { user, mock } = await open('/pocket-money');
    await ruleRow();
    await user.click(screen.getByRole('button', { name: fill('pocket.skipLabel', { name: 'Sardor' }) }));
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog).toHaveTextContent(fill('pocket.skipBody', { date: '22-noyabr' }));
    await user.click(within(dialog).getByRole('button', { name: U['pocket.skip'] }));
    await waitFor(() => expect(mock.find('POST', /\/skip$/)[0]?.status).toBe(200));
    expect(mock.find('POST', /\/skip$/)[0]!.body).toEqual({ dueOn: TODAY });
    expect(mock.find('POST', /\/pay$/)).toHaveLength(0);
    expect(await screen.findByRole('status')).toHaveTextContent(fill('pocket.doneSkipped', { name: 'Sardor', date: '22-noyabr' }));
  });

  it('a rule left alone for weeks: how many dates are open, and "Faqat oxirgisini" pays the latest only', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    // Seeded on Sunday the 15th (due that day), opened on Monday the 30th: nothing was paid.
    vi.setSystemTime(new Date('2026-11-30T07:00:00Z'));
    renderWithApp(<App />, mock.fetch, undefined, '/pocket-money');
    const row = await ruleRow();
    expect(row).toHaveTextContent(fill('pocket.behind', { count: 3, date: '29-noyabr' }));
    // "Oʻtkazish" still pays the oldest date; the new button pays only the latest.
    expect(screen.getByRole('button', { name: fill('pocket.payLabel', { name: 'Sardor' }) })).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: fill('pocket.payLatestLabel', { name: 'Sardor' }) }));
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog).toHaveTextContent(fill('pocket.latestTitle', { date: '29-noyabr' }));
    expect(dialog).toHaveTextContent(fill('pocket.latestBody', { count: 2, from: '15-noyabr', amount: '50 000 soʻm', date: '29-noyabr' }));
    expect(mock.find('POST', /\/pay$/)).toHaveLength(0);
    await user.click(within(dialog).getByRole('button', { name: U['pocket.pay'] }));

    await waitFor(() => expect(mock.find('POST', /\/pay$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/pay$/)[0]!.body).toEqual({ dueOn: '2026-11-29', skipEarlier: true });
    const payment = mock.find('POST', /\/pay$/)[0]!.response as { skipped: number; rule: { nextDueOn: string; dueCount: number } };
    expect(payment.skipped).toBe(2);
    expect(payment.rule).toMatchObject({ nextDueOn: '2026-12-06', dueCount: 0 });
    expect(await screen.findByRole('status')).toHaveTextContent(fill('pocket.doneLatest', { name: 'Sardor', amount: '50 000 soʻm', count: 2, date: '6-dekabr' }));
    await waitFor(() => expect(screen.queryByRole('button', { name: fill('pocket.payLatestLabel', { name: 'Sardor' }) })).not.toBeInTheDocument());
    expect(await ruleRow()).toHaveTextContent(fill('due.inDays', { days: 6 }));
  });

  it('due today only: no "Faqat oxirgisini"', async () => {
    await open('/pocket-money');
    expect(await ruleRow()).not.toHaveTextContent(fill('pocket.behind', { count: 1, date: '15-noyabr' }));
    expect(screen.queryByRole('button', { name: fill('pocket.payLatestLabel', { name: 'Sardor' }) })).not.toBeInTheDocument();
  });

  it.each(['proxy', 'viewer'] as const)('a %s reads the rules but cannot pay, skip, add or edit', async (role) => {
    await open('/pocket-money', { role });
    expect(await screen.findByText(fill('pocket.route', { from: 'Humo karta', to: 'Choʻntak puli' }))).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: fill('pocket.payLabel', { name: 'Sardor' }) })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: fill('pocket.skipLabel', { name: 'Sardor' }) })).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: U['pocket.addLabel'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: fill('pocket.openLabel', { name: 'Sardor' }) })).not.toBeInTheDocument();
    expect(screen.getByText(U['pocket.readOnly'])).toBeInTheDocument();
  });

  it('is reachable from the recurring payments screen', async () => {
    const { user } = await open('/recurring');
    await user.click(await screen.findByRole('link', { name: new RegExp(U['rec.pocketLink']) }));
    expect(await screen.findByRole('heading', { level: 1, name: U['pocket.title'] })).toBeInTheDocument();
  });
});

describe('setting up pocket money', () => {
  it('from "Bolalar": the child’s wallet is picked; monthly on the 5th from the Humo card', async () => {
    const { user, mock } = await open('/kids');
    const section = (await screen.findByRole('heading', { name: 'Sardor', level: 2 })).closest('section')!;
    const wallet = accountsOf(mock).find((a) => a.name === 'Choʻntak puli')!;
    const humo = accountsOf(mock).find((a) => a.name === 'Humo karta')!;
    const link = within(section).getByRole('link', { name: uz['kids.parents.pocketSchedule'] });
    expect(link).toHaveAttribute('href', `/pocket-money/new?to=${wallet.id}`);
    expect(screen.getByRole('link', { name: uz['kids.parents.pocketAll'] })).toHaveAttribute('href', '/pocket-money');
    await user.click(link);

    const form = await screen.findByRole('form', { name: U['pocket.new'] });
    const child = within(form).getByRole('radiogroup', { name: U['pocket.child'] });
    expect(within(child).getByRole('radio', { checked: true })).toHaveTextContent(fill('pocket.childOption', { name: 'Sardor', account: 'Choʻntak puli' }));
    // A child's wallet is never offered as the source.
    const from = within(form).getByRole('radiogroup', { name: U['pocket.from'] });
    expect(within(from).queryByRole('radio', { name: /Choʻntak puli/ })).not.toBeInTheDocument();
    await user.click(within(from).getByRole('radio', { name: /Humo karta/ }));
    await user.type(within(form).getByLabelText(uz['tx.amount']), '30000');
    await user.click(within(form).getByRole('radio', { name: U['rec.freq.monthly'] }));
    await user.selectOptions(within(form).getByLabelText(U['rec.dayOfMonth']), '5');
    expect(form).toHaveTextContent(fill('pocket.firstOn', { date: '5-dekabr' }));
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));

    await waitFor(() => expect(mock.find('POST', /\/pocket-money$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/pocket-money$/)[0]!.body).toEqual({
      accountId: humo.id,
      toAccountId: wallet.id,
      amountMinor: 3_000_000,
      frequency: 'monthly',
      dayOfMonth: 5,
      startsOn: TODAY,
      note: '',
    });
    expect((mock.find('POST', /\/pocket-money$/)[0]!.response as { nextDueOn: string }).nextDueOn).toBe('2026-12-05');
    expect(await screen.findByRole('heading', { level: 1, name: U['pocket.title'] })).toBeInTheDocument();
    expect(await screen.findAllByRole('link', { name: fill('pocket.openLabel', { name: 'Sardor' }) })).toHaveLength(2);
  });

  it('weekly: the weekday chosen, an end date, a note', async () => {
    const { user, mock } = await open('/pocket-money/new');
    const form = await screen.findByRole('form', { name: U['pocket.new'] });
    await user.type(within(form).getByLabelText(uz['tx.amount']), '20000');
    await user.click(within(form).getByRole('radio', { name: U['weekday.5'] }));
    await user.type(within(form).getByLabelText(U['pocket.endsOn']), '2026-12-31');
    await user.type(within(form).getByLabelText(U['pocket.note']), 'maktab uchun');
    expect(form).toHaveTextContent(fill('pocket.firstOn', { date: '20-noyabr' }));
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/pocket-money$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/pocket-money$/)[0]!.body).toMatchObject({ frequency: 'weekly', weekday: 5, amountMinor: 2_000_000, endsOn: '2026-12-31', note: 'maktab uchun' });
    expect(mock.find('POST', /\/pocket-money$/)[0]!.body).not.toHaveProperty('dayOfMonth');
  });

  it('the form says what is missing', async () => {
    const { user, mock } = await open('/pocket-money/new');
    const form = await screen.findByRole('form', { name: U['pocket.new'] });
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    expect(await within(form).findByText(uz['tx.err.amountRequired'])).toBeInTheDocument();
    expect(mock.find('POST', /\/pocket-money$/)).toHaveLength(0);
  });

  it('editing sends only what changed; pause and resume', async () => {
    const { user, mock } = await open('/pocket-money');
    await user.click(await ruleRow());
    const form = await screen.findByRole('form', { name: U['pocket.edit'] });
    expect(form).toHaveTextContent(fill('pocket.nextOn', { date: '15-noyabr' }));
    await user.click(within(form).getByRole('button', { name: U['pocket.pause'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/pocket-money\/\d+$/)[0]?.status).toBe(200));
    expect(mock.find('PATCH', /\/pocket-money\/\d+$/)[0]!.body).toEqual({ paused: true });
    expect(await within(form).findByText(U['pocket.pausedHint'])).toBeInTheDocument();
    await user.click(within(form).getByRole('button', { name: U['pocket.resume'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/pocket-money\/\d+$/)[1]?.body).toEqual({ paused: false }));

    const amount = within(form).getByLabelText(uz['tx.amount']);
    await user.clear(amount);
    await user.type(amount, '60000');
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/pocket-money\/\d+$/)[2]?.status).toBe(200));
    expect(mock.find('PATCH', /\/pocket-money\/\d+$/)[2]!.body).toEqual({ amountMinor: 6_000_000 });
  });
});

describe('the mock follows the contract', () => {
  const call = async (fetch: ReturnType<typeof createMockFetch>, method: string, path: string, body?: unknown) => {
    const res = await fetch(new Request(`http://app.test${path}`, { method, headers: { 'Content-Type': 'application/json' }, body: body === undefined ? undefined : JSON.stringify(body) }));
    return { status: res.status, body: (await res.json()) as Record<string, unknown> };
  };
  const household = async (fetch: ReturnType<typeof createMockFetch>) => ((await call(fetch, 'GET', '/api/v1/households')).body.items as { id: number }[])[0]!.id;

  it('a child gets 403; a viewer may read but not pay', async () => {
    const child = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true, role: 'child' });
    expect((await call(child, 'GET', `/api/v1/households/${await household(child)}/pocket-money`)).status).toBe(403);
    const viewer = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true, role: 'viewer' });
    const base = `/api/v1/households/${await household(viewer)}/pocket-money`;
    const list = await call(viewer, 'GET', base);
    expect(list.status).toBe(200);
    const id = (list.body.items as { id: number }[])[0]!.id;
    expect((await call(viewer, 'POST', `${base}/${id}/pay`, { dueOn: TODAY })).status).toBe(403);
    expect((await call(viewer, 'POST', `${base}/${id}/skip`, { dueOn: TODAY })).status).toBe(403);
  });

  it('skipEarlier: never past today, only a date of the schedule; a repeat skips nothing', async () => {
    const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true });
    const base = `/api/v1/households/${await household(fetch)}/pocket-money`;
    vi.setSystemTime(new Date('2026-11-30T07:00:00Z'));
    const rule = ((await call(fetch, 'GET', base)).body.items as { id: number; dueCount: number; latestDueOn: string }[])[0]!;
    expect(rule).toMatchObject({ dueCount: 3, latestDueOn: '2026-11-29' });
    const pay = (body: unknown) => call(fetch, 'POST', `${base}/${rule.id}/pay`, body);
    expect((await pay({ dueOn: '2026-12-06', skipEarlier: true })).body).toMatchObject({ error: { details: { fields: { dueOn: 'out_of_range' } } } });
    expect((await pay({ dueOn: '2026-11-28', skipEarlier: true })).body).toMatchObject({ error: { details: { reason: 'moved' } } });
    expect((await pay({ dueOn: '2026-11-29' })).body).toMatchObject({ error: { details: { reason: 'moved' } } });
    const paid = await pay({ dueOn: '2026-11-29', skipEarlier: true });
    expect(paid).toMatchObject({ status: 201, body: { created: true, skipped: 2 } });
    expect(await pay({ dueOn: '2026-11-29', skipEarlier: true })).toMatchObject({ status: 200, body: { created: false, skipped: 0 } });
  });

  it('a date the rule is no longer on is 409 moved; a grown-up’s wallet is not a child’s', async () => {
    const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true });
    const hid = await household(fetch);
    const base = `/api/v1/households/${hid}/pocket-money`;
    const rule = ((await call(fetch, 'GET', base)).body.items as { id: number; accountId: number }[])[0]!;
    expect((await call(fetch, 'POST', `${base}/${rule.id}/skip`, { dueOn: TODAY })).body.nextDueOn).toBe('2026-11-22');
    const moved = await call(fetch, 'POST', `${base}/${rule.id}/pay`, { dueOn: TODAY });
    expect(moved.status).toBe(409);
    expect(moved.body).toMatchObject({ error: { code: 'conflict', details: { reason: 'moved' } } });
    const accounts = (await call(fetch, 'GET', `/api/v1/households/${hid}/accounts`)).body.items as { id: number; name: string }[];
    const uzcard = accounts.find((a) => a.name === 'Uzcard')!;
    const notChild = await call(fetch, 'POST', base, { accountId: rule.accountId, toAccountId: uzcard.id, amountMinor: 100, frequency: 'weekly', weekday: 1 });
    expect(notChild.status).toBe(422);
    expect(notChild.body).toMatchObject({ error: { code: 'validation_failed', details: { fields: { toAccountId: 'not_child' } } } });
  });
});
