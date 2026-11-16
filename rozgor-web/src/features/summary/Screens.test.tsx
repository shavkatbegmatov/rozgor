import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { createMockFetch } from '../../api/mock';
import { uz } from '../../i18n/uz';
import { monthBounds, monthOf, shiftMonth } from '../../lib/dates';
import { formatDirected } from '../../lib/money';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';

/**
 * A fixed moment: the seeded household is laid out relative to "now" (its one dollar expense is
 * 18 days old), so what a month's summary holds would otherwise follow the calendar — from the
 * 19th on, this month gets a second currency and a second "by category" section.
 */
const NOW = new Date('2026-11-15T07:00:00Z');

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

describe('home and month summary', () => {
  it('home asks for this month with bounds in the household zone and shows totals per currency', async () => {
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/');
    await screen.findByText(uz['home.balance'], { selector: 'p' });
    await waitFor(() => expect(mock.find('GET', /\/summary$/)).toHaveLength(1));
    const bounds = monthBounds(monthOf(new Date(), 'Asia/Tashkent'), 'Asia/Tashkent');
    const query = mock.find('GET', /\/summary$/)[0]!.query;
    expect(query.get('from')).toBe(bounds.from);
    expect(query.get('to')).toBe(bounds.to);
    // UZS and USD balances are separate lines, never added.
    const balance = screen.getByRole('region', { name: uz['home.balance'] });
    const lines = within(balance).getAllByRole('listitem').map((li) => li.textContent);
    expect(lines.some((l) => l?.endsWith('soʻm'))).toBe(true);
    expect(lines.some((l) => l?.endsWith('$'))).toBe(true);
  });

  it('summary ranks categories with percentages and switches months', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/summary');
    const heading = await screen.findByRole('heading', { name: uz['summary.expenseByCategory'] });
    const section = heading.closest('section')!;
    const rows = await within(section).findAllByRole('listitem');
    expect(rows.length).toBeGreaterThan(1);
    expect(rows[0]).toHaveTextContent(/\d+%|<1%/);
    expect(screen.getByRole('heading', { name: uz['summary.byMember'] })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: uz['summary.nextMonth'] })).toBeDisabled();

    await user.click(screen.getByRole('button', { name: uz['summary.prevMonth'] }));
    const prev = monthBounds(shiftMonth(monthOf(new Date(), 'Asia/Tashkent'), -1), 'Asia/Tashkent');
    await waitFor(() => expect(mock.find('GET', /\/summary$/).at(-1)!.query.get('from')).toBe(prev.from));
  });
});

describe('summary rolls subcategories into their parent', () => {
  it('the parent row equals the sum of its subcategories and opens History filtered by the parent', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/summary');
    const heading = await screen.findByRole('heading', { name: uz['summary.expenseByCategory'] });
    const section = heading.closest('section')!;
    const link = await within(section).findByRole('link', { name: /^Oziq-ovqat/ });
    const categories = mock.find('GET', /\/categories$/)[0]!.response as { items: { id: number; name: string; parentId: number | null }[] };
    const food = categories.items.find((c) => c.name === 'Oziq-ovqat')!;
    const family = new Set([food.id, ...categories.items.filter((c) => c.parentId === food.id).map((c) => c.id)]);
    const summary = mock.find('GET', /\/summary$/).at(-1)!.response as { byCategory: { categoryId: number; currency: string; kind: string; amountMinor: number }[] };
    const expected = summary.byCategory
      .filter((r) => r.kind === 'expense' && r.currency === 'UZS' && family.has(r.categoryId))
      .reduce((sum, r) => sum + BigInt(r.amountMinor), 0n);
    expect(expected).toBeGreaterThan(0n);

    expect(link.getAttribute('href')).toContain(`category=${food.id}&`);
    expect(link).toHaveTextContent(formatDirected(expected, 'UZS', 'out').split(String.fromCharCode(0xa0)).join(' '));
    // No separate "Oziq-ovqat · Bozor" rows any more: the breakdown is behind the toggle.
    expect(within(section).queryByRole('link', { name: /Oziq-ovqat · / })).not.toBeInTheDocument();
    await user.click(within(section).getByRole('button', { name: uz['summary.breakdown'].replace('{name}', 'Oziq-ovqat') }));
    const parts = within(section).getByRole('list', { name: uz['summary.breakdown'].replace('{name}', 'Oziq-ovqat') });
    const bozor = within(parts).getByRole('link', { name: /Bozor/ });
    expect(bozor.getAttribute('href')).toMatch(/category=\d+&/);
    expect(bozor.getAttribute('href')).not.toContain(`category=${food.id}&`);
  });
});

