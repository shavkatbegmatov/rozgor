import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { QueryClient, onlineManager } from '@tanstack/react-query';
import { App } from '../app/App';
import type { Api, FetchLike } from '../api/client';
import { queryKeys } from '../api/queries';
import { uz } from '../i18n/uz';
import { setSelectedHouseholdId } from '../features/households/selection';
import { jsonResponse, recordingMock, renderWithApp } from '../test/render';
import { enqueue, readOutbox, removeItem, updateItem } from './outbox';
import { replayOutbox } from './replay';
import { readSnapshot, sessionMarker, SNAPSHOT_KEY } from './snapshot';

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

async function signedIn(options: Parameters<typeof recordingMock>[0] = {}, wrap?: (inner: FetchLike) => FetchLike) {
  const mock = recordingMock(options);
  const app = renderWithApp(<App />, wrap ? wrap(mock.fetch) : mock.fetch, undefined, '/');
  await screen.findByText(uz['home.balance'], { selector: 'p' });
  await waitFor(() => expect(readSnapshot()).not.toBeNull());
  return { mock, app };
}

async function recordOffline(user: ReturnType<typeof userEvent.setup>, amount = '15000') {
  await user.click(await screen.findByRole('link', { name: new RegExp(uz['tx.type.expense']) }));
  await user.type(await screen.findByLabelText(uz['tx.amount']), amount);
  await user.click(screen.getByRole('radio', { name: 'Oziq-ovqat' }));
  await user.click(screen.getByRole('button', { name: uz['offline.entry.save'] }));
  await screen.findByRole('heading', { name: uz['offline.outbox.title'] });
}

async function toSettingsAndLogout(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole('link', { name: uz['nav.settings'] }));
  await user.click(await screen.findByRole('button', { name: uz['settings.logout'] }));
}

describe('H2 / M2 / M3: logout never loses unsent items silently', () => {
  it('online: queued items are sent first, then the logout goes through without asking', async () => {
    const user = userEvent.setup();
    const { mock } = await signedIn();
    setOnline(false);
    await recordOffline(user);
    // The connection comes back but this tab has not replayed yet (no "online" event reached it).
    online = true;
    act(() => onlineManager.setOnline(true));
    await user.click(screen.getByRole('button', { name: uz['common.back'] }));
    await toSettingsAndLogout(user);
    await screen.findByRole('button', { name: uz['login.start'] });
    expect(postsOf(mock)).toHaveLength(1);
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    expect(readOutbox().items).toEqual([]);
  });

  it('offline: the count is named, and after confirming the user is at the login screen at once', async () => {
    const user = userEvent.setup();
    const { mock } = await signedIn();
    setOnline(false);
    await recordOffline(user);
    await user.click(screen.getByRole('button', { name: uz['common.back'] }));
    await recordOffline(user, '2000');
    await user.click(screen.getByRole('button', { name: uz['common.back'] }));
    await user.click(await screen.findByRole('link', { name: uz['nav.settings'] }));
    await user.click(await screen.findByRole('button', { name: uz['settings.logout'] }));
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog).toHaveTextContent(uz['offline.lose.body'].replace('{count}', '2'));
    await user.click(within(dialog).getByRole('button', { name: uz['offline.lose.confirm'] }));
    // No spinner, no paused mutation: back to the login screen while still offline.
    expect(await screen.findByText(uz['app.tagline'])).toBeInTheDocument();
    expect(readOutbox().items).toEqual([]);
    expect(readSnapshot()).toBeNull();
    expect(sessionMarker()).toBeNull();
    expect(postsOf(mock)).toHaveLength(0);
  });

  it('the app-shell cache survives logout (it holds no user data)', async () => {
    const user = userEvent.setup();
    const deleted = vi.fn(async () => true);
    vi.stubGlobal('caches', { keys: async () => ['rozgor-shell-abc'], delete: deleted, open: async () => ({}) });
    await signedIn();
    await toSettingsAndLogout(user);
    await screen.findByRole('button', { name: uz['login.start'] });
    expect(deleted).not.toHaveBeenCalled();
    vi.unstubAllGlobals();
  });

  it('another user’s unsent items after an expired session: shown with the count; keeping them signs out, wiping needs a confirmation', async () => {
    const user = userEvent.setup();
    enqueue(77, { clientId: 'x1', householdId: 1, body: { type: 'expense', amountMinor: 1, accountId: 1, clientId: 'x1' }, label: { account: 'a', category: null, currency: 'UZS' } });
    enqueue(77, { clientId: 'x2', householdId: 1, body: { type: 'expense', amountMinor: 1, accountId: 1, clientId: 'x2' }, label: { account: 'a', category: null, currency: 'UZS' } });
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/');
    expect(await screen.findByText(uz['offline.foreign.body'].replace('{count}', '2'))).toBeInTheDocument();
    expect(postsOf(mock)).toHaveLength(0);
    await user.click(screen.getByRole('button', { name: uz['offline.foreign.wipe'] }));
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog).toHaveTextContent(uz['offline.lose.body'].replace('{count}', '2'));
    await user.click(within(dialog).getByRole('button', { name: uz['common.cancel'] }));
    expect(readOutbox().items).toHaveLength(2);
    await user.click(screen.getByRole('button', { name: uz['offline.foreign.keep'] }));
    expect(await screen.findByRole('button', { name: uz['login.start'] })).toBeInTheDocument();
    expect(readOutbox().items).toHaveLength(2);
  });

  it('…or, confirmed, they are wiped and the app opens', async () => {
    const user = userEvent.setup();
    enqueue(77, { clientId: 'x1', householdId: 1, body: { type: 'expense', amountMinor: 1, accountId: 1, clientId: 'x1' }, label: { account: 'a', category: null, currency: 'UZS' } });
    renderWithApp(<App />, recordingMock().fetch, undefined, '/');
    await user.click(await screen.findByRole('button', { name: uz['offline.foreign.wipe'] }));
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: uz['offline.lose.confirm'] }));
    expect(await screen.findByText(uz['home.balance'], { selector: 'p' })).toBeInTheDocument();
    expect(readOutbox().items).toEqual([]);
  });
});

