import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import { createMockFetch } from '../../api/mock';
import { uz } from '../../i18n/uz';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';
import { uzUtil } from './strings';

/**
 * Phase 3 review fixes, end to end over the seeded mock (same fixed clock as Utilities.test.tsx:
 * 15 November 2026 in Tashkent; "Mobil aloqa" due 12 November, "Bogʻcha" on the 17th).
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const U = { ...uz, ...uzUtil };
type Key = keyof typeof U;
const fill = (key: Key, params: Record<string, string | number> = {}) =>
  Object.entries(params).reduce<string>((s, [k, v]) => s.replace(`{${k}}`, String(v)), U[key]);
const BASE = 'http://app.test';

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

type Wrap = (inner: FetchLike) => FetchLike;

async function open(route: string, wrap?: Wrap) {
  const user = userEvent.setup();
  const mock = recordingMock();
  renderWithApp(<App />, wrap ? wrap(mock.fetch) : mock.fetch, undefined, route);
  return { user, mock };
}

const path = (req: Request) => new URL(req.url).pathname;
const get = async <T,>(fetch: FetchLike, p: string): Promise<T> => (await (await fetch(new Request(BASE + p))).json()) as T;

/** Rewrites the JSON of matching responses (GET only). */
const rewrite =
  (pattern: RegExp, fn: (body: Record<string, unknown>) => unknown): Wrap =>
  (inner) =>
  async (req) => {
    const res = await inner(req);
    if (req.method !== 'GET' || !pattern.test(path(req)) || !res.ok) return res;
    return jsonResponse(res.status, fn((await res.json()) as Record<string, unknown>));
  };

type Item = { id: number; name?: string; title?: string; propertyId?: number; archived?: boolean; utilityServiceId?: number | null };
const items = (body: Record<string, unknown>) => body.items as Item[];

/** Ids of the seed (the mock is deterministic): household, services and rules by name. */
async function seedIds() {
  const probe = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true });
  const me = await get<{ households: { id: number }[] }>(probe, '/api/v1/me');
  const hid = me.households[0]!.id;
  const services = items(await get(probe, `/api/v1/households/${hid}/utility-services?includeArchived=true`));
  const properties = items(await get(probe, `/api/v1/households/${hid}/properties?includeArchived=true`));
  return { hid, services, properties };
}

