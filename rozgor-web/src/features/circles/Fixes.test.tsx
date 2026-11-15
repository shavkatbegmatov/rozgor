import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import type { MockOptions } from '../../api/mock';
import type { Circle, Pot, PotEntryCreate } from '../../api/types';
import { uz } from '../../i18n/uz';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';
import { uzCircle } from './strings';

/**
 * Review fixes over the seeded mock (see Circles.test.tsx for the seed). The closed trip had a
 * fourth household, "Ammamlar", which has since left the circle. `circle: 'two'` makes the parents'
 * household the user's second one (owner), with a transfer from Akamlar awaiting it in the fund.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const U = { ...uz, ...uzCircle };
type Key = keyof typeof U;
const fill = (key: Key, params: Record<string, string | number> = {}) =>
  Object.entries(params).reduce<string>((s, [k, v]) => s.replace(`{${k}}`, String(v)), U[key]);

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

async function open(route: string | ((mock: ReturnType<typeof recordingMock>) => Promise<string>), options: MockOptions = {}, wrap?: (inner: FetchLike) => FetchLike) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  const path = typeof route === 'string' ? route : await route(mock);
  renderWithApp(<App />, wrap ? wrap(mock.fetch) : mock.fetch, undefined, path);
  return { user, mock };
}

const get = async <T,>(mock: ReturnType<typeof recordingMock>, path: string): Promise<T> => (await (await mock.fetch(new Request(`http://app.test${path}`))).json()) as T;

/** `/circles/{id}/pots/{id}` of a pot, by its title (as a bot link would carry). */
const potPath = (title: string, state: 'open' | 'closed' = 'open') => async (mock: ReturnType<typeof recordingMock>) => {
  const circles = await get<{ items: Circle[] }>(mock, '/api/v1/circles');
  const circle = circles.items[0]!;
  const pots = await get<{ items: Pot[] }>(mock, `/api/v1/circles/${circle.id}/pots?state=${state}`);
  return `/circles/${circle.id}/pots/${pots.items.find((p) => p.title === title)!.id}`;
};

const override =
  (method: string, pattern: RegExp, respond: (request: Request, inner: FetchLike) => Response | Promise<Response>) =>
  (inner: FetchLike): FetchLike =>
  async (request) =>
    request.method === method && pattern.test(new URL(request.url).pathname) ? respond(request, inner) : inner(request);

const parentsId = (mock: ReturnType<typeof recordingMock>) =>
  (mock.find('GET', /\/me$/)[0]!.response as { households: { id: number; name: string }[] }).households.find((h) => h.name === 'Ota-onam uyi')!.id;

describe('clientId follows the request, and a replay shows what was saved', () => {
  it('a retry with the same values keeps the key; after an edit the key is new', async () => {
    let failing = true;
    const lost: FetchLike[] = [];
    const flaky = override('POST', /\/entries$/, async (request, inner) => {
      if (failing) {
        failing = false;
        lost.push(inner);
        throw new TypeError('network');
      }
      return inner(request);
    });
    const { user, mock } = await open(potPath('Ukamning toʻyi'), {}, flaky);
    await user.click(await screen.findByRole('link', { name: U['entry.addExpense'] }));
    const form = await screen.findByRole('form', { name: U['entry.newExpense'] });
    const amount = within(form).getByLabelText(U['entry.field.amount']);
    await user.type(amount, '1500000');
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    expect(await within(form).findByRole('alert')).toHaveTextContent(uz['error.network']);
    // The user corrects the amount before trying again: a different request, so a different key.
    await user.clear(amount);
    await user.type(amount, '1600000');
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    await screen.findByRole('heading', { level: 1, name: 'Ukamning toʻyi' });
    const posts = mock.find('POST', /\/entries$/);
    expect(posts).toHaveLength(1);
    expect(posts[0]).toMatchObject({ status: 201, body: { amountMinor: 160_000_000 } });
    expect(lost).toHaveLength(1);
  });

  it('a 200 replay: the pot says what was actually saved, not the form`s values', async () => {
    const replay = override('POST', /\/entries$/, async (request, inner) => {
      // The server had this key saved already, with 1 500 000.
      const body = (await request.clone().json()) as PotEntryCreate;
      const saved = await inner(new Request(request.url, { method: 'POST', headers: request.headers, body: JSON.stringify({ ...body, amountMinor: 150_000_000 }) }));
      return jsonResponse(200, await saved.json());
    });
    const { user } = await open(potPath('Ukamning toʻyi'), {}, replay);
    await user.click(await screen.findByRole('link', { name: U['entry.addExpense'] }));
    const form = await screen.findByRole('form', { name: U['entry.newExpense'] });
    await user.type(within(form).getByLabelText(U['entry.field.amount']), '1600000');
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    const note = await screen.findByText(/avvalroq saqlangan ekan/);
    expect(note).toHaveTextContent('1 500 000 soʻm');
    expect(note).not.toHaveTextContent('1 600 000');
  });
});