describe('M6: the replay round', () => {
  const item = (clientId: string) => ({
    clientId,
    householdId: 1,
    body: { type: 'expense' as const, amountMinor: 100, accountId: 1, categoryId: 2, clientId },
    label: { account: 'a', category: null, currency: 'UZS' },
  });
  function fakeApi(post: (body: { clientId: string }) => Promise<unknown>) {
    const sent: string[] = [];
    const api = {
      client: {
        POST: vi.fn(async (_path: string, init: { body: { clientId: string } }) => {
          sent.push(init.body.clientId);
          return post(init.body);
        }),
      },
    } as unknown as Api;
    return { api, sent };
  }
  const ok = () => ({ response: new Response('{}', { status: 201 }), data: {} });

  it('an item deleted while the round runs is not sent', async () => {
    enqueue(1, item('a'));
    enqueue(1, item('b'));
    let release!: () => void;
    const { api, sent } = fakeApi((body) => (body.clientId === 'a' ? new Promise((r) => (release = () => r(ok()))) : Promise.resolve(ok())));
    const round = replayOutbox(api, new QueryClient(), 1);
    await waitFor(() => expect(sent).toEqual(['a']));
    removeItem('b');
    release();
    await round;
    expect(sent).toEqual(['a']);
    expect(readOutbox().items).toEqual([]);
  });

  it('a retry while a round runs is picked up by that round', async () => {
    enqueue(1, item('a'));
    enqueue(1, item('b'));
    updateItem('a', { status: 'failed', error: { status: 422, code: 'validation_failed' } });
    let release!: () => void;
    const { api, sent } = fakeApi((body) => (body.clientId === 'b' && !release ? new Promise((r) => (release = () => r(ok()))) : Promise.resolve(ok())));
    const qc = new QueryClient();
    const round = replayOutbox(api, qc, 1);
    await waitFor(() => expect(sent).toEqual(['b']));
    updateItem('a', { status: 'queued' });
    void replayOutbox(api, qc, 1);
    release();
    await round;
    expect(sent).toEqual(['b', 'a']);
    expect(readOutbox().items).toEqual([]);
  });

  it('a hanging request times out: the item stays queued and a later round can send it', async () => {
    enqueue(1, item('a'));
    let hang = true;
    const { api, sent } = fakeApi(() => (hang ? new Promise(() => {}) : Promise.resolve(ok())));
    await replayOutbox(api, new QueryClient(), 1, 30);
    expect(readOutbox().items[0]).toMatchObject({ clientId: 'a', status: 'queued' });
    hang = false;
    await replayOutbox(api, new QueryClient(), 1, 30);
    expect(sent).toEqual(['a', 'a']);
    expect(readOutbox().items).toEqual([]);
  });

  it('409 conflict: "already saved differently", with the way to the history — not "not sent"', async () => {
    const user = userEvent.setup();
    await signedIn({}, (inner) => async (request) =>
      request.method === 'POST' && new URL(request.url).pathname.endsWith('/transactions') ? jsonResponse(409, { error: { code: 'conflict', message: 'x' } }) : inner(request),
    );
    setOnline(false);
    await recordOffline(user);
    setOnline(true);
    expect(await screen.findByText(uz['offline.outbox.conflict'])).toBeInTheDocument();
    expect(screen.getByRole('link', { name: uz['offline.outbox.toHistory'] })).toHaveAttribute('href', '/history');
    expect(screen.queryByText(/Yuborilmadi/)).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: uz['offline.outbox.retry'] })).not.toBeInTheDocument();
  });
});

