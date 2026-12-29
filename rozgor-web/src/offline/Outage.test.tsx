/**
 * The server is down while the device is online (a deploy, a switched-off VPS, a lost domain): the app
 * says so, keeps taking plain entries, and comes back by itself.
 */
import { beforeEach, describe, expect, it } from 'vitest';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../app/App';
import { queryKeys } from '../api/queries';
import { uz } from '../i18n/uz';
import { recordingMock, renderWithApp } from '../test/render';
import { readOutbox } from './outbox';
import { checkServer, isServerDown } from './server';
import { readSnapshot } from './snapshot';

beforeEach(() => window.localStorage.clear());

const balance = () => screen.findByText(uz['home.balance'], { selector: 'p' });
const downTitle = () => screen.findByRole('heading', { name: uz['offline.startTitleServer'], level: 2 });

function outageApp() {
  const mock = recordingMock();
  const state = { down: false };
  const fetch: typeof mock.fetch = async (request) =>
    state.down ? new Response('no available server\n', { status: 503, headers: { 'Content-Type': 'text/plain' } }) : mock.fetch(request);
  const open = (route = '/') => renderWithApp(<App />, fetch, undefined, route);
  const posts = () => mock.find('POST', /\/transactions$/);
  /** What the timer does in the app (server.test.ts covers its schedule). */
  const back = async () => {
    state.down = false;
    await act(async () => void (await checkServer()));
  };
  return { mock, state, open, posts, back };
}

/** Signed in here before, so this device has a snapshot. */
async function known() {
  const app = outageApp();
  const first = app.open();
  await balance();
  await waitFor(() => expect(readSnapshot()).not.toBeNull());
  return { ...app, first };
}

async function recordShort(user: ReturnType<typeof userEvent.setup>) {
  await user.type(await screen.findByLabelText(uz['tx.amount']), '15000');
  await user.click(screen.getByRole('radio', { name: 'Oziq-ovqat' }));
  await user.click(screen.getByRole('button', { name: uz['offline.entry.save'] }));
  await screen.findByRole('heading', { name: uz['offline.outbox.title'] });
}

describe('opened during an outage', () => {
  it('names the server, not the internet; an entry waits and is sent once when it is back — no tap', async () => {
    const user = userEvent.setup();
    const { state, first, open, posts, back } = await known();
    first.unmount();
    state.down = true;
    open();
    await downTitle();
    expect(screen.getByRole('status')).toHaveTextContent(uz['offline.barServer']);
    expect(document.body).not.toHaveTextContent(uz['offline.bar']);
    await user.click(screen.getByRole('link', { name: new RegExp(uz['tx.type.expense']) }));
    await recordShort(user);
    expect(readOutbox().items).toHaveLength(1);
    const { clientId } = readOutbox().items[0]!;

    await back();
    await waitFor(() => expect(readOutbox().items).toHaveLength(0));
    expect(posts()).toHaveLength(1);
    expect(posts()[0]).toMatchObject({ status: 201, body: { clientId } });
  });

  it('the home page opens by itself when the server is back', async () => {
    const { state, first, open, back } = await known();
    first.unmount();
    state.down = true;
    open();
    await downTitle();
    await back();
    expect(await balance()).toBeInTheDocument();
    expect(screen.queryByText(uz['offline.barServer'])).not.toBeInTheDocument();
  });

  it('on a device nobody signed in on: a calm explanation that keeps its promise', async () => {
    const { state, open, back } = outageApp();
    state.down = true;
    open();
    expect(await screen.findByRole('heading', { name: uz['offline.startTitleServer'], level: 1 })).toBeInTheDocument();
    expect(screen.getByText(uz['offline.startBodyServer'])).toBeInTheDocument();
    await back();
    expect(await balance()).toBeInTheDocument();
  });
});

describe('the server goes away while the app is open', () => {
  it('the numbers give way to the outage page and return by themselves', async () => {
    const user = userEvent.setup();
    const { state, back } = await known();
    state.down = true;
    await user.click(screen.getByRole('link', { name: uz['nav.history'] }));
    await downTitle();
    await back();
    expect(await screen.findByRole('heading', { name: uz['nav.history'], level: 1 })).toBeInTheDocument();
    expect(isServerDown()).toBe(false);
  });

  it('a form being filled in stays, and saving puts the entry into the outbox at once', async () => {
    const user = userEvent.setup();
    const { state, posts, back } = await known();
    await user.click(screen.getByRole('link', { name: uz['tx.type.expense'] }));
    await user.type(await screen.findByLabelText(uz['tx.amount']), '27000');
    state.down = true;
    await act(async () => void (await checkServer()));
    expect(screen.getByLabelText(uz['tx.amount'])).toHaveDisplayValue(/27\s?000/);
    await user.click(within(screen.getByRole('radiogroup', { name: uz['tx.category'] })).getByRole('radio', { name: 'Oziq-ovqat' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await screen.findByRole('heading', { name: uz['offline.outbox.title'] });
    expect(readOutbox().items).toMatchObject([{ status: 'queued', body: { amountMinor: 2_700_000 } }]);
    await back();
    await waitFor(() => expect(readOutbox().items).toHaveLength(0));
    expect(posts()).toHaveLength(1);
  });

  it('a failed session check in the background does not take the open screen away', async () => {
    const user = userEvent.setup();
    const { state, first } = await known();
    await user.click(screen.getByRole('link', { name: uz['tx.type.expense'] }));
    await user.type(await screen.findByLabelText(uz['tx.amount']), '27000');
    state.down = true;
    await act(async () => void (await first.queryClient.refetchQueries({ queryKey: queryKeys.me })));
    expect(first.queryClient.getQueryState(queryKeys.me)?.status).toBe('error');
    expect(screen.getByLabelText(uz['tx.amount'])).toHaveDisplayValue(/27\s?000/);
  });
});