describe('"Toʻladim" can never pay a rule twice', () => {
  it('names the due date, and moves the rule on at once even when the refetch fails', async () => {
    let paid = false;
    const { user, mock } = await open('/recurring', (inner) => async (req) => {
      // After the payment every rules refetch fails: the screen must not fall back to the old date.
      if (paid && req.method === 'GET' && path(req).endsWith('/recurring')) return jsonResponse(500, { error: { code: 'internal', message: 'x' } });
      const res = await inner(req);
      if (req.method === 'POST' && path(req).endsWith('/transactions')) paid = true;
      return res;
    });
    await user.click(await screen.findByRole('button', { name: fill('rec.payLabel', { title: 'Mobil aloqa' }) }));
    const dialog = await screen.findByRole('dialog', { name: fill('rec.payTitle', { title: 'Mobil aloqa' }) });
    await user.click(within(dialog).getByRole('button', { name: U['rec.paySubmit'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/transactions$/)[0]!.body).toMatchObject({ recurringDueOn: '2026-11-12' });
    expect(await screen.findByRole('status')).toHaveTextContent(fill('rec.donePaid', { title: 'Mobil aloqa', date: '12-dekabr' }));
    const row = screen.getByRole('button', { name: fill('rec.openLabel', { title: 'Mobil aloqa' }) });
    expect(row).toHaveTextContent('12-dekabr');
    // 12 December is weeks away: no quick "Toʻladim" to tap a second time.
    expect(screen.queryByRole('button', { name: fill('rec.payLabel', { title: 'Mobil aloqa' }) })).not.toBeInTheDocument();
    expect(mock.find('POST', /\/transactions$/)).toHaveLength(1);
  });

  it('a date paid meanwhile (200) is reported as already paid, not as a new payment', async () => {
    const { user, mock } = await open('/recurring', (inner) => async (req) => {
      if (req.method === 'POST' && path(req).endsWith('/transactions')) {
        // Someone else paid this date a moment earlier (another key, same due date).
        const body = (await req.clone().json()) as Record<string, unknown>;
        await inner(new Request(req.url, { method: 'POST', headers: req.headers, body: JSON.stringify({ ...body, clientId: crypto.randomUUID() }) }));
      }
      return inner(req);
    });
    await user.click(await screen.findByRole('button', { name: fill('rec.payLabel', { title: 'Mobil aloqa' }) }));
    const dialog = await screen.findByRole('dialog', { name: fill('rec.payTitle', { title: 'Mobil aloqa' }) });
    await user.click(within(dialog).getByRole('button', { name: U['rec.paySubmit'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/).at(-1)?.status).toBe(200));
    expect(await screen.findByRole('status')).toHaveTextContent(fill('rec.doneAlready', { title: 'Mobil aloqa', date: '12-dekabr' }));
    expect(screen.getByRole('button', { name: fill('rec.openLabel', { title: 'Mobil aloqa' }) })).toHaveTextContent('12-dekabr');
  });

  it('a date skipped meanwhile (409) is said in words and the list is refreshed', async () => {
    const { user, mock } = await open('/recurring', (inner) => async (req) => {
      if (req.method === 'POST' && path(req).endsWith('/transactions')) {
        const body = (await req.clone().json()) as { recurringRuleId: number; recurringDueOn: string };
        const hid = /households\/(\d+)/.exec(path(req))![1];
        await inner(new Request(`${BASE}/api/v1/households/${hid}/recurring/${body.recurringRuleId}/skip`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ dueOn: body.recurringDueOn }) }));
      }
      return inner(req);
    });
    await user.click(await screen.findByRole('button', { name: fill('rec.payLabel', { title: 'Mobil aloqa' }) }));
    const dialog = await screen.findByRole('dialog', { name: fill('rec.payTitle', { title: 'Mobil aloqa' }) });
    await user.click(within(dialog).getByRole('button', { name: U['rec.paySubmit'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)[0]?.status).toBe(409));
    expect(await screen.findByRole('status')).toHaveTextContent(fill('rec.payConflict', { title: 'Mobil aloqa' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole('button', { name: fill('rec.openLabel', { title: 'Mobil aloqa' }) })).toHaveTextContent('12-dekabr'));
  });

  it('"Oʻtkazib yuborish" names the due date it skips; a repeat cannot skip the next one', async () => {
    const { user, mock } = await open('/recurring');
    await user.click(await screen.findByRole('button', { name: fill('rec.openLabel', { title: 'Bogʻcha' }) }));
    const sheet = await screen.findByRole('dialog', { name: 'Bogʻcha' });
    await user.click(within(sheet).getByRole('button', { name: U['rec.skip'] }));
    const confirm = await screen.findByRole('alertdialog');
    await user.click(within(confirm).getByRole('button', { name: U['rec.skip'] }));
    await waitFor(() => expect(mock.find('POST', /\/skip$/)[0]?.status).toBe(200));
    expect(mock.find('POST', /\/skip$/)[0]!.body).toEqual({ dueOn: '2026-11-17' });
    expect((mock.find('POST', /\/skip$/)[0]!.response as { nextDueOn: string }).nextDueOn).toBe('2026-12-17');
  });
});

describe('mock skip with dueOn', () => {
  it('skips only while the rule is on that date', async () => {
    const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true });
    const me = await get<{ households: { id: number }[] }>(fetch, '/api/v1/me');
    const hid = me.households[0]!.id;
    const rules = items(await get(fetch, `/api/v1/households/${hid}/recurring`));
    const kg = rules.find((r) => r.title === 'Bogʻcha')!;
    const skip = async () =>
      (await (await fetch(new Request(`${BASE}/api/v1/households/${hid}/recurring/${kg.id}/skip`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ dueOn: '2026-11-17' }) }))).json()) as { nextDueOn: string };
    expect((await skip()).nextDueOn).toBe('2026-12-17');
    expect((await skip()).nextDueOn).toBe('2026-12-17');
  });
});

describe('the month a utility payment is for', () => {
  it('shown and sent with the link; the service history shows it; another month does not count as paid now', async () => {
    const { services } = await seedIds();
    const internet = services.find((s) => s.name === 'Internet')!;
    const { user, mock } = await open(`/utilities/services/${internet.id}`);
    expect(await screen.findByText(fill('util.att.payOverdue', { days: 3 }))).toBeInTheDocument();
    await user.click(screen.getByRole('link', { name: U['util.pay'] }));
    const amount = await screen.findByLabelText(uz['tx.amount']);
    const period = screen.getByLabelText(uz['tx.servicePeriod']);
    // Internet is overdue (billing day passed this month): the bill is November's.
    expect(period).toHaveValue('2026-11');
    expect(within(period).getByRole('option', { name: 'Noyabr 2026' })).toBeInTheDocument();
    await user.type(amount, '150000');
    await user.selectOptions(period, '2026-12');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/transactions$/)[0]!.body).toMatchObject({ utilityServiceId: internet.id, utilityPeriod: '2026-12' });
    // Back on the service: December's bill is paid, November's still is not.
    const payments = (await screen.findByRole('heading', { name: U['util.payments.title'] })).closest('section')!;
    expect(await within(payments).findByText(fill('util.payments.period', { month: 'Dekabr 2026', date: '15-noyabr' }))).toBeInTheDocument();
    expect(screen.getByText(fill('util.att.payOverdue', { days: 3 }))).toBeInTheDocument();
  });
});

