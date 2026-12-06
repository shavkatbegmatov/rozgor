import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import type { MockOptions } from '../../api/mock';
import type { PotEntryCreate } from '../../api/types';
import { uz } from '../../i18n/uz';
import type { Shell } from '../../shell/ShellContext';
import type { TelegramWebApp } from '../../shell/telegram-types';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';
import { uzCircle } from './strings';

/**
 * Circles end to end over the seeded mock (api/mockCircles.ts), the clock fixed to 15 November
 * 2026, 12:00 in Tashkent. The circle "Katta oila": our household "Dilnoza va Jasur" (admin),
 * "Akamlar", "Ota-onam". Open: the wedding (shares 1 : 1 : 2; 24 000 000 soʻm spent; we are owed
 * 4 500 000, Akamlar owe 1 500 000, Ota-onam owe 3 000 000; Akamlar's 1 500 000 to us awaits our
 * decision, Ota-onam's 500 000 was rejected) and the fund kept by Akamlar (we are owed 350 000).
 * Closed: the trip.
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

async function open(route: string, options: MockOptions = {}, wrap?: (inner: FetchLike) => FetchLike, shell?: Shell) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  renderWithApp(<App />, wrap ? wrap(mock.fetch) : mock.fetch, shell, route);
  return { user, mock };
}

const override =
  (method: string, pattern: RegExp, respond: (request: Request) => Response | Promise<Response>) =>
  (inner: FetchLike): FetchLike =>
  async (request) =>
    request.method === method && pattern.test(new URL(request.url).pathname) ? respond(request) : inner(request);

const sectionOf = (title: string) => screen.getByRole('heading', { name: title }).closest('section')!;

async function openCircle(options: MockOptions = {}, wrap?: (inner: FetchLike) => FetchLike, shell?: Shell) {
  const r = await open('/circles', options, wrap, shell);
  await r.user.click(await screen.findByRole('link', { name: /Katta oila/ }));
  await screen.findByRole('heading', { level: 1, name: 'Katta oila' });
  return r;
}

async function openPot(title: string, options: MockOptions = {}, wrap?: (inner: FetchLike) => FetchLike) {
  const r = await openCircle(options, wrap);
  await r.user.click(await screen.findByRole('link', { name: new RegExp(title) }));
  await screen.findByRole('heading', { level: 1, name: title });
  return r;
}

describe('entry points and roles', () => {
  it('owners and adults find the circles (and the gift ledger) in Settings; proxies and viewers find no circles', async () => {
    await open('/settings');
    expect(await screen.findByRole('link', { name: uz['settings.circles'] })).toHaveAttribute('href', '/circles');
    expect(screen.getByRole('link', { name: uz['settings.gifts'] })).toHaveAttribute('href', '/gifts');

    for (const role of ['proxy', 'viewer'] as const) {
      document.body.innerHTML = '';
      const { mock } = await open('/settings', { role });
      expect(await screen.findByRole('link', { name: uz['settings.gifts'] })).toBeInTheDocument();
      expect(screen.queryByRole('link', { name: uz['settings.circles'] })).toBeNull();
      expect(mock.find('GET', /\/circles/)).toHaveLength(0);
    }
  });

  it('a viewer opening a circle link directly gets "no access", and nothing is asked of the server', async () => {
    const { mock } = await open('/circles/1', { role: 'viewer' });
    expect(await screen.findByText(uz['error.forbidden'])).toBeInTheDocument();
    expect(mock.find('GET', /\/circles/)).toHaveLength(0);
  });
});

describe('circles', () => {
  it('lists the circle; inside, the households by their circle label with ours marked', async () => {
    await openCircle();
    expect(screen.getByText(U['circle.youAdmin'])).toBeInTheDocument();
    const households = within(sectionOf(U['circle.households'])).getAllByRole('listitem');
    expect(households.map((li) => li.textContent)).toEqual([
      `Dilnoza va Jasur${U['circle.badge.mine']}${U['circle.badge.admin']}`,
      'Akamlar',
      'Ota-onam',
    ]);
    expect(sectionOf(U['circle.households'])).toHaveTextContent(U['circle.households.footer']);
    // Open pots with my position in words; closed ones are listed separately.
    const pots = within(screen.getByRole('list', { name: U['pot.list'] })).getAllByRole('listitem');
    expect(pots.map((li) => li.textContent)).toEqual([
      expect.stringContaining(fill('pos.you.plus', { amount: '4 500 000 soʻm' }).replace(/ /g, ' ').replace('Sizga ', 'Sizga ').replace(' qaytishi kerak', ' qaytishi kerak')),
      expect.stringContaining('Ota-onaga yordam'),
    ]);
    expect(screen.queryByText('Samarqandga safar')).toBeNull();
  });

  it('creating a circle: the privacy promise is right there, and the new circle opens', async () => {
    const { user, mock } = await open('/circles/new');
    const form = await screen.findByRole('form', { name: U['circle.new'] });
    const privacy = within(form).getByRole('region', { name: U['circle.privacy.title'] });
    expect(privacy).toHaveTextContent(U['circle.privacy.body']);
    await user.click(within(form).getByRole('button', { name: U['circle.create'] }));
    expect(within(form).getByText(U['circle.err.name'])).toBeInTheDocument();
    expect(mock.find('POST', /\/circles$/)).toHaveLength(0);

    await user.type(within(form).getByLabelText(U['circle.field.name']), 'Qudalar');
    await user.type(within(form).getByLabelText(U['circle.field.label']), 'Karimovlar');
    await user.dblClick(within(form).getByRole('button', { name: U['circle.create'] }));
    await screen.findByRole('heading', { level: 1, name: 'Qudalar' });
    const posts = mock.find('POST', /\/circles$/);
    expect(posts).toHaveLength(1);
    expect(posts[0]!.body).toEqual({ name: 'Qudalar', householdId: 100, label: 'Karimovlar' });
  });

  it('the limit of 10 circles is explained', async () => {
    const { user } = await open('/circles/new', {}, override('POST', /\/circles$/, () => jsonResponse(409, { error: { code: 'limit_reached', message: 'x', details: { limit: 'circles', max: 10 } } })));
    await user.type(await screen.findByLabelText(U['circle.field.name']), 'Yana bir');
    await user.click(screen.getByRole('button', { name: U['circle.create'] }));
    expect(await screen.findByRole('alert')).toHaveTextContent(U['circle.err.limit']);
  });

  it('admin: rename the circle, make another household admin; my label edit', async () => {
    const { user, mock } = await openCircle();
    await user.click(screen.getByRole('button', { name: U['circle.rename'] }));
    const sheet = await screen.findByRole('dialog', { name: U['circle.rename'] });
    const name = within(sheet).getByLabelText(U['circle.field.name']);
    await user.clear(name);
    await user.type(name, 'Bizning oila');
    await user.click(within(sheet).getByRole('button', { name: uz['common.save'] }));
    await screen.findByRole('heading', { level: 1, name: 'Bizning oila' });
    expect(mock.find('PATCH', /\/circles\/\d+$/)[0]!.body).toEqual({ name: 'Bizning oila' });

    await user.click(screen.getByRole('button', { name: fill('circle.hh.actions', { label: 'Akamlar' }) }));
    const akamlar = await screen.findByRole('dialog', { name: 'Akamlar' });
    await user.click(within(akamlar).getByRole('button', { name: U['circle.hh.makeAdmin'] }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(mock.find('PATCH', /\/households\/9001$/)[0]).toMatchObject({ body: { isAdmin: true }, status: 200 });
    expect(within(sectionOf(U['circle.households'])).getAllByRole('listitem')[1]).toHaveTextContent(`Akamlar${U['circle.badge.admin']}`);
  });

  it('an adult (not the admin household`s owner) gets no admin actions at all', async () => {
    await openCircle({ role: 'adult' });
    expect(screen.queryByRole('button', { name: U['circle.rename'] })).toBeNull();
    expect(screen.queryByRole('button', { name: U['circle.invite'] })).toBeNull();
    expect(screen.queryByRole('button', { name: /amallar$/ })).toBeNull();
    // Still acts in pots for the household.
    expect(screen.getByRole('link', { name: U['pot.new'] })).toBeInTheDocument();
  });

  it('invite: what the invited household will see, then the link once — copy or share to Telegram', async () => {
    const openTelegramLink = vi.fn();
    const shell: Shell = {
      kind: 'telegram',
      webApp: { openTelegramLink, isVersionAtLeast: () => true, BackButton: { show() {}, hide() {}, onClick() {}, offClick() {} } } as unknown as TelegramWebApp,
      haptic: () => {},
    };
    const { user, mock } = await openCircle({}, undefined, shell);
    await user.click(screen.getByRole('button', { name: U['circle.invite'] }));
    const sheet = await screen.findByRole('dialog', { name: U['circle.invite'] });
    expect(within(sheet).getByRole('region', { name: U['circle.privacy.title'] })).toHaveTextContent(U['circle.invite.privacy']);
    await user.selectOptions(within(sheet).getByLabelText(U['circle.invite.maxUses']), '2');
    await user.click(within(sheet).getByRole('button', { name: uz['invite.createSubmit'] }));
    const ready = await screen.findByRole('dialog', { name: uz['invite.readyTitle'] });
    const link = within(ready).getByTestId('circle-invite-link').textContent;
    expect(link).toMatch(/^https:\/\/t\.me\/rozgor_dev_bot\?start=circle_/);
    expect(mock.find('POST', /\/invites$/)[0]!.body).toEqual({ expiresInHours: 72, maxUses: 2 });
    await user.click(within(ready).getByRole('button', { name: uz['invite.share'] }));
    expect(openTelegramLink).toHaveBeenCalledWith(expect.stringContaining(encodeURIComponent(link)));
    await user.click(within(ready).getByRole('button', { name: uz['common.close'] }));
    // The live invite is listed (without its link) and can be revoked.
    await waitFor(() => expect(sectionOf(U['circle.invites.active'])).toHaveTextContent('0/2'));
  });

  it('leaving: the last admin cannot; removing a household of an open gap is explained (that reason first)', async () => {
    const { user } = await openCircle();
    await user.click(screen.getByRole('button', { name: fill('circle.hh.actions', { label: 'Dilnoza va Jasur' }) }));
    await user.click(within(await screen.findByRole('dialog', { name: 'Dilnoza va Jasur' })).getByRole('button', { name: U['circle.hh.leave'] }));
    const confirm = await screen.findByRole('alertdialog', { name: U['circle.leave.title'] });
    await user.click(within(confirm).getByRole('button', { name: U['circle.hh.leave'] }));
    expect(await within(confirm).findByRole('alert')).toHaveTextContent(U['circle.err.lastAdmin']);
    await user.click(within(confirm).getByRole('button', { name: uz['common.cancel'] }));
    await user.click(within(await screen.findByRole('dialog', { name: 'Dilnoza va Jasur' })).getByRole('button', { name: uz['common.close'] }));

    await user.click(screen.getByRole('button', { name: fill('circle.hh.actions', { label: 'Akamlar' }) }));
    await user.click(within(await screen.findByRole('dialog', { name: 'Akamlar' })).getByRole('button', { name: U['circle.hh.remove'] }));
    const remove = await screen.findByRole('alertdialog', { name: U['circle.remove.title'] });
    await user.click(within(remove).getByRole('button', { name: U['circle.hh.remove'] }));
    expect(await within(remove).findByRole('alert')).toHaveTextContent(U['circle.err.gap']);
  });

  it('each reason a household cannot leave yet has its own explanation', async () => {
    for (const [reason, key] of [
      ['has_entries', 'circle.err.hasEntries'],
      ['custodian', 'circle.err.custodian'],
      ['gap', 'circle.err.gap'],
      ['open_position', 'circle.err.openPosition'],
      ['unconfirmed_transfers', 'circle.err.unconfirmed'],
    ] as const) {
      document.body.innerHTML = '';
      const { user } = await openCircle({}, override('DELETE', /\/households\/\d+$/, () => jsonResponse(409, { error: { code: 'conflict', message: 'x', details: { reason } } })));
      await user.click(screen.getByRole('button', { name: fill('circle.hh.actions', { label: 'Ota-onam' }) }));
      await user.click(within(await screen.findByRole('dialog', { name: 'Ota-onam' })).getByRole('button', { name: U['circle.hh.remove'] }));
      const dialog = await screen.findByRole('alertdialog', { name: U['circle.remove.title'] });
      await user.click(within(dialog).getByRole('button', { name: U['circle.hh.remove'] }));
      expect(await within(dialog).findByRole('alert')).toHaveTextContent(U[key]);
    }
  });

  it('leaving with my only household: back to the list, where the circle is gone', async () => {
    const pass = (inner: FetchLike): FetchLike => {
      let left = false;
      return async (request) => {
        const path = new URL(request.url).pathname;
        if (request.method === 'DELETE' && /\/households\/100$/.test(path)) {
          left = true;
          return new Response(null, { status: 204 });
        }
        if (left && request.method === 'GET' && path === '/api/v1/circles') return jsonResponse(200, { items: [] });
        return inner(request);
      };
    };
    const { user } = await openCircle({}, pass);
    await user.click(screen.getByRole('button', { name: fill('circle.hh.actions', { label: 'Dilnoza va Jasur' }) }));
    await user.click(within(await screen.findByRole('dialog', { name: 'Dilnoza va Jasur' })).getByRole('button', { name: U['circle.hh.leave'] }));
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: U['circle.hh.leave'] }));
    expect(await screen.findByRole('heading', { name: U['circle.empty.title'] })).toBeInTheDocument();
  });
});

describe('pots', () => {
  it('the wedding: positions in words, the suggested transfers, entries with their status', async () => {
    await openPot('Ukamning toʻyi');
    const summary = screen.getByRole('region', { name: U['pot.summary'] });
    expect(summary).toHaveTextContent(fill('pot.total', { amount: '24 000 000 soʻm' }));
    expect(summary).toHaveTextContent(fill('pos.you.plus', { amount: '4 500 000 soʻm' }));
    const positions = within(screen.getByRole('list', { name: U['pot.positions'] })).getAllByRole('listitem');
    expect(positions[0]).toHaveTextContent(fill('pos.you.plus', { amount: '4 500 000 soʻm' }));
    expect(positions[0]).toHaveTextContent(fill('pot.balanceDetail', { paid: '12 000 000 soʻm', share: '6 000 000 soʻm' }));
    expect(positions[1]).toHaveTextContent(fill('pos.other.minus', { label: 'Akamlar', amount: '1 500 000 soʻm' }));
    expect(positions[2]).toHaveTextContent(fill('pos.other.minus', { label: 'Ota-onam', amount: '3 000 000 soʻm' }));
    const settlements = within(screen.getByRole('list', { name: U['pot.settlements'] })).getAllByRole('listitem');
    expect(settlements).toHaveLength(2);
    expect(settlements[0]!.textContent.replace(/\s/g, '')).toBe('Ota-onamDilnozavaJasur3000000soʻm');
    expect(settlements[1]!.textContent.replace(/\s/g, '')).toBe('AkamlarDilnozavaJasur1500000soʻm');
    // We are owed: nothing for us to transfer.
    expect(screen.queryByRole('link', { name: /^Pul berishni yozish/ })).toBeNull();
    const entries = screen.getByRole('list', { name: U['pot.entries'] });
    const pending = (await within(entries).findAllByRole('listitem')).find((li) => li.dataset.status === 'pending')!;
    expect(pending).toHaveTextContent(fill('entry.title.transfer', { from: 'Akamlar', to: 'Dilnoza va Jasur' }));
    expect(pending).toHaveTextContent(U['entry.status.pending']);
    expect(within(pending).getByRole('button', { name: /^Tasdiqlash/ })).toBeInTheDocument();
    const rejected = within(entries).getAllByRole('listitem').find((li) => li.dataset.status === 'rejected')!;
    expect(rejected).toHaveTextContent(U['entry.status.rejected']);
    expect(within(rejected).queryByRole('button')).toBeNull();
  });

  it('confirming a transfer to us, also as income in our household', async () => {
    const { user, mock } = await openPot('Ukamning toʻyi');
    const pending = (await within(screen.getByRole('list', { name: U['pot.entries'] })).findAllByRole('listitem')).find((li) => li.dataset.status === 'pending')!;
    await user.click(within(pending).getByRole('checkbox', { name: new RegExp(U['entry.confirm.record']) }));
    const account = await within(pending).findByLabelText(uz['record.accountIn']);
    await waitFor(() => expect((account as HTMLSelectElement).value).not.toBe(''));
    const category = within(pending).getByLabelText<HTMLSelectElement>(uz['record.category']);
    expect(category.selectedOptions[0]!.textContent).toBe('Boshqa daromad');
    await user.click(within(pending).getByRole('button', { name: /^Tasdiqlash/ }));
    await waitFor(() => expect(mock.find('POST', /\/confirm$/)[0]?.status).toBe(200));
    expect(mock.find('POST', /\/confirm$/)[0]!.body).toEqual({
      accept: true,
      updatedAt: NOW.toISOString(),
      record: { accountId: Number((account as HTMLSelectElement).value), categoryId: Number(category.value) },
    });
    await waitFor(() => expect(within(screen.getByRole('list', { name: U['pot.entries'] })).getByText(U['entry.status.confirmed'])).toBeInTheDocument());
    // The income was written into our own ledger in the same request.
    const page = (await (await mock.fetch(new Request('http://app.test/api/v1/households/100/transactions?limit=50'))).json()) as { items: { type: string; amountMinor: number; accountId: number; categoryId: number; note: string }[] };
    expect(page.items.filter((x) => x.note === 'kartaga')).toEqual([
      expect.objectContaining({ type: 'income', amountMinor: 150_000_000, accountId: Number((account as HTMLSelectElement).value), categoryId: Number(category.value) }),
    ]);
  });

  it('rejecting asks first, says a rejected transfer does not count, and sends no record', async () => {
    const { user, mock } = await openPot('Ukamning toʻyi');
    const pending = (await within(screen.getByRole('list', { name: U['pot.entries'] })).findAllByRole('listitem')).find((li) => li.dataset.status === 'pending')!;
    await user.click(within(pending).getByRole('checkbox', { name: new RegExp(U['entry.confirm.record']) }));
    await user.click(within(pending).getByRole('button', { name: /^Rad etish/ }));
    const dialog = await screen.findByRole('alertdialog', { name: U['entry.reject.title'] });
    expect(dialog).toHaveTextContent(fill('entry.reject.body', { from: 'Akamlar' }));
    await user.click(within(dialog).getByRole('button', { name: uz['confirm.reject'] }));
    await waitFor(() => expect(mock.find('POST', /\/confirm$/)[0]?.status).toBe(200));
    // Never `record` with a rejection (contract: 422), even with the box ticked.
    expect(mock.find('POST', /\/confirm$/)[0]!.body).toEqual({ accept: false, updatedAt: NOW.toISOString() });
    // Positions without it: we are owed 6 000 000 again, Akamlar owe 3 000 000.
    await waitFor(() => expect(screen.getByRole('region', { name: U['pot.summary'] })).toHaveTextContent(fill('pos.you.plus', { amount: '6 000 000 soʻm' })));
  });

  it('the entry changed since it was shown (409): says so and shows it afresh', async () => {
    // The sender corrected the amount meanwhile: the server compares the `updatedAt` we saw.
    let edited = false;
    const stale = (inner: FetchLike): FetchLike => async (request) => {
      const path = new URL(request.url).pathname;
      if (request.method === 'POST' && /\/confirm$/.test(path) && !edited) {
        edited = true;
        const body = (await request.clone().json()) as { updatedAt: string };
        expect(body.updatedAt).toBe(NOW.toISOString());
        return jsonResponse(409, { error: { code: 'conflict', message: 'x' } });
      }
      return inner(request);
    };
    const { user, mock } = await openPot('Ukamning toʻyi', {}, stale);
    const entriesBefore = mock.find('GET', /\/entries$/).length;
    const pending = (await within(screen.getByRole('list', { name: U['pot.entries'] })).findAllByRole('listitem')).find((li) => li.dataset.status === 'pending')!;
    await user.click(within(pending).getByRole('button', { name: /^Tasdiqlash/ }));
    expect(await screen.findByRole('alert')).toHaveTextContent(U['entry.err.changed']);
    await waitFor(() => expect(mock.find('GET', /\/entries$/).length).toBeGreaterThan(entriesBefore));
    // Looked at again, it can still be decided.
    await user.click(within(screen.getAllByRole('listitem').find((li) => li.dataset.status === 'pending')!).getByRole('button', { name: /^Tasdiqlash/ }));
    await waitFor(() => expect(mock.find('POST', /\/confirm$/).at(-1)?.status).toBe(200));
  });

  it('reopening a pot whose household has left the circle (409) is explained', async () => {
    const { user } = await openCircle({}, override('PATCH', /\/pots\/\d+$/, () => jsonResponse(409, { error: { code: 'conflict', message: 'x' } })));
    await user.click(screen.getByRole('button', { name: U['pot.showClosed'] }));
    await user.click(within(await screen.findByRole('list', { name: U['pot.showClosed'] })).getByRole('link', { name: /Samarqandga safar/ }));
    await user.click(await screen.findByRole('button', { name: U['pot.reopen'] }));
    expect(await screen.findByRole('alert')).toHaveTextContent(U['pot.err.reopenLeft']);
  });

  it('recording an expense for our household, also into our ledger — one request however many taps', async () => {
    const { user, mock } = await openPot('Ukamning toʻyi');
    await user.click(screen.getByRole('link', { name: U['entry.addExpense'] }));
    const form = await screen.findByRole('form', { name: U['entry.newExpense'] });
    // One household of mine in this pot: no "on behalf of" choice.
    expect(within(form).queryByRole('radiogroup', { name: U['entry.field.from'] })).toBeNull();
    await user.type(within(form).getByLabelText(U['entry.field.amount']), '850000');
    await user.type(within(form).getByLabelText(U['entry.field.note']), 'sarpo');
    await user.click(within(form).getByRole('checkbox', { name: new RegExp(U['entry.record']) }));
    const account = await within(form).findByLabelText(uz['record.account']);
    await waitFor(() => expect((account as HTMLSelectElement).value).not.toBe(''));
    const category = within(form).getByLabelText<HTMLSelectElement>(uz['record.category']);
    expect(category.selectedOptions[0]!.textContent).toBe('Toʻy va marosimlar');
    await user.selectOptions(account, within(account).getByRole('option', { name: /^Humo karta/ }));
    const save = within(form).getByRole('button', { name: uz['common.save'] });
    await user.click(save);
    await user.click(save).catch(() => undefined);
    await screen.findByRole('heading', { level: 1, name: 'Ukamning toʻyi' });
    const posts = mock.find('POST', /\/entries$/);
    expect(posts).toHaveLength(1);
    const body = posts[0]!.body as PotEntryCreate;
    expect(body).toMatchObject({ kind: 'expense', fromHouseholdId: 100, amountMinor: 85_000_000, note: 'sarpo', occurredOn: '2026-11-15', record: { accountId: Number((account as HTMLSelectElement).value), categoryId: Number(category.value) } });
    expect(body.clientId).toMatch(/^[0-9a-f-]{36}$/);
    expect(body).not.toHaveProperty('toHouseholdId');
    await waitFor(() => expect(screen.getByRole('region', { name: U['pot.summary'] })).toHaveTextContent(fill('pot.total', { amount: '24 850 000 soʻm' })));
  });

  it('a retry after a lost answer reuses the same clientId', async () => {
    let first = true;
    const flaky = (inner: FetchLike): FetchLike => async (request) => {
      if (request.method === 'POST' && /\/entries$/.test(new URL(request.url).pathname) && first) {
        first = false;
        await inner(request.clone());
        throw new TypeError('network');
      }
      return inner(request);
    };
    const { user, mock } = await openPot('Ota-onaga yordam', {}, flaky);
    await user.click(screen.getByRole('link', { name: U['entry.addTransfer'] }));
    const form = await screen.findByRole('form', { name: U['entry.newTransfer'] });
    // A fund: the keeper is the default receiver.
    expect(within(form).getByRole('radio', { name: 'Akamlar' })).toHaveAttribute('aria-checked', 'true');
    expect(within(form).getByText(fill('entry.fundHint', { label: 'Akamlar' }))).toBeInTheDocument();
    await user.type(within(form).getByLabelText(U['entry.field.amount']), '500000');
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    expect(await within(form).findByRole('alert')).toHaveTextContent(uz['error.network']);
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    await screen.findByRole('heading', { level: 1, name: 'Ota-onaga yordam' });
    const posts = mock.find('POST', /\/entries$/);
    expect(posts).toHaveLength(2);
    expect((posts[0]!.body as PotEntryCreate).clientId).toBe((posts[1]!.body as PotEntryCreate).clientId);
    expect(posts.map((p) => p.status)).toEqual([201, 200]);
    expect(posts[1]!.body).toMatchObject({ kind: 'transfer', fromHouseholdId: 100, toHouseholdId: 9001, amountMinor: 50_000_000 });
  });

  it('a closed pot on the server: the entry form says why it cannot save', async () => {
    const { user } = await openPot('Ukamning toʻyi', {}, override('POST', /\/entries$/, () => jsonResponse(422, { error: { code: 'archived', message: 'x', details: { fields: { potId: 'closed' } } } })));
    await user.click(screen.getByRole('link', { name: U['entry.addExpense'] }));
    const form = await screen.findByRole('form', { name: U['entry.newExpense'] });
    await user.type(within(form).getByLabelText(U['entry.field.amount']), '1000');
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    expect(await within(form).findByRole('alert')).toHaveTextContent(U['pot.err.closed']);
  });

  it('editing our entry; deleting it asks first', async () => {
    const { user, mock } = await openPot('Ukamning toʻyi');
    await user.click(screen.getByRole('link', { name: fill('entry.edit', { title: fill('entry.title.expense', { from: 'Dilnoza va Jasur' }) }) }));
    const form = await screen.findByRole('form', { name: U['entry.editTitle'] });
    expect(form).toHaveTextContent(U['entry.editHint']);
    const amount = within(form).getByLabelText(U['entry.field.amount']);
    await user.clear(amount);
    await user.type(amount, '11000000');
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    await screen.findByRole('heading', { level: 1, name: 'Ukamning toʻyi' });
    expect(mock.find('PATCH', /\/entries\/\d+$/)[0]).toMatchObject({ body: { amountMinor: 1_100_000_000 }, status: 200 });

    await user.click(screen.getByRole('link', { name: fill('entry.edit', { title: fill('entry.title.expense', { from: 'Dilnoza va Jasur' }) }) }));
    await user.click(within(await screen.findByRole('form', { name: U['entry.editTitle'] })).getByRole('button', { name: U['entry.delete'] }));
    const dialog = await screen.findByRole('alertdialog', { name: U['entry.delete.title'] });
    await user.click(within(dialog).getByRole('button', { name: U['entry.delete'] }));
    await screen.findByRole('heading', { level: 1, name: 'Ukamning toʻyi' });
    expect(mock.find('DELETE', /\/entries\/\d+$/)[0]!.status).toBe(204);
  });

  it('closing a pot: confirmed first; a closed pot is read-only, and can be reopened', async () => {
    const { user, mock } = await openPot('Ukamning toʻyi');
    await user.click(screen.getByRole('button', { name: U['pot.close'] }));
    const dialog = await screen.findByRole('alertdialog', { name: U['pot.close.title'] });
    expect(dialog).toHaveTextContent(U['pot.close.unsettled']);
    await user.click(within(dialog).getByRole('button', { name: U['pot.close'] }));
    await screen.findByText(U['pot.closedBanner']);
    expect(mock.find('PATCH', /\/pots\/\d+$/)[0]!.body).toEqual({ closed: true });
    expect(screen.queryByRole('link', { name: U['entry.addExpense'] })).toBeNull();
    expect(screen.queryByRole('link', { name: U['pot.edit'] })).toBeNull();
    expect(screen.queryByRole('link', { name: /: tuzatish$/ })).toBeNull();
    // A pending transfer can still be decided in a closed pot (contract header).
    expect(screen.getByRole('button', { name: /^Tasdiqlash/ })).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: U['pot.reopen'] }));
    expect(await screen.findByRole('link', { name: U['entry.addExpense'] })).toBeInTheDocument();
    expect(mock.find('PATCH', /\/pots\/\d+$/)[1]!.body).toEqual({ closed: false });
  });

  it('closed pots are listed separately and open read-only', async () => {
    const { user } = await openCircle();
    await user.click(screen.getByRole('button', { name: U['pot.showClosed'] }));
    const closed = await screen.findByRole('list', { name: U['pot.showClosed'] });
    await user.click(within(closed).getByRole('link', { name: /Samarqandga safar/ }));
    await screen.findByRole('heading', { level: 1, name: 'Samarqandga safar' });
    expect(screen.getByText(U['pot.closedBanner'])).toBeInTheDocument();
    expect(screen.getByRole('region', { name: U['pot.summary'] })).toHaveTextContent(U['pos.zero']);
    expect(screen.queryByRole('link', { name: U['entry.addExpense'] })).toBeNull();
    expect(screen.getByRole('button', { name: U['pot.reopen'] })).toBeInTheDocument();
  });

  it('the fund: who keeps the money and each household`s monthly contribution', async () => {
    await openPot('Ota-onaga yordam');
    const summary = screen.getByRole('region', { name: U['pot.summary'] });
    expect(summary).toHaveTextContent(fill('pos.you.plus', { amount: '350 000 soʻm' }));
    expect(summary).toHaveTextContent(fill('pot.custodian', { label: 'Akamlar' }));
    expect(summary).toHaveTextContent(fill('pot.monthlyFor', { label: 'Dilnoza va Jasur', amount: '500 000 soʻm' }));
    expect(summary).not.toHaveTextContent('Ota-onam: oyiga');
  });
});

/** `circle: 'two'`: the parents' household is the user's second household. */
const parentsId = (mock: ReturnType<typeof recordingMock>) =>
  (mock.find('GET', /\/me$/)[0]!.response as { households: { id: number; name: string }[] }).households.find((h) => h.name === 'Ota-onam uyi')!.id;

