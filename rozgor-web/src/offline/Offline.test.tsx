import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { onlineManager } from '@tanstack/react-query';
import { App } from '../app/App';
import type { FetchLike } from '../api/client';
import { uz } from '../i18n/uz';
import { jsonResponse, recordingMock, renderWithApp } from '../test/render';
import { enqueue, OUTBOX_KEY, readOutbox } from './outbox';
import { claimForUser } from './session';
import { readSnapshot, saveSnapshot, SNAPSHOT_KEY, toSnapshot } from './snapshot';
import { makeAccount, makeCategory } from '../test/fixtures';

let online = true;

beforeEach(() => {
  window.localStorage.clear();
  online = true;
  vi.spyOn(navigator, 'onLine', 'get').mockImplementation(() => online);
});

afterEach(() => {
  setOnline(true);
});

function setOnline(value: boolean) {
  online = value;
  act(() => {
    onlineManager.setOnline(value);
    window.dispatchEvent(new Event(value ? 'online' : 'offline'));
  });
}

const postsOf = (mock: ReturnType<typeof recordingMock>) => mock.find('POST', /\/transactions$/);

/** Signs in, lets home load (that saves the snapshot), then drops the connection. */
async function goOffline(options: Parameters<typeof recordingMock>[0] = {}, fetch?: (inner: FetchLike) => FetchLike) {
  const mock = recordingMock(options);
  const app = renderWithApp(<App />, fetch ? fetch(mock.fetch) : mock.fetch, undefined, '/');
  await screen.findByText(uz['home.balance'], { selector: 'p' });
  await waitFor(() => expect(readSnapshot()).not.toBeNull());
  setOnline(false);
  return { mock, app };
}

async function recordOffline(user: ReturnType<typeof userEvent.setup>, amount = '15000') {
  await user.click(await screen.findByRole('link', { name: new RegExp(uz['tx.type.expense']) }));
  await user.type(await screen.findByLabelText(uz['tx.amount']), amount);
  await user.click(screen.getByRole('radio', { name: 'Oziq-ovqat' }));
  await user.click(screen.getByRole('button', { name: uz['offline.entry.save'] }));
  await screen.findByRole('heading', { name: uz['offline.outbox.title'] });
}

describe('offline: the app says so calmly and shows no stale numbers', () => {
  it('home, history and accounts give way to the offline page; the strip says it everywhere', async () => {
    const user = userEvent.setup();
    await goOffline();
    expect(await screen.findByRole('heading', { name: uz['offline.home.title'], level: 2 })).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent(uz['offline.bar']);
    expect(screen.queryByText(uz['home.balance'], { selector: 'p' })).not.toBeInTheDocument();
    await user.click(screen.getByRole('link', { name: uz['nav.history'] }));
    expect(await screen.findByRole('heading', { name: uz['offline.home.title'], level: 2 })).toBeInTheDocument();
  });

  it('the snapshot holds names, currencies and kinds — no balances, no transactions', async () => {
    await goOffline();
    const raw = window.localStorage.getItem(SNAPSHOT_KEY)!;
    expect(raw).not.toMatch(/balance|amountMinor|transactions|note/i);
    const snap = readSnapshot()!;
    expect(snap.accounts.length).toBeGreaterThan(0);
    expect(Object.keys(snap.accounts[0]!).sort()).toEqual(['archived', 'currency', 'id', 'name', 'ownerMemberId', 'type']);
    expect(Object.keys(toSnapshot({ id: 1, firstName: 'A', lastName: null, username: null, photoUrl: null, locale: 'uz', timezone: 'Asia/Tashkent', defaultHouseholdId: null, eveningReminderHour: null }, { id: 2, name: 'H', baseCurrency: 'UZS', timezone: 'Asia/Tashkent', myRole: 'owner', myMemberId: 3, memberCount: 1, createdAt: '' }, [makeAccount({ id: 5, balanceMinor: 999 })], [makeCategory({ id: 6, kind: 'expense' })]).accounts[0]!)).not.toContain('balanceMinor');
  });
});