describe('M7: offline entry belongs to one household', () => {
  it('names the household; after switching to one without a snapshot, entry is unavailable (never into the other one)', async () => {
    const user = userEvent.setup();
    const { mock } = await signedIn({ circle: 'two' });
    const me = mock.find('GET', /\/me$/).at(-1)!.response as { households: { id: number; name: string }[] };
    const [first, second] = me.households;
    setOnline(false);
    await user.click(await screen.findByRole('link', { name: new RegExp(uz['tx.type.expense']) }));
    expect(await screen.findByText(uz['offline.entry.for'].replace('{name}', first!.name))).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: uz['common.back'] }));
    act(() => setSelectedHouseholdId(second!.id));
    await user.click(await screen.findByRole('link', { name: uz['nav.home'] }));
    expect(await screen.findByText(uz['offline.home.noSnapshot'])).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: new RegExp(uz['tx.type.expense']) })).not.toBeInTheDocument();
    act(() => setSelectedHouseholdId(first!.id));
  });
});

describe('M10: a role change while the app is open', () => {
  it('the household’s cached data and snapshot go before the child’s app renders', async () => {
    let asChild = false;
    const { mock, app } = await signedIn({}, (inner) => async (request) => {
      const response = await inner(request);
      const path = new URL(request.url).pathname;
      if (!asChild || request.method !== 'GET') return response;
      const data = (await response.clone().json()) as Record<string, unknown>;
      if (path === '/api/v1/me') {
        const households = (data.households as { myRole: string }[]).map((h, i) => (i === 0 ? { ...h, myRole: 'child' } : h));
        return jsonResponse(200, { ...data, households });
      }
      if (/\/households\/\d+$/.test(path)) return jsonResponse(200, { ...data, myRole: 'child' });
      if (/\/accounts$/.test(path)) {
        const me = (await (await inner(new Request(new URL('/api/v1/me', request.url)))).json()) as { households: { myMemberId: number }[] };
        return jsonResponse(200, { items: (data.items as { ownerMemberId: number | null }[]).filter((a) => a.ownerMemberId === me.households[0]!.myMemberId) });
      }
      return response;
    });
    const hid = (mock.find('GET', /\/me$/).at(-1)!.response as { households: { id: number }[] }).households[0]!.id;
    expect(readSnapshot(hid)!.accounts.map((a) => a.name)).toContain('Uzcard');
    asChild = true;
    await act(() => app.queryClient.invalidateQueries({ queryKey: queryKeys.me }));
    expect(await screen.findByRole('link', { name: uz['kids.nav.goal'] })).toBeInTheDocument();
    await waitFor(() => expect(readSnapshot(hid)?.role).toBe('child'));
    expect(readSnapshot(hid)!.accounts.map((a) => a.name)).not.toContain('Uzcard');
  });
});

describe('Low: the offline app', () => {
  it('opens only for the user last signed in, while their session is not known to be gone', async () => {
    const { app } = await signedIn();
    app.unmount();
    window.localStorage.removeItem('rozgor.session');
    setOnline(false);
    renderWithApp(<App />, recordingMock().fetch, undefined, '/');
    expect(await screen.findByText(uz['offline.startBody'])).toBeInTheDocument();
    expect(window.localStorage.getItem(SNAPSHOT_KEY)).not.toBeNull();
  });

  it('a form being typed offline is kept when the connection comes back', async () => {
    const user = userEvent.setup();
    const { app } = await signedIn();
    app.unmount();
    setOnline(false);
    renderWithApp(<App />, recordingMock().fetch, undefined, '/');
    await user.click(await screen.findByRole('link', { name: new RegExp(uz['tx.type.expense']) }));
    const amount = await screen.findByLabelText(uz['tx.amount']);
    await user.type(amount, '7000');
    setOnline(true);
    await new Promise((r) => setTimeout(r, 50));
    expect(screen.getByLabelText(uz['tx.amount'])).toHaveValue('7 000');
  });

  it('a child offline gets both actions', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ role: 'child' });
    renderWithApp(<App />, mock.fetch, undefined, '/');
    await screen.findByRole('link', { name: uz['kids.nav.goal'] });
    await waitFor(() => expect(readSnapshot()).not.toBeNull());
    setOnline(false);
    const page = await screen.findByRole('main');
    expect(await within(page).findByRole('link', { name: new RegExp(uz['offline.entry.spent']) })).toBeInTheDocument();
    await user.click(within(page).getByRole('link', { name: new RegExp(uz['offline.entry.received']) }));
    expect(await screen.findByRole('radio', { name: uz['offline.entry.received'], checked: true })).toBeInTheDocument();
  });
});