describe('editing a linked expense', () => {
  it('a category change that does not suit the service asks; keeping it keeps the link', async () => {
    const { services } = await seedIds();
    const internet = services.find((s) => s.name === 'Internet')!;
    const { user, mock } = await open(`/tx/new?type=expense&service=${internet.id}`);
    await user.type(await screen.findByLabelText(uz['tx.amount']), '150000');
    await user.click(screen.getByRole('radio', { name: 'Oziq-ovqat' }));
    const ask = await screen.findByRole('alertdialog', { name: fill('tx.serviceUnlinkTitle', { name: 'Internet' }) });
    await user.click(within(ask).getByRole('button', { name: uz['tx.serviceKeep'] }));
    // Still linked, and visible as such.
    const picker = screen.getByRole('radiogroup', { name: uz['tx.service'] });
    expect(within(picker).getByRole('radio', { name: /^Internet/ })).toHaveAttribute('aria-checked', 'true');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/transactions$/)[0]!.body).toMatchObject({ utilityServiceId: internet.id });
  });

  it('confirming drops the link', async () => {
    const { services } = await seedIds();
    const internet = services.find((s) => s.name === 'Internet')!;
    const { user, mock } = await open(`/tx/new?type=expense&service=${internet.id}`);
    await user.type(await screen.findByLabelText(uz['tx.amount']), '150000');
    await user.click(screen.getByRole('radio', { name: 'Oziq-ovqat' }));
    const ask = await screen.findByRole('alertdialog');
    await user.click(within(ask).getByRole('button', { name: uz['tx.serviceUnlink'] }));
    await waitFor(() => expect(screen.queryByRole('radiogroup', { name: uz['tx.service'] })).not.toBeInTheDocument());
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/transactions$/)[0]!.body).not.toHaveProperty('utilityServiceId');
  });
});

describe('archived links tell the truth', () => {
  it('a rule tied to an archived service shows it as the current value, marked archived', async () => {
    const { services } = await seedIds();
    const internet = services.find((s) => s.name === 'Internet')!;
    const wrap: Wrap = (inner) =>
      rewrite(/\/recurring$/, (b) => ({ items: items(b).map((r) => (r.title === 'Mobil aloqa' ? { ...r, utilityServiceId: internet.id } : r)) }))(
        rewrite(/\/utility-services$/, (b) => ({ items: items(b).map((s) => (s.id === internet.id ? { ...s, archived: true } : s)) }))(inner),
      );
    const { user, mock } = await open('/recurring', wrap);
    await user.click(await screen.findByRole('button', { name: fill('rec.openLabel', { title: 'Mobil aloqa' }) }));
    await user.click(await screen.findByRole('link', { name: U['rec.edit'] }));
    const select = await screen.findByLabelText(U['rec.service']);
    expect(select).toHaveValue(String(internet.id));
    await waitFor(() => expect(within(select).getByRole('option', { selected: true })).toHaveTextContent(fill('rec.serviceArchived', { name: 'Internet', property: 'Uyimiz' })));
    // Saving something else does not unlink it.
    await user.type(screen.getByLabelText(U['rec.titleLabel']), ' (Beeline)');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/recurring\/\d+$/)[0]?.status).toBe(200));
    expect(mock.find('PATCH', /\/recurring\/\d+$/)[0]!.body).toEqual({ title: 'Mobil aloqa (Beeline)' });
  });

  it('a service under an archived property is archived too: no attention, no reading or payment', async () => {
    const { services, properties } = await seedIds();
    const parents = properties.find((p) => p.name === 'Ota-onamning uyi')!;
    const power = services.find((s) => s.propertyId === parents.id && s.name === 'Elektr')!;
    await open(`/utilities/services/${power.id}`, rewrite(/\/properties$/, (b) => ({ items: items(b).map((p) => (p.id === parents.id ? { ...p, archived: true } : p)) })));
    expect(await screen.findByText(fill('util.service.propertyArchivedInfo', { name: 'Ota-onamning uyi' }))).toBeInTheDocument();
    expect(screen.queryByText(U['util.att.readingDue'])).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: U['util.reading.add'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: U['util.pay'] })).not.toBeInTheDocument();
  });
});

describe('rule form: the day of the month', () => {
  it('offers no "not set" for a monthly rule', async () => {
    await open('/recurring/new');
    const day = await screen.findByLabelText(U['rec.dayOfMonth']);
    expect(within(day).queryByRole('option', { name: U['util.day.none'] })).not.toBeInTheDocument();
    expect(within(day).getAllByRole('option')).toHaveLength(28);
  });
});

describe('units in Uzbek', () => {
  it('kVt·soat, m³ and Gkal in the unit choice', async () => {
    await open('/utilities/services/new');
    const form = await screen.findByRole('form', { name: U['util.service.new'] });
    expect(within(form).getByRole('radio', { name: 'kVt·soat' })).toBeInTheDocument();
    expect(within(form).getByRole('radio', { name: 'm³' })).toBeInTheDocument();
    expect(within(form).getByRole('radio', { name: 'Gkal' })).toBeInTheDocument();
    expect(within(form).queryByRole('radio', { name: 'kWh' })).not.toBeInTheDocument();
  });
});