describe('categories', () => {
  it('adds a subcategory with an icon and archives it', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/settings/categories');
    await user.click(await screen.findByRole('button', { name: uz['categories.add'] }));
    const sheet = await screen.findByRole('dialog', { name: uz['category.newExpense'] });
    await user.type(within(sheet).getByLabelText(uz['category.name']), 'Goʻsht');
    await user.selectOptions(within(sheet).getByLabelText(uz['category.parent']), within(sheet).getByRole('option', { name: 'Oziq-ovqat' }));
    await user.click(within(sheet).getByRole('radio', { name: uz['icon.basket'] }));
    await user.click(within(sheet).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/categories$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/categories$/)[0]!.body).toMatchObject({ kind: 'expense', name: 'Goʻsht', icon: 'basket' });

    await user.click(await screen.findByRole('button', { name: /Goʻsht/ }));
    const edit = await screen.findByRole('dialog', { name: uz['category.edit'] });
    await user.click(within(edit).getByRole('button', { name: uz['category.archive'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/categories\/\d+$/)[0]?.body).toEqual({ archived: true }));
    expect(await screen.findByRole('button', { name: uz['categories.archived'].replace('{count}', '2') })).toBeInTheDocument();
  });

  it('archiving a parent archives its children; they show under it and cannot be restored before it', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/settings/categories');
    await user.click(await screen.findByRole('button', { name: /^Transport$/ }));
    let sheet = await screen.findByRole('dialog', { name: uz['category.edit'] });
    expect(within(sheet).getByText(uz['category.archiveWithChildren'])).toBeInTheDocument();
    await user.click(within(sheet).getByRole('button', { name: uz['category.archive'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/categories\/\d+$/)[0]?.status).toBe(200));

    // Jurnallar + Transport + its two subcategories.
    await user.click(await screen.findByRole('button', { name: uz['categories.archived'].replace('{count}', '4') }));
    const taksi = screen.getByRole('button', { name: /^Taksi$/ });
    const transport = screen.getByRole('button', { name: /^Transport$/ });
    // Shown right under the parent, not as a loose row.
    expect(transport.compareDocumentPosition(taksi) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    await user.click(taksi);
    sheet = await screen.findByRole('dialog', { name: uz['category.edit'] });
    expect(within(sheet).getByRole('button', { name: uz['category.unarchive'] })).toBeDisabled();
    expect(within(sheet).getByText(uz['category.parentArchived'].replace('{name}', 'Transport'))).toBeInTheDocument();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());

    await user.click(screen.getByRole('button', { name: /^Transport$/ }));
    sheet = await screen.findByRole('dialog', { name: uz['category.edit'] });
    expect(within(sheet).getByText(uz['category.childrenStayArchived'].replace('{count}', '2'))).toBeInTheDocument();
    await user.click(within(sheet).getByRole('button', { name: uz['category.unarchive'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/categories\/\d+$/)[1]?.status).toBe(200));
    // The children stay archived, now labelled with their (active) parent.
    expect(await screen.findByRole('button', { name: 'Transport · Taksi' })).toBeInTheDocument();
  });

  it('"has children" counts archived subcategories, so the parent cannot be moved', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/settings/categories');
    for (const name of ['Gaz', 'Elektr']) {
      await user.click(await screen.findByRole('button', { name: new RegExp(`^${name}$`) }));
      const sheet = await screen.findByRole('dialog', { name: uz['category.edit'] });
      await user.click(within(sheet).getByRole('button', { name: uz['category.archive'] }));
      await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    }
    await user.click(screen.getByRole('button', { name: /^Kommunal$/ }));
    const sheet = await screen.findByRole('dialog', { name: uz['category.edit'] });
    expect(within(sheet).getByLabelText(uz['category.parent'])).toBeDisabled();
    expect(within(sheet).getByText(uz['category.hasChildren'])).toBeInTheDocument();
  });

  it('restoring a subcategory whose parent is archived: the 422 is explained', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    let rejectNext = true;
    // Another member archived the parent meanwhile: this screen still thinks it is active.
    const fetch: typeof mock.fetch = async (req) => {
      if (rejectNext && req.method === 'PATCH' && /\/categories\/\d+$/.test(new URL(req.url).pathname)) {
        const body = (await req.clone().json()) as { archived?: boolean };
        if (body.archived === false) {
          rejectNext = false;
          return jsonResponse(422, { error: { code: 'archived', message: 'parent archived' } });
        }
      }
      return mock.fetch(req);
    };
    renderWithApp(<App />, fetch, undefined, '/settings/categories');
    await user.click(await screen.findByRole('button', { name: /^Taksi$/ }));
    let sheet = await screen.findByRole('dialog', { name: uz['category.edit'] });
    await user.click(within(sheet).getByRole('button', { name: uz['category.archive'] }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await user.click(await screen.findByRole('button', { name: uz['categories.archived'].replace('{count}', '2') }));
    await user.click(screen.getByRole('button', { name: 'Transport · Taksi' }));
    sheet = await screen.findByRole('dialog', { name: uz['category.edit'] });
    await user.click(within(sheet).getByRole('button', { name: uz['category.unarchive'] }));
    expect(await within(sheet).findByText(uz['category.err.parentArchived'])).toBeInTheDocument();
  });
});