describe('circles belong to the user, not to the selected household', () => {
  it('a viewer here but owner elsewhere: Settings, a bot deep link and Home all work', async () => {
    const settings = await open('/settings', { role: 'viewer', circle: 'two' });
    expect(await screen.findByRole('link', { name: uz['settings.circles'] })).toBeInTheDocument();
    void settings;

    document.body.innerHTML = '';
    await open(potPath('Ota-onaga yordam'), { role: 'viewer', circle: 'two' });
    await screen.findByRole('heading', { level: 1, name: 'Ota-onaga yordam' });
    // Only the parents' household is mine there: its position, not "you are not taking part".
    expect(screen.getByRole('region', { name: U['pot.summary'] })).toHaveTextContent(fill('pos.you.minus', { amount: '200 000 soʻm' }));

    document.body.innerHTML = '';
    const home = await open('/', { role: 'viewer', circle: 'two' });
    const pending = (await screen.findByRole('heading', { name: U['home.circle.pendingTitle'] })).closest('section')!;
    // Awaiting the parents' household, while the viewer household is the selected one.
    expect(pending).toHaveTextContent(fill('home.circle.pendingItem', { from: 'Akamlar', to: 'Ota-onam uyi' }));
    expect(pending).not.toHaveTextContent('Karimovlar oilasi');
    void home;
  });

  it('`record` into a household other than the selected one: on create and on confirm', async () => {
    const { user, mock } = await open('/', { circle: 'two' });
    const pending = (await screen.findByRole('heading', { name: U['home.circle.pendingTitle'] })).closest('section')!;
    const item = within(pending)
      .getAllByRole('listitem')
      .find((li) => li.textContent.includes('Ota-onam uyi'))!;
    await user.click(within(item).getByRole('checkbox', { name: new RegExp(U['entry.confirm.record']) }));
    const account = await within(item).findByLabelText(uz['record.accountIn']);
    await waitFor(() => expect((account as HTMLSelectElement).value).not.toBe(''));
    const parents = parentsId(mock);
    const theirs = await get<{ items: { id: number }[] }>(mock, `/api/v1/households/${parents}/accounts`);
    expect(theirs.items.map((a) => a.id)).toContain(Number((account as HTMLSelectElement).value));
    await user.click(within(item).getByRole('button', { name: /^Tasdiqlash/ }));
    await waitFor(() => expect(mock.find('POST', /\/confirm$/)[0]?.status).toBe(200));
    const income = await get<{ items: { type: string; amountMinor: number }[] }>(mock, `/api/v1/households/${parents}/transactions?limit=5`);
    expect(income.items.some((x) => x.type === 'income' && x.amountMinor === 20_000_000)).toBe(true);

    document.body.innerHTML = '';
    const second = await open(potPath('Ukamning toʻyi'), { circle: 'two' });
    await second.user.click(await screen.findByRole('link', { name: U['entry.addExpense'] }));
    const form = await screen.findByRole('form', { name: U['entry.newExpense'] });
    await second.user.click(within(within(form).getByRole('radiogroup', { name: U['entry.field.from'] })).getByRole('radio', { name: 'Ota-onam' }));
    await second.user.type(within(form).getByLabelText(U['entry.field.amount']), '70000');
    await second.user.click(within(form).getByRole('checkbox', { name: new RegExp(U['entry.record']) }));
    const from = await within(form).findByLabelText(uz['record.account']);
    await waitFor(() => expect((from as HTMLSelectElement).value).not.toBe(''));
    await second.user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(second.mock.find('POST', /\/entries$/)[0]?.status).toBe(201));
    const p2 = parentsId(second.mock);
    expect(second.mock.find('POST', /\/entries$/)[0]!.body).toMatchObject({ fromHouseholdId: p2, record: { accountId: Number((from as HTMLSelectElement).value) } });
    const spent = await get<{ items: { type: string; amountMinor: number }[] }>(second.mock, `/api/v1/households/${p2}/transactions?limit=5`);
    expect(spent.items.some((x) => x.type === 'expense' && x.amountMinor === 7_000_000)).toBe(true);
  });
});

describe('one request per decision', () => {
  it('a fast double tap on Tasdiqlash sends one request', async () => {
    const { user, mock } = await open(potPath('Ukamning toʻyi'));
    await screen.findByRole('heading', { level: 1, name: 'Ukamning toʻyi' });
    const accept = await screen.findByRole('button', { name: /^Tasdiqlash/ });
    await user.dblClick(accept);
    await waitFor(() => expect(mock.find('POST', /\/confirm$/)[0]?.status).toBe(200));
    expect(mock.find('POST', /\/confirm$/)).toHaveLength(1);
  });
});

