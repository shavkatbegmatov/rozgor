import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import { ApiError } from '../../api/errors';
import type { MockOptions } from '../../api/mock';
import type { GiftInput } from '../../api/types';
import { uz } from '../../i18n/uz';
import { translateGift } from './i18n';
import { exactPerson, giftErrorKey, matchPeople, normalizeName, personSummary, totalsLine } from './model';
import { uzGift } from './strings';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';
import { makeCounterparty } from '../../test/fixtures';

/**
 * The gift ledger over the seeded mock (api/mockCircles.ts): Toshmatovlar gave us 1 000 000 soʻm at
 * our wedding; we gave them 500 000 soʻm and later 100 $; Rahimovlar gave 800 000; we gave Aziz aka
 * 300 000; Malika opa gave 200 000.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const U = { ...uz, ...uzGift };
type Key = keyof typeof U;
const fill = (key: Key, params: Record<string, string | number> = {}) =>
  Object.entries(params).reduce<string>((s, [k, v]) => s.replace(`{${k}}`, String(v)), U[key]);
const t = (key: Parameters<typeof translateGift>[1]) => translateGift('uz', key);

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

async function open(route: string, options: MockOptions = {}, wrap?: (inner: FetchLike) => FetchLike) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  renderWithApp(<App />, wrap ? wrap(mock.fetch) : mock.fetch, undefined, route);
  return { user, mock };
}

describe('gift ledger model', () => {
  it('search ignores case and the many ways of typing ʻ / ʼ', () => {
    expect(normalizeName('  Gʻofurovlar ')).toBe('gofurovlar');
    const people = [makeCounterparty({ id: 1, name: 'Gʻofurovlar' }), makeCounterparty({ id: 2, name: 'Toshmatovlar' }), makeCounterparty({ id: 3, name: 'Archived Gofur', archived: true })];
    expect(matchPeople(people, "g'of").map((c) => c.id)).toEqual([1, 3]);
    expect(matchPeople(people, 'MATOV').map((c) => c.id)).toEqual([2]);
    expect(matchPeople(people, ' ')).toEqual([]);
    expect(exactPerson(people, 'gʼofurovlar')?.id).toBe(1);
    expect(exactPerson(people, 'Archived Gofur')).toBeUndefined();
  });

  it('totals per currency, each way, never mixed', () => {
    const totals = [
      { currency: 'UZS', givenMinor: 50_000_000, receivedMinor: 100_000_000 },
      { currency: 'USD', givenMinor: 10_000, receivedMinor: 0 },
    ];
    expect(totalsLine(totals, 'given')?.replace(/\s/g, ' ')).toBe('500 000 soʻm, 100 $');
    expect(totalsLine(totals, 'received')?.replace(/\s/g, ' ')).toBe('1 000 000 soʻm');
    expect(personSummary(t, [{ currency: 'UZS', givenMinor: 0, receivedMinor: 5 }]).given).toBe(uzGift['gift.person.nothing']);
  });

  it('error wording', () => {
    expect(giftErrorKey(new ApiError(409, 'limit_reached', 'x'))).toBe('gift.err.limit');
    expect(giftErrorKey(new ApiError(422, 'archived', 'x', { fields: { counterpartyId: 'archived' } }))).toBe('debt.err.counterpartyArchived');
    expect(giftErrorKey(new ApiError(422, 'currency_mismatch', 'x'))).toBe('gift.err.recordCurrency');
  });

  it('dictionary orthography (CLAUDE.md rule 8)', () => {
    const entries = Object.entries(uzGift);
    expect(Object.keys(uzGift).filter((k) => k in uz)).toEqual([]);
    expect(entries.filter(([, v]) => /['`‘’]/.test(v))).toEqual([]);
    expect(entries.filter(([, v]) => /[oOgG]ʼ/.test(v))).toEqual([]);
  });
});

describe('gift ledger', () => {
  it('totals, then search by person: that family`s page answers "what did they give us?"', async () => {
    const { user } = await open('/gifts');
    const totals = await screen.findByRole('region', { name: U['gift.totals'] });
    expect(within(totals).getByTestId('gift-given')).toHaveTextContent('100 $, 800 000 soʻm');
    expect(within(totals).getByTestId('gift-received')).toHaveTextContent('2 000 000 soʻm');
    const list = screen.getByRole('list', { name: U['gift.list'] });
    expect(within(list).getAllByRole('listitem')).toHaveLength(6);

    await user.type(screen.getByRole('searchbox', { name: U['gift.search'] }), 'toshm');
    // Searched on the server (debounced): the list and the totals cover exactly what matched.
    await waitFor(() => expect(within(screen.getByRole('list', { name: U['gift.list'] })).getAllByRole('listitem')).toHaveLength(3));
    const people = screen.getByRole('list', { name: U['gift.people'] });
    await user.click(within(people).getByRole('link', { name: fill('gift.person.open', { name: 'Toshmatovlar' }) }));

    await screen.findByRole('heading', { level: 1, name: 'Toshmatovlar' });
    const summary = screen.getByRole('region', { name: 'Toshmatovlar' });
    expect(within(summary).getByTestId('gift-given')).toHaveTextContent('100 $, 500 000 soʻm');
    expect(within(summary).getByTestId('gift-received')).toHaveTextContent('1 000 000 soʻm');
    const history = within(screen.getByRole('list', { name: U['gift.person.history'] })).getAllByRole('listitem');
    expect(history.map((li) => li.textContent)).toEqual([
      expect.stringContaining('Qizining toʻyi'),
      expect.stringContaining('Oʻgʻlining sunnat toʻyi'),
      expect.stringContaining('Bizning toʻyimiz'),
    ]);
    expect(history[0]).toHaveTextContent('−100 $');
    expect(history[2]).toHaveTextContent('+1 000 000 soʻm');
  });

  it('a gift received from a new family, created inline, also recorded as income', async () => {
    const { user, mock } = await open('/gifts/new');
    const form = await screen.findByRole('form', { name: U['gift.new'] });
    await user.click(within(form).getByRole('radio', { name: U['gift.direction.received'] }));
    await user.type(within(form).getByLabelText(U['gift.field.who']), 'Qodirovlar');
    expect(within(form).getByText(fill('gift.field.whoNew', { name: 'Qodirovlar' }))).toBeInTheDocument();
    await user.click(within(form).getByRole('radio', { name: U['gift.occasion.sunnat'] }));
    expect(within(form).getByLabelText(U['gift.field.occasion'])).toHaveValue(U['gift.occasion.sunnat']);
    await user.type(within(form).getByLabelText(U['gift.field.amount']), '500000');
    await user.click(within(form).getByRole('checkbox', { name: new RegExp(U['gift.record.received']) }));
    const account = await within(form).findByLabelText(uz['record.accountIn']);
    await waitFor(() => expect((account as HTMLSelectElement).value).not.toBe(''));
    const category = within(form).getByLabelText<HTMLSelectElement>(uz['record.category']);
    expect(category.selectedOptions[0]!.textContent).toBe('Sovgʻa');
    const save = within(form).getByRole('button', { name: uz['common.save'] });
    await user.click(save);
    await user.click(save).catch(() => undefined);
    await screen.findByRole('heading', { level: 1, name: 'Qodirovlar' });
    const posts = mock.find('POST', /\/gifts$/);
    expect(posts).toHaveLength(1);
    expect(posts[0]!.body).toEqual({
      clientId: expect.stringMatching(/^[0-9a-f-]{36}$/) as string,
      direction: 'received',
      counterparty: { name: 'Qodirovlar', kind: 'person' },
      occasion: U['gift.occasion.sunnat'],
      occurredOn: '2026-11-15',
      amountMinor: 50_000_000,
      currency: 'UZS',
      record: { accountId: Number((account as HTMLSelectElement).value), categoryId: Number(category.value) },
    } satisfies GiftInput);
    expect((posts[0]!.response as { transactionId: number | null }).transactionId).not.toBeNull();
    expect(within(screen.getByRole('region', { name: 'Qodirovlar' })).getByTestId('gift-received')).toHaveTextContent('500 000 soʻm');
  });

  it('a gift given to someone picked from the list; typing an existing name does not duplicate them', async () => {
    const { user, mock } = await open('/gifts/new');
    const form = await screen.findByRole('form', { name: U['gift.new'] });
    await user.type(within(form).getByLabelText(U['gift.field.who']), 'rahim');
    await user.click(within(form).getByRole('radio', { name: 'Rahimovlar oilasi' }));
    expect(within(form).getByTestId('gift-who')).toHaveTextContent('Rahimovlar oilasi');
    await user.type(within(form).getByLabelText(U['gift.field.amount']), '400000');
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    await screen.findByRole('heading', { level: 1, name: 'Rahimovlar oilasi' });
    expect(mock.find('POST', /\/gifts$/)[0]!.body).toMatchObject({ direction: 'given', counterpartyId: expect.any(Number) as number, amountMinor: 40_000_000 });
    expect(mock.find('POST', /\/gifts$/)[0]!.body).not.toHaveProperty('record');

    document.body.innerHTML = '';
    const second = await open('/gifts/new');
    const form2 = await screen.findByRole('form', { name: U['gift.new'] });
    await second.user.type(within(form2).getByLabelText(U['gift.field.who']), 'malika opa');
    expect(within(form2).queryByText(fill('gift.field.whoNew', { name: 'malika opa' }))).toBeNull();
    await second.user.type(within(form2).getByLabelText(U['gift.field.amount']), '100000');
    await second.user.click(within(form2).getByRole('button', { name: uz['common.save'] }));
    await screen.findByRole('heading', { level: 1, name: 'Malika opa' });
    expect(second.mock.find('POST', /\/gifts$/)[0]!.body).toHaveProperty('counterpartyId');
  });

  it('nobody and no amount: explained, nothing sent', async () => {
    const { user, mock } = await open('/gifts/new');
    const form = await screen.findByRole('form', { name: U['gift.new'] });
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    expect(within(form).getByText(U['gift.err.who'])).toBeInTheDocument();
    expect(within(form).getByText(U['gift.err.amount'])).toBeInTheDocument();
    expect(mock.find('POST', /\/gifts$/)).toHaveLength(0);
  });

  it('the 5000-record limit is explained', async () => {
    const full = (inner: FetchLike): FetchLike => async (r) =>
      r.method === 'POST' && /\/gifts$/.test(new URL(r.url).pathname) ? jsonResponse(409, { error: { code: 'limit_reached', message: 'x', details: { limit: 'gifts', max: 5000 } } }) : inner(r);
    const { user } = await open('/gifts/new?counterpartyId=0', {}, full);
    const form = await screen.findByRole('form', { name: U['gift.new'] });
    await user.type(within(form).getByLabelText(U['gift.field.who']), 'Aziz aka');
    await user.type(within(form).getByLabelText(U['gift.field.amount']), '1000');
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    expect(await within(form).findByRole('alert')).toHaveTextContent(U['gift.err.limit']);
  });

  it('editing a gift and deleting one', async () => {
    const { user, mock } = await open('/gifts');
    await screen.findByRole('region', { name: U['gift.totals'] });
    await user.click(screen.getByRole('link', { name: fill('gift.edit', { name: 'Aziz aka', occasion: 'Uy toʻyi' }) }));
    const form = await screen.findByRole('form', { name: U['gift.editTitle'] });
    expect(within(form).queryByRole('checkbox')).toBeNull();
    const amount = within(form).getByLabelText(U['gift.field.amount']);
    await user.clear(amount);
    await user.type(amount, '350000');
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    await screen.findByRole('heading', { level: 1, name: U['gift.title'] });
    expect(mock.find('PATCH', /\/gifts\/\d+$/)[0]).toMatchObject({ body: { amountMinor: 35_000_000 }, status: 200 });

    await user.click(screen.getByRole('link', { name: fill('gift.edit', { name: 'Aziz aka', occasion: 'Uy toʻyi' }) }));
    await user.click(within(await screen.findByRole('form', { name: U['gift.editTitle'] })).getByRole('button', { name: U['gift.delete'] }));
    await user.click(within(await screen.findByRole('alertdialog', { name: U['gift.delete.title'] })).getByRole('button', { name: U['gift.delete'] }));
    await screen.findByRole('heading', { level: 1, name: U['gift.title'] });
    expect(mock.find('DELETE', /\/gifts\/\d+$/)[0]!.status).toBe(204);
    await waitFor(() => expect(within(screen.getByRole('list', { name: U['gift.list'] })).getAllByRole('listitem')).toHaveLength(5));
  });

  it('viewers read only; proxies write', async () => {
    const viewer = await open('/gifts', { role: 'viewer' });
    await screen.findByRole('region', { name: U['gift.totals'] });
    expect(screen.queryByRole('link', { name: U['gift.add'] })).toBeNull();
    expect(screen.queryByRole('link', { name: /: tuzatish$/ })).toBeNull();
    await viewer.user.click(screen.getAllByRole('link', { name: fill('gift.person.open', { name: 'Toshmatovlar' }) })[0]!);
    await screen.findByRole('heading', { level: 1, name: 'Toshmatovlar' });
    expect(screen.queryByRole('link', { name: U['gift.person.add'] })).toBeNull();

    document.body.innerHTML = '';
    await open('/gifts', { role: 'proxy' });
    expect(await screen.findByRole('link', { name: U['gift.add'] })).toHaveAttribute('href', '/gifts/new');
  });
});

describe('gift ledger: review fixes', () => {
  const fillForm = async (user: ReturnType<typeof userEvent.setup>, amount: string) => {
    const form = await screen.findByRole('form', { name: U['gift.new'] });
    await user.type(within(form).getByLabelText(U['gift.field.who']), 'Aziz aka');
    await user.type(within(form).getByLabelText(U['gift.field.amount']), amount);
    return form;
  };

  it('a 200 replay: the page it returns to says what was actually saved', async () => {
    const replay = (inner: FetchLike): FetchLike => async (r) => {
      if (r.method !== 'POST' || !/\/gifts$/.test(new URL(r.url).pathname)) return inner(r);
      const body = (await r.clone().json()) as GiftInput;
      const saved = await inner(new Request(r.url, { method: 'POST', headers: r.headers, body: JSON.stringify({ ...body, amountMinor: 15_000_000 }) }));
      return jsonResponse(200, await saved.json());
    };
    const { user } = await open('/gifts/new', {}, replay);
    const form = await fillForm(user, '160000');
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    const note = await screen.findByText(/avvalroq saqlangan ekan/);
    expect(note).toHaveTextContent('150 000 soʻm');
    expect(note).not.toHaveTextContent('160 000');
  });

  it('a conflicting replay (409) is explained, and the next try is a new request', async () => {
    let first = true;
    const conflict = (inner: FetchLike): FetchLike => async (r) => {
      if (r.method === 'POST' && /\/gifts$/.test(new URL(r.url).pathname) && first) {
        first = false;
        return jsonResponse(409, { error: { code: 'conflict', message: 'x' } });
      }
      return inner(r);
    };
    const keys: string[] = [];
    const spy = (inner: FetchLike): FetchLike => async (r) => {
      if (r.method === 'POST' && /\/gifts$/.test(new URL(r.url).pathname)) keys.push(((await r.clone().json()) as GiftInput).clientId!);
      return inner(r);
    };
    const { user, mock } = await open('/gifts/new', {}, (inner) => spy(conflict(inner)));
    const form = await fillForm(user, '100000');
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    expect(await within(form).findByRole('alert')).toHaveTextContent(U['gift.err.replayConflict']);
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    await screen.findByRole('heading', { level: 1, name: 'Aziz aka' });
    expect(keys).toHaveLength(2);
    expect(keys[0]).not.toBe(keys[1]);
    expect(mock.find('POST', /\/gifts$/)[0]!.status).toBe(201);
  });

  it('the same key on a plain retry; a new key once the form changed', async () => {
    let failing = true;
    const keys: string[] = [];
    const flaky = (inner: FetchLike): FetchLike => async (r) => {
      if (r.method === 'POST' && /\/gifts$/.test(new URL(r.url).pathname)) {
        keys.push(((await r.clone().json()) as GiftInput).clientId!);
        if (failing) {
          failing = keys.length < 2;
          throw new TypeError('network');
        }
      }
      return inner(r);
    };
    const { user } = await open('/gifts/new', {}, flaky);
    const form = await fillForm(user, '100000');
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    await within(form).findByRole('alert');
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(keys).toHaveLength(2));
    expect(keys[1]).toBe(keys[0]);
    await user.type(within(form).getByLabelText(U['gift.field.amount']), '0');
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    await screen.findByRole('heading', { level: 1, name: 'Aziz aka' });
    expect(keys).toHaveLength(3);
    expect(keys[2]).not.toBe(keys[0]);
  });

  it('the edit screen loads that one gift; a missing or non-numeric one is "not found"', async () => {
    const { user, mock } = await open('/gifts');
    await screen.findByRole('region', { name: U['gift.totals'] });
    await user.click(screen.getByRole('link', { name: fill('gift.edit', { name: 'Aziz aka', occasion: 'Uy toʻyi' }) }));
    await screen.findByRole('form', { name: U['gift.editTitle'] });
    expect(mock.find('GET', /\/gifts\/\d+$/)).toHaveLength(1);

    for (const path of ['/gifts/987654', '/gifts/abc', '/gifts/people/xyz']) {
      document.body.innerHTML = '';
      await open(path);
      expect(await screen.findByText(uz['error.not_found'])).toBeInTheDocument();
    }
  });

  it('search runs on the server over the whole ledger (occasions too), with its own totals', async () => {
    const { user, mock } = await open('/gifts');
    await screen.findByRole('region', { name: U['gift.totals'] });
    await user.type(screen.getByRole('searchbox', { name: U['gift.search'] }), 'sunnat');
    await waitFor(() => expect(within(screen.getByRole('list', { name: U['gift.list'] })).getAllByRole('listitem')).toHaveLength(2));
    expect(mock.find('GET', /\/gifts$/).some((r) => r.query.get('q') === 'sunnat')).toBe(true);
    const totals = screen.getByRole('region', { name: U['gift.totals'] });
    expect(within(totals).getByTestId('gift-given')).toHaveTextContent('500 000 soʻm');
    expect(within(totals).getByTestId('gift-received')).toHaveTextContent('800 000 soʻm');
  });

  it('an amount past the limit is explained in plain words', async () => {
    const big = (inner: FetchLike): FetchLike => async (r) =>
      r.method === 'POST' && /\/gifts$/.test(new URL(r.url).pathname) ? jsonResponse(422, { error: { code: 'validation_failed', message: 'x', details: { fields: { amountMinor: 'out_of_range' } } } }) : inner(r);
    const { user } = await open('/gifts/new', {}, big);
    const form = await fillForm(user, '100000');
    await user.click(within(form).getByRole('button', { name: uz['common.save'] }));
    expect(await within(form).findByRole('alert')).toHaveTextContent(U['gift.err.outOfRange']);
  });
});