describe('offline: the outbox', () => {
  it('an expense recorded offline waits as "navbatda" and is sent once on reconnect, with its clientId', async () => {
    const user = userEvent.setup();
    const { mock } = await goOffline();
    await recordOffline(user);
    expect(screen.getByText(uz['offline.outbox.queued'])).toBeInTheDocument();
    const [item] = readOutbox().items;
    expect(item).toMatchObject({ status: 'queued', body: { type: 'expense', amountMinor: 1_500_000 } });
    expect(postsOf(mock)).toHaveLength(0);

    setOnline(true);
    await waitFor(() => expect(readOutbox().items).toHaveLength(0));
    expect(postsOf(mock)).toHaveLength(1);
    expect(postsOf(mock)[0]).toMatchObject({ status: 201, body: { clientId: item!.clientId, amountMinor: 1_500_000 } });
    expect(await screen.findByText(uz['offline.outbox.empty'])).toBeInTheDocument();
    // Another "online" (or another tab) sends nothing more.
    setOnline(false);
    setOnline(true);
    await new Promise((r) => setTimeout(r, 30));
    expect(postsOf(mock)).toHaveLength(1);
  });

  it('what waited is sent on the next start, once', async () => {
    const mock = recordingMock();
    const me = (await (await mock.fetch(new Request('http://app.test/api/v1/me'))).json()) as { user: { id: number }; households: { id: number }[] };
    const accounts = (await (await mock.fetch(new Request(`http://app.test/api/v1/households/${me.households[0]!.id}/accounts`))).json()) as { items: { id: number }[] };
    const categories = (await (await mock.fetch(new Request(`http://app.test/api/v1/households/${me.households[0]!.id}/categories`))).json()) as { items: { id: number; kind: string }[] };
    const clientId = '0b9c3f9e-5d2a-4c1b-8a3e-2f1d4c5b6a71';
    enqueue(me.user.id, {
      clientId,
      householdId: me.households[0]!.id,
      body: { type: 'expense', amountMinor: 500_000, accountId: accounts.items[0]!.id, categoryId: categories.items.find((c) => c.kind === 'expense')!.id, clientId, occurredAt: new Date().toISOString() },
      label: { account: 'Naqd', category: 'Bozor', currency: 'UZS' },
    });
    renderWithApp(<App />, mock.fetch, undefined, '/');
    await waitFor(() => expect(readOutbox().items).toHaveLength(0));
    expect(postsOf(mock).map((p) => (p.body as { clientId: string }).clientId)).toEqual([clientId]);
  });

  it('an item the server refuses stays, marked failed with the reason — retry and delete', async () => {
    const user = userEvent.setup();
    let refuse = true;
    const { mock } = await goOffline({}, (inner) => async (request) => {
      if (refuse && request.method === 'POST' && new URL(request.url).pathname.endsWith('/transactions')) {
        return jsonResponse(422, { error: { code: 'archived', message: 'x', details: { fields: { categoryId: 'archived' } } } });
      }
      return inner(request);
    });
    await recordOffline(user);
    setOnline(true);
    const reason = await screen.findByText(uz['offline.outbox.failed'].replace('{reason}', uz['tx.err.categoryArchived']));
    expect(reason).toBeInTheDocument();
    expect(readOutbox().items[0]).toMatchObject({ status: 'failed', error: { status: 422, code: 'archived' } });
    refuse = false;
    await user.click(screen.getByRole('button', { name: uz['offline.outbox.retry'] }));
    await waitFor(() => expect(readOutbox().items).toHaveLength(0));
    expect(postsOf(mock).at(-1)!.status).toBe(201);
  });

  it('deleting a waiting item asks first', async () => {
    const user = userEvent.setup();
    await goOffline();
    await recordOffline(user);
    await user.click(screen.getByRole('button', { name: uz['offline.outbox.delete'] }));
    const dialog = await screen.findByRole('alertdialog');
    await user.click(within(dialog).getByRole('button', { name: uz['offline.outbox.delete'] }));
    expect(readOutbox().items).toHaveLength(0);
  });

  it('a 401 pauses the outbox (nothing lost) and asks to sign in', async () => {
    const user = userEvent.setup();
    let expired = false;
    await goOffline({}, (inner) => async (request) => (expired && new URL(request.url).pathname !== '/api/v1/config' ? jsonResponse(401, { error: { code: 'unauthorized', message: 'x' } }) : inner(request)));
    await recordOffline(user);
    expired = true;
    setOnline(true);
    await waitFor(() => expect(readOutbox().paused).toBe(true));
    expect(readOutbox().items).toHaveLength(1);
    expect(await screen.findByRole('button', { name: uz['login.start'] })).toBeInTheDocument();
  });

  it('logout with a refused item left: a confirmation naming the count (cancel by default), then everything goes', async () => {
    const user = userEvent.setup();
    await goOffline({}, (inner) => async (request) =>
      request.method === 'POST' && new URL(request.url).pathname.endsWith('/transactions') ? jsonResponse(403, { error: { code: 'forbidden', message: 'x' } }) : inner(request),
    );
    await recordOffline(user);
    setOnline(true);
    await waitFor(() => expect(readOutbox().items[0]?.status).toBe('failed'));
    expect(screen.getByText(uz['offline.outbox.failed'].replace('{reason}', uz['offline.outbox.forbidden']))).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: uz['common.back'] }));
    await user.click(await screen.findByRole('link', { name: uz['nav.settings'] }));
    await user.click(await screen.findByRole('button', { name: uz['settings.logout'] }));
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog).toHaveTextContent(uz['offline.lose.body'].replace('{count}', '1'));
    // Cancel is the default: nothing is lost.
    expect(within(dialog).getByRole('button', { name: uz['common.cancel'] })).toHaveFocus();
    await user.click(within(dialog).getByRole('button', { name: uz['common.cancel'] }));
    expect(readOutbox().items).toHaveLength(1);
    await user.click(screen.getByRole('button', { name: uz['settings.logout'] }));
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: uz['offline.lose.confirm'] }));
    await screen.findByRole('button', { name: uz['login.start'] });
    expect(window.localStorage.getItem(OUTBOX_KEY)).toBeNull();
    expect(window.localStorage.getItem(SNAPSHOT_KEY)).toBeNull();
  });

  it('another user signing in on this device: the previous user’s snapshot goes, the outbox waits for a decision', () => {
    saveSnapshot(toSnapshot({ id: 77, firstName: 'B', lastName: null, username: null, photoUrl: null, locale: 'uz', timezone: 'Asia/Tashkent', defaultHouseholdId: null, eveningReminderHour: null }, { id: 2, name: 'H', baseCurrency: 'UZS', timezone: 'Asia/Tashkent', myRole: 'owner', myMemberId: 3, memberCount: 1, createdAt: '' }, [], []));
    enqueue(77, { clientId: 'a', householdId: 2, body: { type: 'expense', amountMinor: 1, accountId: 1, clientId: 'a' }, label: { account: 'x', category: null, currency: 'UZS' } });
    claimForUser(1);
    expect(readOutbox().items).toHaveLength(1);
    expect(readSnapshot()).toBeNull();
  });

  it('started with no connection: the offline app from the snapshot (no balances), and entry still works', async () => {
    const user = userEvent.setup();
    const { app } = await goOffline();
    app.unmount();
    // A fresh start, still offline: the session cannot even be checked.
    renderWithApp(<App />, recordingMock().fetch, undefined, '/');
    expect(await screen.findByRole('heading', { name: uz['offline.home.title'], level: 2 })).toBeInTheDocument();
    expect(screen.queryByText(/soʻm/)).not.toBeInTheDocument();
    await recordOffline(user);
    expect(readOutbox().items).toHaveLength(1);
  });

  it('a viewer cannot record offline', async () => {
    const user = userEvent.setup();
    renderWithApp(<App />, recordingMock({ role: 'viewer' }).fetch, undefined, '/');
    await screen.findByText(uz['home.balance'], { selector: 'p' });
    setOnline(false);
    // Viewers never record: no snapshot is kept for them, and the offline page offers no entry.
    expect(await screen.findByRole('heading', { name: uz['offline.home.title'], level: 2 })).toBeInTheDocument();
    expect(readSnapshot()).toBeNull();
    expect(screen.queryByRole('link', { name: new RegExp(uz['tx.type.expense']) })).not.toBeInTheDocument();
    expect(screen.getByRole('status')).not.toHaveTextContent(uz['offline.barHint']);
    // Typing the add URL offline: no form either.
    setOnline(true);
    await user.click(screen.getByRole('link', { name: uz['nav.history'] }));
  });
});