describe('acting for two households in the same pot', () => {
  it('each of my households is worded by name, and a suggested settlement becomes a prefilled transfer', async () => {
    const { user, mock } = await openPot('Ukamning toʻyi', { circle: 'two' });
    const summary = screen.getByRole('region', { name: U['pot.summary'] });
    expect(summary).toHaveTextContent(fill('pos.mine.plus', { label: 'Dilnoza va Jasur', amount: '4 500 000 soʻm' }));
    expect(summary).toHaveTextContent(fill('pos.mine.minus', { label: 'Ota-onam', amount: '3 000 000 soʻm' }));
    const settle = screen.getByRole('link', { name: /^Pul berishni yozish: Ota-onam → Dilnoza va Jasur, 3.000.000.soʻm$/ });
    await user.click(settle);
    const form = await screen.findByRole('form', { name: U['entry.newTransfer'] });
    expect(within(form).getByRole('radiogroup', { name: U['entry.field.kind'] })).toBeInTheDocument();
    expect(within(within(form).getByRole('radiogroup', { name: U['entry.field.from'] })).getByRole('radio', { name: 'Ota-onam' })).toHaveAttribute('aria-checked', 'true');
    expect(within(within(form).getByRole('radiogroup', { name: U['entry.field.to'] })).getByRole('radio', { name: 'Dilnoza va Jasur' })).toHaveAttribute('aria-checked', 'true');
    expect(within(form).getByLabelText(U['entry.field.amount'])).toHaveValue('3 000 000');
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    await screen.findByRole('heading', { level: 1, name: 'Ukamning toʻyi' });
    expect(mock.find('POST', /\/entries$/)[0]!.body).toMatchObject({ kind: 'transfer', fromHouseholdId: parentsId(mock), toHouseholdId: 100, amountMinor: 300_000_000 });
  });

  it('the expense form offers which household it is for', async () => {
    const { user, mock } = await openPot('Ukamning toʻyi', { circle: 'two' });
    await user.click(screen.getByRole('link', { name: U['entry.addExpense'] }));
    const form = await screen.findByRole('form', { name: U['entry.newExpense'] });
    const from = within(form).getByRole('radiogroup', { name: U['entry.field.from'] });
    expect(within(from).getByRole('radio', { name: 'Dilnoza va Jasur' })).toHaveAttribute('aria-checked', 'true');
    await user.click(within(from).getByRole('radio', { name: 'Ota-onam' }));
    await user.type(within(form).getByLabelText(U['entry.field.amount']), '200000');
    expect(within(form).getByRole('checkbox', { name: new RegExp(fill('entry.recordHint', { label: 'Ota-onam' })) })).toBeInTheDocument();
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    await screen.findByRole('heading', { level: 1, name: 'Ukamning toʻyi' });
    expect(mock.find('POST', /\/entries$/)[0]!.body).toMatchObject({ kind: 'expense', fromHouseholdId: parentsId(mock), amountMinor: 20_000_000 });
  });
});