describe('archived circle', () => {
  it('the admin archives it after an explanation; then it is read-only everywhere', async () => {
    const { user, mock } = await open('/circles');
    await user.click(await screen.findByRole('link', { name: /Katta oila/ }));
    await user.click(await screen.findByRole('button', { name: U['circle.archive'] }));
    const dialog = await screen.findByRole('alertdialog', { name: U['circle.archive.title'] });
    expect(dialog).toHaveTextContent(U['circle.archive.body']);
    await user.click(within(dialog).getByRole('button', { name: U['circle.archive'] }));
    expect(await screen.findByText(U['circle.archivedBanner'])).toBeInTheDocument();
    expect(mock.find('PATCH', /\/circles\/\d+$/)[0]!.body).toEqual({ archived: true });
    expect(screen.queryByRole('link', { name: U['pot.new'] })).toBeNull();
    expect(screen.queryByRole('button', { name: U['circle.invite'] })).toBeNull();
    expect(screen.getByRole('button', { name: U['circle.unarchive'] })).toBeInTheDocument();

    await user.click(screen.getByRole('link', { name: /Ota-onaga yordam/ }));
    await screen.findByRole('heading', { level: 1, name: 'Ota-onaga yordam' });
    expect(screen.getByText(U['circle.archivedBanner'])).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: U['entry.addExpense'] })).toBeNull();
    expect(screen.queryByRole('link', { name: U['pot.edit'] })).toBeNull();
    expect(screen.queryByRole('link', { name: /^Pul berishni yozish/ })).toBeNull();
    expect(screen.queryByRole('link', { name: /: tuzatish$/ })).toBeNull();
    expect(screen.queryByRole('button', { name: U['pot.close'] })).toBeNull();
  });

  it('a link to a new entry in an archived circle says the circle is archived, not "reopen the pot"', async () => {
    const archive = (mock: ReturnType<typeof recordingMock>) => async () => {
      const path = await potPath('Ukamning toʻyi')(mock);
      const circleId = path.split('/')[2];
      await mock.fetch(new Request(`http://app.test/api/v1/circles/${circleId}`, { method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ archived: true }) }));
      return `${path}/entries/new?kind=expense`;
    };
    await open((mock) => archive(mock)());
    expect(await screen.findByRole('alert')).toHaveTextContent(U['circle.err.archived']);
  });

  it('an adult (not the admin household`s owner) has no archive action', async () => {
    const { user } = await open('/circles', { role: 'adult' });
    await user.click(await screen.findByRole('link', { name: /Katta oila/ }));
    await screen.findByRole('heading', { level: 1, name: 'Katta oila' });
    expect(screen.queryByRole('button', { name: U['circle.archive'] })).toBeNull();
  });
});

describe('a household that has left the circle', () => {
  it('keeps its label (marked) in an old pot, and is offered nowhere', async () => {
    const { user } = await open(potPath('Samarqandga safar', 'closed'));
    await screen.findByRole('heading', { level: 1, name: 'Samarqandga safar' });
    const departed = fill('circle.departedLabel', { label: 'Ammamlar' });
    expect(screen.getByRole('list', { name: U['pot.positions'] })).toHaveTextContent(departed);
    await waitFor(() => expect(screen.getByRole('list', { name: U['pot.entries'] })).toHaveTextContent(fill('entry.title.expense', { from: departed })));

    await user.click(screen.getByRole('button', { name: U['common.back'] }));
    document.body.innerHTML = '';
    const again = await open('/circles');
    await again.user.click(await screen.findByRole('link', { name: /Katta oila/ }));
    await screen.findByRole('heading', { level: 1, name: 'Katta oila' });
    expect(screen.getByRole('list', { name: U['circle.households'] })).not.toHaveTextContent('Ammamlar');
    await again.user.click(screen.getByRole('link', { name: U['pot.new'] }));
    const form = await screen.findByRole('form', { name: U['pot.newTitle'] });
    expect(within(form).queryByRole('checkbox', { name: /Ammamlar/ })).toBeNull();
  });

  it('reopening the trip it took part in is refused and explained', async () => {
    const { user } = await open(potPath('Samarqandga safar', 'closed'));
    await user.click(await screen.findByRole('button', { name: U['pot.reopen'] }));
    expect(await screen.findByRole('alert')).toHaveTextContent(U['pot.err.reopenLeft']);
  });
});

describe('ids and single items', () => {
  it('non-numeric or missing ids: "not found", no endless loading', async () => {
    for (const path of ['/circles/abc', '/circles/1/pots/x', '/circles/1/pots/2/entries/zz', '/circles/x/pots/new']) {
      document.body.innerHTML = '';
      await open(path);
      expect(await screen.findByText(uz['error.not_found'])).toBeInTheDocument();
    }
    document.body.innerHTML = '';
    const { mock } = await open(async (m) => `${await potPath('Ukamning toʻyi')(m)}/entries/999999`);
    expect(await screen.findByText(uz['error.not_found'])).toBeInTheDocument();
    expect(mock.find('GET', /\/entries\/999999$/)).toHaveLength(1);
  });

  it('the entry edit screen loads that one entry', async () => {
    const { user, mock } = await open(potPath('Ukamning toʻyi'));
    await user.click(await screen.findByRole('link', { name: fill('entry.edit', { title: fill('entry.title.expense', { from: 'Dilnoza va Jasur' }) }) }));
    await screen.findByRole('form', { name: U['entry.editTitle'] });
    expect(mock.find('GET', /\/entries\/\d+$/)).toHaveLength(1);
  });
});
