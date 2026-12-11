import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import type { Account, Category, Member, RecurringRule } from '../../api/types';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';
import { translateUtil } from '../utilities/i18n';
import { clearDrafts } from './data/draftMemory';
import { translateExpert, type ExpertT } from './i18n';

/**
 * «Muntazam toʻlovlar» over the seeded mock with two made-up series added: a monthly rent paid on the
 * 1st and a weekly lesson paid on Saturdays. The default period is too short to tell; «Oxirgi 12 oy»
 * widens it; the rent becomes a rule (the exact request), the card then says so; a series dismissed
 * stays away. The clock is fixed (Date only) to Sunday 15 November 2026.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const t: ExpertT = (key, params) => translateExpert('uz', key, params);
const tu = (key: Parameters<typeof translateUtil>[1], params?: Parameters<typeof translateUtil>[2]) => translateUtil('uz', key, params);

const realWidth = window.innerWidth;
const setWidth = (width: number) => Object.defineProperty(window, 'innerWidth', { configurable: true, writable: true, value: width });

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
  localStorage.clear();
  sessionStorage.clear();
  setWidth(1920);
  clearDrafts();
});
afterEach(() => {
  vi.useRealTimers();
  setWidth(realWidth);
});

async function call(fetch: FetchLike, method: string, path: string, body?: unknown) {
  const res = await fetch(new Request(`http://app.test${path}`, { method, body: body === undefined ? undefined : JSON.stringify(body) }));
  return (res.status === 204 ? null : await res.json()) as Record<string, unknown> & { items?: unknown[] };
}

/** Adds the two series to the seeded household; returns what the rule should name. */
async function seedSeries(fetch: FetchLike) {
  const me = await call(fetch, 'GET', '/api/v1/me');
  const hid = (me.households as { id: number }[])[0]!.id;
  const base = `/api/v1/households/${hid}`;
  const accounts = (await call(fetch, 'GET', `${base}/accounts`)).items as Account[];
  const categories = (await call(fetch, 'GET', `${base}/categories`)).items as Category[];
  const members = (await call(fetch, 'GET', base)).members as Member[];
  const humo = accounts.find((a) => a.name === 'Humo karta')!;
  const home = categories.find((c) => c.name === 'Uy-roʻzgʻor')!;
  const education = categories.find((c) => c.name === 'Taʼlim')!;
  const mine = members.find((m) => m.isMe)!;
  const add = async (day: string, body: Record<string, unknown>) => {
    const res = await call(fetch, 'POST', `${base}/transactions`, { type: 'expense', accountId: humo.id, occurredAt: `${day}T05:00:00Z`, clientId: `seed-${day}-${String(body.note)}`, ...body });
    expect(res.id).toBeTypeOf('number');
  };
  // Rent: 3 000 000 soʻm on the 1st, June to November.
  for (const month of ['06', '07', '08', '09', '10', '11']) await add(`2026-${month}-01`, { amountMinor: 300_000_000, categoryId: home.id, note: 'Ijara' });
  // English lessons: 100 000 soʻm every Saturday for ten weeks, the last one yesterday.
  for (const day of ['09-12', '09-19', '09-26', '10-03', '10-10', '10-17', '10-24', '10-31', '11-07', '11-14']) {
    await add(`2026-${day}`, { amountMinor: 10_000_000, categoryId: education.id, note: 'Ingliz tili' });
  }
  return { humo, home, mine };
}