describe('pot form', () => {
  it('an event with unequal shares and a household that only keeps money', async () => {
    const { user, mock } = await openCircle();
    await user.click(screen.getByRole('link', { name: U['pot.new'] }));
    const form = await screen.findByRole('form', { name: U['pot.newTitle'] });
    expect(within(form).queryByLabelText(U['pot.field.custodian'])).toBeNull();
    expect(within(form).queryByLabelText(U['pot.field.monthly'])).toBeNull();
    await user.type(within(form).getByLabelText(U['pot.field.title']), 'Buvijonning maʼrakasi');
    expect(within(form).queryByRole('button', { name: fill('pot.share.more', { label: 'Ota-onam' }) })).toBeNull();
    await user.click(within(form).getByRole('checkbox', { name: new RegExp(U['pot.field.unequal']) }));
    await user.click(within(form).getByRole('button', { name: fill('pot.share.more', { label: 'Ota-onam' }) }));
    await user.click(within(form).getByRole('button', { name: fill('pot.share.less', { label: 'Akamlar' }) }));
    expect(within(form).getByText(U['pot.share.zero'])).toBeInTheDocument();
    await user.click(within(form).getByRole('button', { name: U['pot.create'] }));
    await screen.findByRole('heading', { level: 1, name: 'Buvijonning maʼrakasi' });
    const body = mock.find('POST', /\/pots$/)[0]!.body;
    expect(body).toEqual({
      kind: 'event',
      title: 'Buvijonning maʼrakasi',
      householdId: 100,
      currency: 'UZS',
      startsOn: '2026-11-15',
      members: [
        { householdId: 100, weight: 1 },
        { householdId: 9001, weight: 0 },
        { householdId: 9002, weight: 2 },
      ],
    });
    expect(screen.getByRole('region', { name: U['pot.summary'] })).toHaveTextContent(U['pos.zero']);
  });

  it('a fund: keeper and monthly contribution; one household alone is not enough', async () => {
    const { user, mock } = await openCircle();
    await user.click(screen.getByRole('link', { name: U['pot.new'] }));
    const form = await screen.findByRole('form', { name: U['pot.newTitle'] });
    await user.click(within(form).getByRole('radio', { name: new RegExp(`^${U['pot.kind.fund']}`) }));
    await user.type(within(form).getByLabelText(U['pot.field.title']), 'Uy taʼmiri');
    await user.selectOptions(within(form).getByLabelText(U['pot.field.custodian']), 'Ota-onam');
    await user.type(within(form).getByLabelText(U['pot.field.monthly']), '300000');
    await user.click(within(form).getByRole('checkbox', { name: 'Akamlar' }));
    await user.click(within(form).getByRole('checkbox', { name: 'Ota-onam' }));
    await user.click(within(form).getByRole('button', { name: U['pot.create'] }));
    expect(within(form).getByText(U['pot.err.members'])).toBeInTheDocument();
    expect(mock.find('POST', /\/pots$/)).toHaveLength(0);
    await user.click(within(form).getByRole('checkbox', { name: 'Ota-onam' }));
    await user.selectOptions(within(form).getByLabelText(U['pot.field.custodian']), 'Ota-onam');
    await user.click(within(form).getByRole('button', { name: U['pot.create'] }));
    await screen.findByRole('heading', { level: 1, name: 'Uy taʼmiri' });
    expect(mock.find('POST', /\/pots$/)[0]!.body).toMatchObject({
      kind: 'fund',
      custodianHouseholdId: 9002,
      monthlyMinor: 30_000_000,
      members: [
        { householdId: 100, weight: 1 },
        { householdId: 9002, weight: 1 },
      ],
    });
  });

  it('too many open pots (409 limit_reached) is explained', async () => {
    const { user } = await openCircle({}, override('POST', /\/pots$/, () => jsonResponse(409, { error: { code: 'limit_reached', message: 'x', details: { limit: 'pots', max: 100 } } })));
    await user.click(screen.getByRole('link', { name: U['pot.new'] }));
    const form = await screen.findByRole('form', { name: U['pot.newTitle'] });
    await user.type(within(form).getByLabelText(U['pot.field.title']), 'Yana');
    await user.click(within(form).getByRole('button', { name: U['pot.create'] }));
    expect(await within(form).findByRole('alert')).toHaveTextContent(U['pot.err.limit']);
  });
});