describe('mock follows the contract rules the UI relies on', () => {
  const api = async (fetch: ReturnType<typeof createMockFetch>, method: string, path: string, body?: unknown) => {
    const res = await fetch(new Request(`http://app.test${path}`, { method, body: body === undefined ? undefined : JSON.stringify(body) }));
    return { status: res.status, body: res.status === 204 ? null : ((await res.json()) as Record<string, unknown>) };
  };

  it('clientId makes create idempotent; cross-currency transfers need toAmountMinor', async () => {
    const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true });
    const me = await api(fetch, 'GET', '/api/v1/me');
    const hid = (me.body!.households as { id: number }[])[0]!.id;
    const accounts = (await api(fetch, 'GET', `/api/v1/households/${hid}/accounts`)).body!.items as { id: number; currency: string; name: string }[];
    const categories = (await api(fetch, 'GET', `/api/v1/households/${hid}/categories`)).body!.items as { id: number; kind: string }[];
    const uzs = accounts.find((a) => a.currency === 'UZS')!;
    const usd = accounts.find((a) => a.currency === 'USD')!;
    const body = { type: 'expense', amountMinor: 100, accountId: uzs.id, categoryId: categories.find((c) => c.kind === 'expense')!.id, clientId: '6f1c1a52-6c1b-4d4e-9a39-0e2b7f4f8a11' };
    const first = await api(fetch, 'POST', `/api/v1/households/${hid}/transactions`, body);
    const again = await api(fetch, 'POST', `/api/v1/households/${hid}/transactions`, body);
    expect([first.status, again.status]).toEqual([201, 200]);
    expect(again.body!.id).toBe(first.body!.id);

    const mismatch = await api(fetch, 'POST', `/api/v1/households/${hid}/transactions`, { type: 'transfer', amountMinor: 100, accountId: usd.id, toAccountId: uzs.id });
    expect(mismatch.status).toBe(422);
    expect((mismatch.body!.error as { code: string }).code).toBe('currency_mismatch');
  });

  it('viewer writes are 403', async () => {
    const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true, role: 'viewer' });
    const me = await api(fetch, 'GET', '/api/v1/me');
    const hid = (me.body!.households as { id: number }[])[0]!.id;
    const res = await api(fetch, 'POST', `/api/v1/households/${hid}/accounts`, { name: 'X', type: 'cash' });
    expect(res.status).toBe(403);
  });

  it('clientId reused for a different request is 409 conflict; moving to another currency needs the amount', async () => {
    const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true });
    const me = await api(fetch, 'GET', '/api/v1/me');
    const hid = (me.body!.households as { id: number }[])[0]!.id;
    const accounts = (await api(fetch, 'GET', `/api/v1/households/${hid}/accounts`)).body!.items as { id: number; currency: string }[];
    const categories = (await api(fetch, 'GET', `/api/v1/households/${hid}/categories`)).body!.items as { id: number; kind: string }[];
    const uzs = accounts.find((a) => a.currency === 'UZS')!;
    const usd = accounts.find((a) => a.currency === 'USD')!;
    const body = { type: 'expense', amountMinor: 100, accountId: uzs.id, categoryId: categories.find((c) => c.kind === 'expense')!.id, clientId: '0e3c1a52-6c1b-4d4e-9a39-0e2b7f4f8a11' };
    const created = await api(fetch, 'POST', `/api/v1/households/${hid}/transactions`, body);
    const edited = await api(fetch, 'POST', `/api/v1/households/${hid}/transactions`, { ...body, amountMinor: 200 });
    expect([created.status, edited.status]).toEqual([201, 409]);
    expect((edited.body!.error as { code: string }).code).toBe('conflict');

    const path = `/api/v1/households/${hid}/transactions/${created.body!.id as number}`;
    const bare = await api(fetch, 'PATCH', path, { accountId: usd.id });
    expect(bare.status).toBe(422);
    expect((bare.body!.error as { code: string }).code).toBe('currency_mismatch');
    const withAmount = await api(fetch, 'PATCH', path, { accountId: usd.id, amountMinor: 5 });
    expect(withAmount.status).toBe(200);
    expect(withAmount.body).toMatchObject({ currency: 'USD', amountMinor: 5 });
  });

  it('household limits answer 409 limit_reached', async () => {
    const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true });
    const me = await api(fetch, 'GET', '/api/v1/me');
    const hid = (me.body!.households as { id: number }[])[0]!.id;
    const existing = ((await api(fetch, 'GET', `/api/v1/households/${hid}/accounts?includeArchived=true`)).body!.items as unknown[]).length;
    for (let i = existing; i < 100; i++) expect((await api(fetch, 'POST', `/api/v1/households/${hid}/accounts`, { name: `H${i}`, type: 'cash' })).status).toBe(201);
    const over = await api(fetch, 'POST', `/api/v1/households/${hid}/accounts`, { name: 'Ortiqcha', type: 'cash' });
    expect(over.status).toBe(409);
    expect((over.body!.error as { code: string }).code).toBe('limit_reached');
  });
});