describe('Muntazam toʻlovlar', () => {
  it('a short period asks for more; a series becomes a rule; a dismissed one stays away', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const { humo, home, mine } = await seedSeries(mock.fetch);
    renderWithApp(<App />, mock.fetch, undefined, '/expert');
    const grid = await screen.findByRole('grid', { name: t('expert.grid.label') }, { timeout: 8000 });
    await waitFor(() => expect(grid.querySelector('[data-row-key]')).not.toBeNull());

    await user.click(screen.getByRole('tab', { name: t('expert.tab.tools') }));
    await user.click(screen.getByRole('button', { name: `${t('expert.tools.recur.open')}: ${t('expert.tools.recur.title')}` }));

    // The default period (two months) cannot show three months of anything.
    expect(await screen.findByText(t('expert.recur.short'), {}, { timeout: 8000 })).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: t('expert.recur.widen') }));

    const rent = await screen.findByRole('article', { name: 'Ijara' }, { timeout: 15000 });
    expect(within(rent).getByText(t('expert.recur.monthly', { day: 1 }))).toBeInTheDocument();
    expect(within(rent).getByText('3 000 000 soʻm')).toBeInTheDocument();
    expect(within(rent).getByText(new RegExp(t('expert.recur.evidence.monthly', { hits: 6, span: 6 })))).toBeInTheDocument();
    expect(within(rent).getByText(t('expert.recur.strong'))).toBeInTheDocument();

    // Its rows in the grid.
    await user.click(within(rent).getByRole('button', { name: t('expert.recur.show') }));
    expect(within(rent).getByRole('button', { name: t('expert.recur.show') })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByText(t('expert.pinned.count', { label: t('expert.recur.pinned', { title: 'Ijara' }), count: 6 }))).toBeInTheDocument();

    // The rule: the form opens filled from the series and focused on the title.
    await user.click(await within(rent).findByRole('button', { name: t('expert.recur.create') }, { timeout: 8000 }));
    const form = within(rent).getByRole('form', { name: `${tu('rec.new')}: Ijara` });
    expect(within(form).getByLabelText(tu('rec.titleLabel'))).toHaveFocus();
    expect(within(form).getByLabelText(tu('rec.titleLabel'))).toHaveValue('Ijara');
    expect(within(form).getByRole('textbox', { name: `${tu('tx.amount')} (soʻm)` })).toHaveValue('3 000 000');
    expect(within(form).getByLabelText(tu('rec.dayOfMonth'))).toHaveValue('1');
    expect(within(form).getByText(new RegExp(tu('rec.firstOn', { date: '1-dekabr' })))).toBeInTheDocument();
    await user.click(within(form).getByRole('button', { name: tu('common.save') }));

    await waitFor(() => expect(mock.find('POST', /\/recurring$/)).toHaveLength(1));
    const sent = mock.find('POST', /\/recurring$/)[0]!;
    expect(sent.body).toEqual({
      title: 'Ijara',
      kind: 'expense',
      amountMinor: 300_000_000,
      accountId: humo.id,
      categoryId: home.id,
      memberId: mine.id,
      frequency: 'monthly',
      weekday: null,
      dayOfMonth: 1,
      month: null,
      nextDueOn: '2026-12-01',
      remindDaysBefore: 1,
      utilityServiceId: null,
    });
    expect(sent.status).toBe(201);
    const rule = sent.response as RecurringRule;

    // The card says it is done and links to the rule; the series is now covered.
    const done = await within(rent).findByRole('status');
    expect(done).toHaveTextContent(t('expert.recur.created', { title: 'Ijara', date: '1-dekabr' }));
    expect(within(done).getByRole('link', { name: t('expert.recur.openRule') })).toHaveAttribute('href', `/recurring/${rule.id}`);
    expect(within(rent).getByText(t('expert.recur.exists'))).toBeInTheDocument();
    expect(within(rent).getByRole('link', { name: '«Ijara»' })).toHaveAttribute('href', `/recurring/${rule.id}`);
    expect(within(rent).queryByRole('button', { name: t('expert.recur.create') })).toBeNull();

    // The weekly lesson, dismissed: gone, and still gone after going back and coming in again.
    const lessons = screen.getByRole('article', { name: 'Ingliz tili' });
    expect(within(lessons).getByText(t('expert.recur.weekly', { day: 'shanba' }))).toBeInTheDocument();
    await user.click(within(lessons).getByRole('button', { name: t('expert.recur.dismiss') }));
    await waitFor(() => expect(screen.queryByRole('article', { name: 'Ingliz tili' })).toBeNull());
    // The focus moves on to a neighbouring card's title.
    await waitFor(() => expect(document.activeElement?.tagName).toBe('H4'));
    expect(await screen.findByText(t('expert.recur.dismissed'))).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: t('expert.tools.back') }));
    await user.click(screen.getByRole('button', { name: `${t('expert.tools.recur.open')}: ${t('expert.tools.recur.title')}` }));
    expect(await screen.findByRole('article', { name: 'Ijara' }, { timeout: 8000 })).toBeInTheDocument();
    expect(screen.queryByRole('article', { name: 'Ingliz tili' })).toBeNull();
    // Nothing reached the ledger.
    expect(mock.find('POST', /\/transactions\/batch$/)).toHaveLength(0);
  }, 30_000);

  it('rules that do not load: a warning with a retry, the series still listed, nothing created until they do', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    await seedSeries(mock.fetch);
    let failing = true;
    const fetch: FetchLike = async (request) => {
      const path = new URL(request.url).pathname;
      if (failing && request.method === 'GET' && path.endsWith('/recurring')) return jsonResponse(500, { error: { code: 'internal', message: 'boom' } });
      return mock.fetch(request);
    };
    localStorage.setItem('rozgor.expert.view.v1', JSON.stringify({ periodPreset: 'last12' }));
    renderWithApp(<App />, fetch, undefined, '/expert');
    const grid = await screen.findByRole('grid', { name: t('expert.grid.label') }, { timeout: 8000 });
    await waitFor(() => expect(grid.querySelector('[data-row-key]')).not.toBeNull());
    await user.click(screen.getByRole('tab', { name: t('expert.tab.tools') }));
    await user.click(screen.getByRole('button', { name: `${t('expert.tools.recur.open')}: ${t('expert.tools.recur.title')}` }));

    const warning = await screen.findByRole('alert', {}, { timeout: 8000 });
    expect(warning).toHaveTextContent(t('expert.recur.rulesFailed'));
    const rent = await screen.findByRole('article', { name: 'Ijara' }, { timeout: 15000 });
    expect(within(rent).queryByRole('button', { name: t('expert.recur.create') })).toBeNull();

    failing = false;
    await user.click(within(warning).getByRole('button', { name: t('common.retry') }));
    expect(await within(rent).findByRole('button', { name: t('expert.recur.create') }, { timeout: 8000 })).toBeInTheDocument();
    expect(screen.queryByText(t('expert.recur.rulesFailed'))).toBeNull();
  }, 30_000);
});