describe('Home', () => {
  it('a transfer from another household awaits us next to our confirmations, and the circle`s position is one line', async () => {
    const { user, mock } = await open('/');
    const pending = (await screen.findByRole('heading', { name: U['home.circle.pendingTitle'] })).closest('section')!;
    // From one request; no circles → pots → entries fan-out.
    expect(mock.find('GET', /\/circles\/overview$/)).toHaveLength(1);
    expect(mock.find('GET', /\/pots|\/entries/)).toHaveLength(0);
    expect(pending).toHaveTextContent(fill('home.circle.pendingItem', { from: 'Akamlar', to: 'Karimovlar oilasi' }));
    expect(pending).toHaveTextContent('Katta oila');
    expect(pending).toHaveTextContent('+1 500 000 soʻm');
    expect(pending).toHaveTextContent('Ukamning toʻyi');
    const circleLine = (await screen.findByRole('heading', { name: U['home.circle.title'] })).closest('section')!;
    expect(circleLine).toHaveTextContent('Katta oila');
    expect(circleLine).toHaveTextContent(fill('pos.you.plus', { amount: '4 850 000 soʻm' }));
    expect(within(circleLine).getByRole('link')).toHaveAttribute('href', expect.stringMatching(/^\/circles\/\d+$/));

    await user.click(within(pending).getByRole('button', { name: /^Tasdiqlash/ }));
    await waitFor(() => expect(mock.find('POST', /\/confirm$/)[0]?.status).toBe(200));
    expect(mock.find('POST', /\/confirm$/)[0]!.body).toEqual({ accept: true, updatedAt: NOW.toISOString() });
    await waitFor(() => expect(screen.queryByRole('heading', { name: U['home.circle.pendingTitle'] })).toBeNull());
  });

  it('a household without circles: the same one request, empty, and nothing shown', async () => {
    const { mock } = await open('/', { circle: 'none' });
    await screen.findByRole('region', { name: uz['home.balance'] });
    await waitFor(() => expect(mock.find('GET', /\/circles\/overview$/)[0]?.status).toBe(200));
    expect(mock.find('GET', /\/circles\/overview$/)[0]!.response).toEqual({ awaiting: [], positions: [] });
    expect(screen.queryByRole('heading', { name: U['home.circle.title'] })).toBeNull();
  });

  it('proxies and viewers: no circle part on Home at all', async () => {
    for (const role of ['proxy', 'viewer'] as const) {
      document.body.innerHTML = '';
      const { mock } = await open('/', { role });
      await screen.findByRole('region', { name: uz['home.balance'] });
      await new Promise((r) => setTimeout(r, 20));
      expect(screen.queryByRole('heading', { name: U['home.circle.pendingTitle'] })).toBeNull();
      expect(mock.find('GET', /\/circles/)).toHaveLength(0);
    }
  });
});
