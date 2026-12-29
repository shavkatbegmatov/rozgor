import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useNavigate } from 'react-router';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import type { MockOptions } from '../../api/mock';
import type { Account, AccountStatement, Category, Transaction, TransactionPage } from '../../api/types';
import { uz } from '../../i18n/uz';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';
import { clearDrafts, keepDraft } from './data/draftMemory';
import { EMPTY_DRAFT, buildAddRows, draftReducer } from './model/draft';
import { uzExpert } from './strings';

/**
 * Expert mode end to end over the seeded mock: the route and its gate, loading a period page by page,
 * editing into a draft and saving it as one batch, undo/redo, bulk edits, a conflict with a change
 * made elsewhere, a refused operation and the keyboard. The clock is fixed (Date only) to
 * 15 November 2026, 12:00 in Tashkent: the default period is 1 October – 30 November.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const E = { ...uz, ...uzExpert };
type Key = keyof typeof E;
const fill = (key: Key, params: Record<string, string | number> = {}) =>
  Object.entries(params).reduce<string>((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), E[key]);

const realWidth = window.innerWidth;
const setWidth = (width: number) => Object.defineProperty(window, 'innerWidth', { configurable: true, writable: true, value: width });

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
  localStorage.clear();
  setWidth(1920);
  // An unsaved draft outlives the screen (memory, for the way back), so also the previous test's
  // unmount: not from one test to the next.
  clearDrafts();
});
afterEach(() => {
  vi.useRealTimers();
  setWidth(realWidth);
});

const override =
  (method: string, pattern: RegExp, respond: (request: Request, inner: FetchLike) => Response | Promise<Response>) =>
  (inner: FetchLike): FetchLike =>
  async (request) =>
    request.method === method && pattern.test(new URL(request.url).pathname) ? respond(request, inner) : inner(request);

async function open(options: MockOptions = {}, wrap?: (inner: FetchLike) => FetchLike, route = '/expert') {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  const view = renderWithApp(<App />, wrap ? wrap(mock.fetch) : mock.fetch, undefined, route);
  return { user, mock, view };
}

/** The workbench once its rows are in. */
async function ready() {
  const grid = await screen.findByRole('grid', { name: E['expert.grid.label'] }, { timeout: 8000 });
  await waitFor(() => expect(grid.querySelector('[data-row-key]')).not.toBeNull());
  return grid;
}

/** Rows the screen loaded, newest first (as the list endpoint answers). */
function loadedRows(mock: ReturnType<typeof recordingMock>): Transaction[] {
  return mock.find('GET', /\/transactions$/).flatMap((r) => (r.response as TransactionPage).items);
}

const plain = (tx: Transaction) => tx.type === 'expense' && tx.relatedId === null && !tx.secret && tx.debtId === null && tx.confirmStatus === 'none';

const rowOf = (id: number) => {
  const row = document.querySelector<HTMLElement>(`[data-row-key="t${id}"]`);
  if (!row) throw new Error(`row ${id} is not rendered`);
  return row;
};
const cellOf = (id: number, col: string) => {
  const cell = rowOf(id).querySelector<HTMLElement>(`[role="gridcell"][id$="-t${id}-${col}"]`);
  if (!cell) throw new Error(`cell ${col} of ${id} is not rendered`);
  return cell;
};
const householdBase = (mock: ReturnType<typeof recordingMock>) => /^\/api\/v1\/households\/\d+/.exec(mock.find('GET', /\/transactions$/)[0]!.path)![0];
const batches = (mock: ReturnType<typeof recordingMock>) => mock.find('POST', /\/transactions\/batch$/);
const opsKinds = (mock: ReturnType<typeof recordingMock>, i = 0) => (batches(mock)[i]!.body as { operations: { op: string }[] }).operations.map((o) => o.op);
const saveButton = () => screen.getByRole('button', { name: new RegExp(`^${E['expert.save']}`) });

/** The confirmation a deleting or large save asks for: Enter confirms (Save has the focus). */
async function confirmSave(user: ReturnType<typeof userEvent.setup>) {
  const dialog = await screen.findByRole('dialog', { name: E['expert.saveConfirm.title'] });
  await waitFor(() => expect(within(dialog).getByRole('button', { name: E['expert.save'] })).toHaveFocus());
  await user.keyboard('{Enter}');
  return dialog;
}

/** The toast that says `text`, and its Undo. */
async function toastUndo(text: string) {
  const toast = (await screen.findByText(text)).parentElement!;
  return within(toast).getByRole('button', { name: E['expert.undo'] });
}

/** Edits one text cell by double-click: the editor opens with the old text selected. */
async function editText(user: ReturnType<typeof userEvent.setup>, id: number, col: string, text: string) {
  await user.dblClick(cellOf(id, col));
  const input = await within(cellOf(id, col)).findByRole('textbox');
  await user.clear(input);
  await user.type(input, `${text}{Enter}`);
}

describe('the way in', () => {
  it('owner on a wide screen: History links to the workbench, which opens with the period in the URL', async () => {
    const { user } = await open({}, undefined, '/history');
    const link = await screen.findByRole('link', { name: uz['history.expert'] }, { timeout: 5000 });
    await user.click(link);
    await ready();
    expect(screen.getByRole('heading', { name: E['expert.title'] })).toBeInTheDocument();
    // Default period: last month and this month.
    expect(screen.getByRole('button', { name: /1-oktabr.*30-noyabr|oktabr.*noyabr/i })).toBeInTheDocument();
  });

  it.each(['proxy', 'viewer'] as const)('%s: no link and the route is not found', async (role) => {
    await open({ role }, undefined, '/expert');
    expect(await screen.findByText(uz['notFound.title'], undefined, { timeout: 5000 })).toBeInTheDocument();
    expect(screen.queryByRole('grid')).toBeNull();
  });

  it('a narrow window gets a notice instead of the grid', async () => {
    setWidth(1024);
    await open();
    expect(await screen.findByRole('heading', { name: E['expert.narrow.title'] }, { timeout: 8000 })).toBeInTheDocument();
    expect(screen.getByText(fill('expert.narrow.body', { width: 1100 }))).toBeInTheDocument();
    expect(screen.queryByRole('grid')).toBeNull();
  });
});

describe('loading', () => {
  it('loads every page of the period with the cursor and counts all rows', async () => {
    // Pages of 7 instead of 100, so the seeded period takes several.
    const small = (inner: FetchLike): FetchLike => (request) => {
      const url = new URL(request.url);
      if (request.method !== 'GET' || !url.pathname.endsWith('/transactions')) return inner(request);
      url.searchParams.set('limit', '7');
      return inner(new Request(url, request));
    };
    const { mock } = await open({}, small);
    await ready();
    await waitFor(() => {
      const pages = mock.find('GET', /\/transactions$/);
      expect((pages.at(-1)!.response as TransactionPage).nextCursor).toBeNull();
    });
    const pages = mock.find('GET', /\/transactions$/);
    expect(pages.length).toBeGreaterThan(2);
    expect(pages[0]!.query.get('cursor')).toBeNull();
    for (const [i, page] of pages.slice(1).entries()) expect(page.query.get('cursor')).toBe((pages[i]!.response as TransactionPage).nextCursor);
    expect(pages.every((p) => p.query.get('from') === pages[0]!.query.get('from') && p.query.get('to') === pages[0]!.query.get('to'))).toBe(true);
    const total = loadedRows(mock).length;
    expect(total).toBeGreaterThan(14);
    expect(await screen.findByText(fill('expert.stats.rows', { shown: total, total }))).toBeInTheDocument();
  });
});

describe('editing and saving', () => {
  it('a cell edit goes into the draft and Save sends exactly one batch with the version it was made on', async () => {
    const { user, mock } = await open();
    await ready();
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await editText(user, tx.id, 'note', 'Ekspert izoh');

    expect(cellOf(tx.id, 'note')).toHaveTextContent('Ekspert izoh');
    expect(cellOf(tx.id, 'note')).toHaveAttribute('title', fill('expert.was', { value: tx.note || E['expert.empty'] }));
    expect(screen.getByText(fill('expert.draft.count', { count: 1 }))).toBeInTheDocument();
    expect(batches(mock)).toHaveLength(0);

    await user.click(saveButton());
    await screen.findByText(fill('expert.saved', { count: 1 }));
    expect(batches(mock)).toHaveLength(1);
    // The version goes back exactly as received (microseconds), never rebuilt through a Date.
    const sent = (batches(mock)[0]!.body as { operations: { expectedUpdatedAt: string }[] }).operations[0]!.expectedUpdatedAt;
    expect(tx.updatedAt).toMatch(/\.\d{6}Z$/);
    expect(sent).toBe(tx.updatedAt);
    expect(sent).not.toBe(new Date(tx.updatedAt).toISOString());
    expect(batches(mock)[0]!.body).toEqual({ operations: [{ op: 'update', id: tx.id, expectedUpdatedAt: tx.updatedAt, patch: { note: 'Ekspert izoh' } }] });
    expect(screen.getByText(E['expert.draft.clean'])).toBeInTheDocument();
    expect(cellOf(tx.id, 'note')).toHaveTextContent('Ekspert izoh');
    expect(cellOf(tx.id, 'note')).not.toHaveAttribute('title');
  });

  it('a saved batch shows at once: the rows stay and show what was written while the refresh is on its way', async () => {
    let batchDone = false;
    let release: () => void = () => {};
    const held = new Promise<void>((resolve) => (release = resolve));
    const wrap = (inner: FetchLike): FetchLike => async (request) => {
      const path = new URL(request.url).pathname;
      if (request.method === 'POST' && path.endsWith('/transactions/batch')) {
        const response = await inner(request);
        batchDone = true;
        return response;
      }
      if (batchDone && request.method === 'GET' && path.endsWith('/transactions')) await held;
      return inner(request);
    };
    const { user, mock } = await open({}, wrap);
    const grid = await ready();
    const total = loadedRows(mock).length;
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await editText(user, tx.id, 'note', 'Darhol');
    await user.click(saveButton());
    await screen.findByText(fill('expert.saved', { count: 1 }));

    // The refresh is held: what is on screen comes from the batch's answer.
    const pagesBefore = mock.find('GET', /\/transactions$/).length;
    expect(cellOf(tx.id, 'note')).toHaveTextContent('Darhol');
    expect(screen.getByText(E['expert.draft.clean'])).toBeInTheDocument();
    expect(screen.getByText(fill('expert.stats.rows', { shown: total, total }))).toBeInTheDocument();
    expect(grid.querySelectorAll('[data-row-key]').length).toBeGreaterThan(5);
    expect(screen.queryByText(fill('expert.loading', { count: 0 }))).toBeNull();

    release();
    await waitFor(() => expect(mock.find('GET', /\/transactions$/).length).toBeGreaterThan(pagesBefore));
    await waitFor(() => expect(screen.queryByText(E['expert.refreshing'])).toBeNull());
    expect(cellOf(tx.id, 'note')).toHaveTextContent('Darhol');
    expect(screen.getByText(E['expert.draft.clean'])).toBeInTheDocument();
    expect(screen.queryByText(fill('expert.rebase.dropped', { count: 1 }))).toBeNull();
  });

  it('undo and redo, from the buttons and the keyboard', async () => {
    const { user, mock } = await open();
    await ready();
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await editText(user, tx.id, 'note', 'Birinchi');
    await editText(user, tx.id, 'note', 'Ikkinchi');
    expect(cellOf(tx.id, 'note')).toHaveTextContent('Ikkinchi');

    await user.click(screen.getByRole('button', { name: new RegExp(`^${E['expert.undo']}`) }));
    expect(cellOf(tx.id, 'note')).toHaveTextContent('Birinchi');
    await user.keyboard('{Control>}z{/Control}');
    expect(cellOf(tx.id, 'note')).toHaveTextContent(tx.note);
    expect(screen.getByText(E['expert.draft.clean'])).toBeInTheDocument();

    await user.keyboard('{Control>}y{/Control}');
    expect(cellOf(tx.id, 'note')).toHaveTextContent('Birinchi');
    await user.click(screen.getByRole('button', { name: new RegExp(`^${E['expert.redo']}`) }));
    expect(cellOf(tx.id, 'note')).toHaveTextContent('Ikkinchi');
    expect(screen.getByText(fill('expert.draft.count', { count: 1 }))).toBeInTheDocument();
  });

  it('a bulk category change skips the rows of the other kind and says why', async () => {
    const { user, mock } = await open();
    await ready();
    const expense = loadedRows(mock).slice(0, 15).find(plain)!;
    const income = loadedRows(mock).find((r) => r.type === 'income' && r.relatedId === null && r.debtId === null && r.note.length > 3)!;
    expect(income).toBeDefined();
    const categories = (mock.find('GET', /\/categories$/).at(-1)!.response as { items: Category[] }).items;
    const target = categories.find((c) => c.kind === 'expense' && !c.archived && c.systemKey !== 'secret' && c.parentId === null && c.id !== expense.categoryId)!;
    expect(target).toBeDefined();

    // The income row is further down: find it with the search and check it. Clearing the search shows
    // every row again, so it stays checked (a search that hid it would uncheck it).
    await user.type(screen.getByRole('searchbox', { name: E['expert.search.label'] }), income.note);
    await waitFor(() => rowOf(income.id));
    await user.click(within(rowOf(income.id)).getByRole('checkbox', { name: E['expert.grid.selectRow'] }));
    await user.clear(screen.getByRole('searchbox', { name: E['expert.search.label'] }));
    await waitFor(() => rowOf(expense.id));
    await user.click(within(rowOf(expense.id)).getByRole('checkbox', { name: E['expert.grid.selectRow'] }));
    const bulk = screen.getByText(fill('expert.bulk.title', { count: 2 })).parentElement!.parentElement!;
    const picker = within(bulk).getByRole('combobox', { name: E['expert.bulk.category'] });
    await user.type(picker, target.name);
    await user.click(await screen.findByRole('option', { name: new RegExp(`^${target.name}`) }));
    await user.click(within(bulk).getAllByRole('button', { name: E['expert.bulk.apply'] })[0]!);

    const note = within(bulk).getByRole('status');
    expect(note).toHaveTextContent(fill('expert.bulk.applied', { count: 1 }));
    expect(note).toHaveTextContent(fill('expert.bulk.skipLine', { reason: E['expert.err.kind_mismatch'], count: 1 }));
    expect(cellOf(expense.id, 'category')).toHaveTextContent(target.name);

    await user.click(saveButton());
    await screen.findByText(fill('expert.saved', { count: 1 }));
    expect(batches(mock)[0]!.body).toEqual({ operations: [{ op: 'update', id: expense.id, expectedUpdatedAt: expense.updatedAt, patch: { categoryId: target.id } }] });
  });

  it('a change saved elsewhere meanwhile: the save is refused, the row is marked, and "mine" wins on the next save', async () => {
    // A clock that moves on with every request, so each write gets its own version.
    let tick = 0;
    const { user, mock } = await open({ now: () => new Date(NOW.getTime() + tick++ * 1000) });
    await ready();
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await editText(user, tx.id, 'note', 'Meniki');

    // Someone else edits the same note.
    const elsewhere = await act(() =>
      mock.fetch(new Request(`http://app.test${householdBase(mock)}/transactions/${tx.id}`, { method: 'PATCH', body: JSON.stringify({ note: 'Boshqaniki' }) })),
    );
    expect(elsewhere.status).toBe(200);

    await user.click(saveButton());
    expect(
      await screen.findByText(`${E['expert.save.notApplied']} ${fill('expert.save.why.changed', { count: 1 })}. ${fill('expert.save.marked', { count: 1 })}`),
    ).toBeInTheDocument();
    expect(batches(mock)[0]!.status).toBe(409);
    await waitFor(() => expect(within(cellOf(tx.id, 'status')).getByText(E['expert.status.conflict'])).toBeInTheDocument());
    expect(cellOf(tx.id, 'note')).toHaveTextContent('Meniki');

    // A save with an open conflict is not sent.
    await user.click(saveButton());
    expect(await screen.findByText(fill('expert.save.conflicts', { count: 1 }))).toBeInTheDocument();
    expect(batches(mock)).toHaveLength(1);

    await user.click(screen.getByRole('tab', { name: E['expert.tab.selection'] }));
    await user.click(screen.getByRole('button', { name: E['expert.inspect.reapply'] }));
    await user.click(saveButton());
    await screen.findByText(fill('expert.saved', { count: 1 }));
    const second = batches(mock)[1]!;
    expect(second.status).toBe(200);
    const fresh = (await (await mock.fetch(new Request(`http://app.test${householdBase(mock)}/transactions/${tx.id}`))).json()) as Transaction;
    expect(fresh.note).toBe('Meniki');
    expect(second.body).toMatchObject({ operations: [{ op: 'update', id: tx.id, patch: { note: 'Meniki' } }] });
  });

  it('a database clash (409 conflict, reason retry) is retried with the same request', async () => {
    const bodies: string[] = [];
    const clash = override('POST', /\/transactions\/batch$/, async (request, inner) => {
      bodies.push(await request.clone().text());
      return bodies.length <= 2 ? jsonResponse(409, { error: { code: 'conflict', message: 'x', details: { reason: 'retry' } } }) : inner(request);
    });
    const { user, mock } = await open({}, clash);
    await ready();
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await editText(user, tx.id, 'note', 'Qayta');
    await user.click(saveButton());
    await screen.findByText(fill('expert.saved', { count: 1 }), undefined, { timeout: 4000 });
    expect(bodies).toHaveLength(3);
    expect(new Set(bodies).size).toBe(1);
    expect(batches(mock).map((r) => r.status)).toEqual([200]);
  });

  it('a clash that does not pass says so calmly and keeps the draft', async () => {
    let attempts = 0;
    const clash = override('POST', /\/transactions\/batch$/, () => {
      attempts++;
      return jsonResponse(409, { error: { code: 'conflict', message: 'x', details: { reason: 'retry' } } });
    });
    const { user, mock } = await open({}, clash);
    await ready();
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await editText(user, tx.id, 'note', 'Qayta');
    await user.click(saveButton());
    // Busy while it retries: no second submit, no edits.
    expect(await screen.findByRole('button', { name: new RegExp(`^${E['expert.saving']}`) })).toBeDisabled();
    expect(await screen.findByText(E['expert.save.busy'], undefined, { timeout: 4000 })).toBeInTheDocument();
    expect(attempts).toBe(3);
    expect(screen.getByText(fill('expert.draft.count', { count: 1 }))).toBeInTheDocument();
    expect(cellOf(tx.id, 'note')).toHaveTextContent('Qayta');
    expect(saveButton()).toBeEnabled();
  });

  it('a refused operation marks its row and cell; the draft stays', async () => {
    let failed = false;
    const refuse = override('POST', /\/transactions\/batch$/, (request, inner) => {
      if (failed) return inner(request);
      failed = true;
      return jsonResponse(422, { error: { code: 'validation_failed', message: 'x', details: { index: 0, fields: { note: 'too_long' } } } });
    });
    const { user, mock } = await open({}, refuse);
    await ready();
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await editText(user, tx.id, 'note', 'Juda uzun');

    await user.click(saveButton());
    expect(await screen.findByText(E['expert.save.rowError'])).toBeInTheDocument();
    expect(cellOf(tx.id, 'note')).toHaveAttribute('aria-invalid', 'true');
    expect(within(cellOf(tx.id, 'status')).getByText(E['expert.status.error'])).toBeInTheDocument();
    expect(screen.getByText(fill('expert.draft.count', { count: 1 }))).toBeInTheDocument();

    // Fixing the cell clears the mark; the next save goes through.
    await editText(user, tx.id, 'note', 'Qisqa');
    expect(cellOf(tx.id, 'note')).not.toHaveAttribute('aria-invalid');
    await user.click(saveButton());
    await screen.findByText(fill('expert.saved', { count: 1 }));
  });

  it('a save refused because an account was archived meanwhile refreshes the pickers: it is offered no more', async () => {
    const { user, mock } = await open();
    await ready();
    const accounts = (mock.find('GET', /\/accounts$/).at(-1)!.response as { items: Account[] }).items;
    const shared = accounts.find((a) => a.name === 'Roʻzgʻor uchun')!;
    const [a, b] = loadedRows(mock)
      .slice(0, 20)
      .filter((r) => plain(r) && r.currency === 'UZS' && r.accountId !== shared.id);
    // Someone archives the account; this screen's lookups still have it.
    const archived = await act(() =>
      mock.fetch(new Request(`http://app.test${householdBase(mock)}/accounts/${shared.id}`, { method: 'PATCH', body: JSON.stringify({ archived: true }) })),
    );
    expect(archived.status).toBe(200);
    const fetched = mock.find('GET', /\/accounts$/).length;

    await user.dblClick(cellOf(a!.id, 'account'));
    await user.keyboard('Roʻzgʻor{Enter}');
    expect(cellOf(a!.id, 'account')).toHaveTextContent(shared.name);
    await user.click(saveButton());
    expect(await screen.findByText(E['expert.save.rowError'])).toBeInTheDocument();
    await waitFor(() => expect(mock.find('GET', /\/accounts$/).length).toBeGreaterThan(fetched));

    await user.dblClick(cellOf(b!.id, 'account'));
    await user.keyboard('Roʻzgʻor');
    expect(await screen.findByText(E['expert.grid.noMatches'])).toBeInTheDocument();
    expect(screen.queryByRole('option', { name: new RegExp(shared.name) })).toBeNull();
  });

  it('another author’s sealed secret expense is read-only', async () => {
    const { user, mock } = await open({ secretSeed: true });
    await ready();
    const secret = loadedRows(mock).find((r) => r.secret)!;
    expect(secret).toBeDefined();
    expect(cellOf(secret.id, 'category')).toHaveAttribute('aria-readonly', 'true');
    expect(cellOf(secret.id, 'note')).toHaveAttribute('aria-readonly', 'true');
    expect(cellOf(secret.id, 'category')).toHaveAttribute('title', E['expert.readonly.sealed']);

    await user.dblClick(cellOf(secret.id, 'category'));
    expect(await screen.findByText(E['expert.readonly.sealed'], { selector: '[role="status"] *, [role="alert"] *' })).toBeInTheDocument();
    expect(within(cellOf(secret.id, 'category')).queryByRole('combobox')).toBeNull();

    await user.keyboard('{Delete}');
    expect(screen.getByText(E['expert.draft.clean'])).toBeInTheDocument();
  });
});

describe('a save that does not come back written', () => {
  const BATCH = /\/transactions\/batch$/;
  const clashBody = { error: { code: 'conflict', message: 'x', details: { reason: 'retry' } } };
  const told = (head: Key, why: [Key, number][], tail: string[] = []) =>
    [`${E[head]} ${why.map(([key, count]) => fill(key, { count })).join('; ')}.`, ...tail].join(' ');

  it('the only edited row was deleted elsewhere: never "saved"; "save and leave" says why and stays', async () => {
    const { user, mock } = await open();
    await ready();
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await editText(user, tx.id, 'note', 'Yetib bormaydi');
    const gone = await act(() => mock.fetch(new Request(`http://app.test${householdBase(mock)}/transactions/${tx.id}`, { method: 'DELETE' })));
    expect(gone.ok).toBe(true);

    await user.click(screen.getByRole('button', { name: E['expert.back'] }));
    const dialog = await screen.findByRole('dialog', { name: E['expert.leave.title'] });
    await user.click(within(dialog).getByRole('button', { name: E['expert.leave.save'] }));

    expect(await screen.findByText(told('expert.save.notApplied', [['expert.save.why.deleted', 1]], [fill('expert.save.lost', { count: 1 })]))).toBeInTheDocument();
    expect(batches(mock)[0]!.status).toBe(404);
    // The row is looked up by itself: 404, deleted (not moved out of the period).
    expect(mock.find('GET', new RegExp(`/transactions/${tx.id}$`)).at(-1)!.status).toBe(404);
    expect(screen.queryByText(E['expert.saved.checked'])).toBeNull();
    // Still on the workbench: a failed save never leaves.
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByRole('grid', { name: E['expert.grid.label'] })).toBeInTheDocument();
  });

  it('an edited row moved out of the period elsewhere: said as such; the other edit stays for the next save', async () => {
    let tick = 0;
    const { user, mock } = await open({ now: () => new Date(NOW.getTime() + tick++ * 1000) });
    await ready();
    const [a, b] = loadedRows(mock).slice(0, 15).filter(plain);
    await editText(user, a!.id, 'note', 'Ketgan qator');
    await editText(user, b!.id, 'note', 'Qolgan qator');
    const moved = await act(() =>
      mock.fetch(
        new Request(`http://app.test${householdBase(mock)}/transactions/${a!.id}`, { method: 'PATCH', body: JSON.stringify({ occurredAt: '2026-03-10T07:00:00Z' }) }),
      ),
    );
    expect(moved.status).toBe(200);

    await user.click(saveButton());
    expect(
      await screen.findByText(told('expert.save.notApplied', [['expert.save.why.moved', 1]], [fill('expert.save.lost', { count: 1 }), E['expert.save.again']])),
    ).toBeInTheDocument();
    expect(screen.getByText(fill('expert.draft.count', { count: 1 }))).toBeInTheDocument();
    expect(cellOf(b!.id, 'note')).toHaveTextContent('Qolgan qator');

    await user.click(saveButton());
    await screen.findByText(fill('expert.saved', { count: 1 }));
    expect(batches(mock).at(-1)!.body).toMatchObject({ operations: [{ op: 'update', id: b!.id, patch: { note: 'Qolgan qator' } }] });
  });

  it('the answer was lost but the batch was written: checked, then "saved" — and the draft is clean', async () => {
    let tick = 0;
    let calls = 0;
    const lostAnswer = override('POST', BATCH, async (request, inner) => {
      calls++;
      const response = await inner(request);
      if (calls === 1) throw new TypeError('Failed to fetch');
      return response;
    });
    const { user, mock } = await open({ now: () => new Date(NOW.getTime() + tick++ * 1000) }, lostAnswer);
    await ready();
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await editText(user, tx.id, 'note', 'Bir marta');

    await user.click(saveButton());
    expect(await screen.findByText(E['expert.saved.checked'])).toBeInTheDocument();
    // Written once; the second attempt was refused as stale (the first one had moved the version on).
    expect(batches(mock).map((r) => r.status)).toEqual([200, 409]);
    expect(screen.getByText(E['expert.draft.clean'])).toBeInTheDocument();
    expect(cellOf(tx.id, 'note')).toHaveTextContent('Bir marta');
  });

  it('busy after a lost answer: not "nothing was written" — the rows are checked, and it was written', async () => {
    let calls = 0;
    const flaky = override('POST', BATCH, async (request, inner) => {
      calls++;
      if (calls === 1) {
        await inner(request);
        throw new TypeError('Failed to fetch');
      }
      return jsonResponse(409, clashBody);
    });
    let tick = 0;
    const { user, mock } = await open({ now: () => new Date(NOW.getTime() + tick++ * 1000) }, flaky);
    await ready();
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await editText(user, tx.id, 'note', 'Yozilgan edi');

    await user.click(saveButton());
    expect(await screen.findByText(E['expert.saved.checked'], undefined, { timeout: 4000 })).toBeInTheDocument();
    expect(screen.queryByText(E['expert.save.busy'])).toBeNull();
    expect(screen.getByText(E['expert.draft.clean'])).toBeInTheDocument();
  });

  it('busy after a lost answer, and the rows show nothing written: then (and only then) "nothing was written"', async () => {
    let calls = 0;
    const flaky = override('POST', BATCH, () => {
      calls++;
      if (calls === 1) throw new TypeError('Failed to fetch');
      return jsonResponse(409, clashBody);
    });
    const { user, mock } = await open({}, flaky);
    await ready();
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await editText(user, tx.id, 'note', 'Yozilmagan');
    const listed = mock.find('GET', /\/transactions$/).length;

    await user.click(saveButton());
    expect(await screen.findByText(E['expert.save.busy'], undefined, { timeout: 4000 })).toBeInTheDocument();
    // It looked before saying so.
    expect(mock.find('GET', /\/transactions$/).length).toBeGreaterThan(listed);
    expect(screen.getByText(fill('expert.draft.count', { count: 1 }))).toBeInTheDocument();
  });

  it('no connection at all: says the save may have reached the server, and nothing is written twice', async () => {
    let offline = false;
    const cut = (inner: FetchLike): FetchLike => (request) => {
      if (offline || (request.method === 'POST' && BATCH.test(new URL(request.url).pathname))) {
        offline = true;
        return Promise.reject(new TypeError('Failed to fetch'));
      }
      return inner(request);
    };
    const { user, mock } = await open({}, cut);
    await ready();
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await editText(user, tx.id, 'note', 'Aloqasiz');
    await user.click(saveButton());
    expect(await screen.findByText(E['expert.save.offline'], undefined, { timeout: 6000 })).toBeInTheDocument();
    expect(cellOf(tx.id, 'note')).toHaveTextContent('Aloqasiz');
    expect(screen.getByText(fill('expert.draft.count', { count: 1 }))).toBeInTheDocument();
  });

  it('Back while the batch is on its way: its result still settles the draft kept for the way back', async () => {
    let release!: () => void;
    const gate = new Promise<void>((resolve) => (release = resolve));
    const slow = override('POST', BATCH, async (request, inner) => {
      await gate;
      return inner(request);
    });
    const first = await open({}, slow);
    await ready();
    const tx = loadedRows(first.mock).slice(0, 15).find(plain)!;
    await editText(first.user, tx.id, 'note', 'Yoʻlda');
    await first.user.click(saveButton());
    await screen.findByRole('button', { name: new RegExp(`^${E['expert.saving']}`) });
    first.view.unmount();

    await act(async () => {
      release();
      await new Promise((resolve) => setTimeout(resolve, 50));
    });
    expect(batches(first.mock).map((r) => r.status)).toEqual([200]);

    await open();
    await ready();
    expect(screen.queryByText(E['expert.restored'])).toBeNull();
    expect(screen.getByText(E['expert.draft.clean'])).toBeInTheDocument();
  });
});

describe('a draft larger than one batch', () => {
  const BATCH = /\/transactions\/batch$/;
  type Sent = { operations: { transaction: { clientId: string } }[] };
  const sentIds = (request: { body: unknown }) => (request.body as Sent).operations.map((o) => o.transaction.clientId);

  /** The workbench opened on a kept draft of `count` new expenses (what an imported year of a card leaves). */
  async function openWith(count: number, wrap?: (inner: FetchLike) => FetchLike) {
    const probe = await open();
    await ready();
    const hid = Number(/\/households\/(\d+)/.exec(householdBase(probe.mock))![1]);
    const seen = loadedRows(probe.mock).find((tx) => plain(tx) && tx.currency === 'UZS')!;
    probe.view.unmount();
    clearDrafts();
    const rows = Array.from({ length: count }, (_, i) => ({
      clientId: `many-${i}`,
      values: { type: 'expense' as const, amountMinor: 100 + i, accountId: seen.accountId!, categoryId: seen.categoryId!, note: `qator ${i}`, occurredAt: '2026-11-10T07:00:00Z' },
    }));
    const added = buildAddRows(EMPTY_DRAFT, rows, 'paste');
    keepDraft(1, hid, { from: '2026-11-01', to: '2026-11-30' }, draftReducer(EMPTY_DRAFT, { type: 'apply', proposal: added.proposal! }));
    const opened = await open({}, wrap);
    await ready();
    await screen.findByText(fill('expert.draft.count', { count }));
    return opened;
  }

  it('one yes, and it is saved in parts: every row once, "saved" said once, the list read again once', async () => {
    const { user, mock } = await openWith(1100);
    const lists = () => mock.find('GET', /\/transactions$/).length;
    const before = lists();
    await user.click(saveButton());
    const dialog = await confirmSave(user);
    expect(dialog).toHaveTextContent(fill('expert.saveConfirm.creates', { count: 1100 }));
    expect(dialog).toHaveTextContent(fill('expert.saveConfirm.parts', { parts: 3, max: 500 }));

    expect(await screen.findByText(fill('expert.saved', { count: 1100 }), undefined, { timeout: 10_000 })).toBeInTheDocument();
    expect(screen.getByText(E['expert.draft.clean'])).toBeInTheDocument();
    expect(batches(mock).map((r) => [r.status, sentIds(r).length])).toEqual([
      [200, 500],
      [200, 500],
      [200, 100],
    ]);
    expect(batches(mock).flatMap(sentIds)).toEqual(Array.from({ length: 1100 }, (_, i) => `many-${i}`));
    // The rows went in and the list refreshed after the last part, not after each.
    await waitFor(() => expect(lists()).toBeGreaterThan(before));
    const firstList = mock.requests.findIndex((r, i) => i > mock.requests.indexOf(batches(mock)[0]!) && r.method === 'GET' && /\/transactions$/.test(r.path));
    expect(firstList).toBeGreaterThan(mock.requests.indexOf(batches(mock)[2]!));
    // A draft that fits says nothing about parts.
    expect(screen.queryByRole('dialog')).toBeNull();
  }, 30_000);

  it('a part that is refused ends it: what is written stays, the rest waits in the draft, and both are said', async () => {
    let refuse = true;
    let calls = 0;
    const second = override('POST', BATCH, (request, inner) => {
      calls++;
      if (calls === 2 && refuse)
        return jsonResponse(422, { error: { code: 'validation_failed', message: 'x', details: { index: 3, fields: { amountMinor: 'out_of_range' } } } });
      return inner(request);
    });
    const { user, mock } = await openWith(1100, second);
    await user.click(saveButton());
    await confirmSave(user);
    const lead = fill('expert.save.partStop', { done: 500, left: 600 });
    expect(await screen.findByText(`${lead} ${E['expert.save.rowError']}`, undefined, { timeout: 10_000 })).toBeInTheDocument();
    expect(screen.getByText(fill('expert.draft.count', { count: 600 }))).toBeInTheDocument();
    expect(calls).toBe(2);

    // Saved again: only the rest goes.
    refuse = false;
    await user.click(saveButton());
    await confirmSave(user);
    expect(await screen.findByText(fill('expert.saved', { count: 600 }), undefined, { timeout: 10_000 })).toBeInTheDocument();
    const written = batches(mock).filter((r) => r.status === 200);
    expect(new Set(written.flatMap(sentIds)).size).toBe(1100);
    expect(written.flatMap(sentIds)).toHaveLength(1100);
  }, 30_000);

  it('Back while a part is on its way: that part settles, no other is sent, and the rest is in the draft on return', async () => {
    let release!: () => void;
    const gate = new Promise<void>((resolve) => (release = resolve));
    const slow = override('POST', BATCH, async (request, inner) => {
      await gate;
      return inner(request);
    });
    const { user, mock, view } = await openWith(1100, slow);
    await user.click(saveButton());
    await confirmSave(user);
    expect(await screen.findByRole('button', { name: fill('expert.savingParts', { done: 0, total: 1100 }) })).toBeDisabled();
    view.unmount();
    await act(async () => {
      release();
      await new Promise((resolve) => setTimeout(resolve, 200));
    });
    expect(batches(mock).map((r) => [r.status, sentIds(r).length])).toEqual([[200, 500]]);

    await open();
    await ready();
    expect(await screen.findByText(fill('expert.draft.count', { count: 600 }))).toBeInTheDocument();
  }, 30_000);

  it('leaving with "save" leaves only when every part is written', async () => {
    let calls = 0;
    const failing = override('POST', BATCH, (request, inner) => (++calls === 2 ? jsonResponse(422, { error: { code: 'validation_failed', message: 'x' } }) : inner(request)));
    const { user } = await openWith(600, failing);
    await user.click(screen.getByRole('button', { name: E['expert.back'] }));
    await user.click(await screen.findByRole('button', { name: E['expert.leave.save'] }));
    await confirmSave(user);
    const lead = fill('expert.save.partStop', { done: 500, left: 100 });
    expect(await screen.findByText((text) => text.startsWith(lead), undefined, { timeout: 10_000 })).toBeInTheDocument();
    await act(() => new Promise((resolve) => setTimeout(resolve, 100)));
    expect(screen.getByRole('grid', { name: E['expert.grid.label'] })).toBeInTheDocument();
    expect(screen.getByText(fill('expert.draft.count', { count: 100 }))).toBeInTheDocument();
  }, 30_000);

  it('checked rows larger than one batch go in parts too, and what is left is counted after the last one', async () => {
    const { user, mock } = await openWith(601);
    // New rows are never filtered out: the search leaves only them.
    await user.type(screen.getByRole('searchbox', { name: E['expert.search.label'] }), 'zzz');
    screen.getByRole('grid', { name: E['expert.grid.label'] }).focus();
    await user.keyboard('{Control>}a{/Control}');
    await user.click(screen.getAllByRole('checkbox', { name: E['expert.grid.selectRow'] })[0]!);
    await user.click(screen.getByRole('tab', { name: new RegExp(`^${E['expert.tab.changes']}`) }));
    await user.click(await screen.findByRole('button', { name: fill('expert.part.saveCount', { count: 600 }) }));
    await confirmSave(user);
    expect(await screen.findByText(fill('expert.savedPart', { count: 600, left: 1 }), undefined, { timeout: 10_000 })).toBeInTheDocument();
    expect(batches(mock).map((r) => sentIds(r).length)).toEqual([500, 100]);
  }, 30_000);
});

describe('several rows at once', () => {
  const accountsOf = (mock: ReturnType<typeof recordingMock>) => (mock.find('GET', /\/accounts$/).at(-1)!.response as { items: Account[] }).items;
  const check = (user: ReturnType<typeof userEvent.setup>, id: number) => user.click(within(rowOf(id)).getByRole('checkbox', { name: E['expert.grid.selectRow'] }));
  const bulkPanel = (count: number) => screen.getByText(fill('expert.bulk.title', { count })).parentElement!.parentElement!;

  it('typing into a cell changes the focused row only, however many rows are checked', async () => {
    const { user, mock } = await open();
    await ready();
    const [a, b] = loadedRows(mock).slice(0, 15).filter(plain);
    await check(user, a!.id);
    await check(user, b!.id);
    expect(bulkPanel(2)).toBeInTheDocument();
    await editText(user, a!.id, 'note', 'Faqat shu qator');
    expect(cellOf(a!.id, 'note')).toHaveTextContent('Faqat shu qator');
    expect(cellOf(b!.id, 'note')).toHaveTextContent(b!.note);
    expect(screen.getByText(fill('expert.draft.count', { count: 1 }))).toBeInTheDocument();
  });

  it('the selection is the view: check every row, search down to a few, Delete stages only those', async () => {
    const { user, mock } = await open();
    const grid = await ready();
    const total = loadedRows(mock).length;
    grid.focus();
    await user.keyboard('{Control>}a{/Control}');
    expect(screen.getByText(fill('expert.stats.selected', { count: total }))).toBeInTheDocument();

    // A note several plain rows share.
    const byNote = new Map<string, number>();
    for (const r of loadedRows(mock)) if (plain(r) && r.note.length > 3) byNote.set(r.note, (byNote.get(r.note) ?? 0) + 1);
    const note = [...byNote].find(([, n]) => n >= 2)![0];
    await user.type(screen.getByRole('searchbox', { name: E['expert.search.label'] }), note);
    const shownText = await screen.findByText(new RegExp(`^\\d+ / ${total} `));
    const shown = Number(/^(\d+)/.exec(shownText.textContent)![1]);
    expect(shown).toBeGreaterThanOrEqual(2);
    expect(shown).toBeLessThan(total);
    // The rows the search hid are no longer checked: the count follows the view.
    expect(screen.getByText(fill('expert.stats.selected', { count: shown }))).toBeInTheDocument();

    grid.focus();
    await user.keyboard('{Delete}');
    expect(await screen.findByText(fill('expert.multi.deleted', { count: shown }))).toBeInTheDocument();
    await user.clear(screen.getByRole('searchbox', { name: E['expert.search.label'] }));
    expect(screen.getByText(fill('expert.draft.count', { count: shown }))).toBeInTheDocument();
  });

  it('a collapsed group is selected through its header, which says how many of its rows are checked', async () => {
    const { user, mock } = await open();
    await ready();
    await user.click(screen.getByRole('button', { name: E['expert.view.label'] }));
    await user.selectOptions(screen.getByRole('combobox', { name: E['expert.group'] }), 'month');
    await user.keyboard('{Escape}');
    const november = loadedRows(mock).filter((r) => r.occurredAt >= '2026-10-31T19:00:00Z').length;
    const header = await screen.findByRole('checkbox', { name: /noyabr.*guruhdagi hamma qatorni tanlash/i });
    const row = header.closest('[role="row"]') as HTMLElement;
    // Collapse it: its rows leave the grid; the header still selects them all.
    await user.click(within(row).getAllByText(/noyabr/i)[0]!);
    expect(row).toHaveAttribute('aria-expanded', 'false');
    await user.click(header);
    expect(header).toBeChecked();
    expect(within(row).getByText(fill('expert.group.checked', { count: november }))).toBeInTheDocument();
    expect(screen.getByText(fill('expert.stats.selected', { count: november }), { selector: ':not([role="row"] *)' })).toBeInTheDocument();
    // Again: none.
    await user.click(header);
    expect(header).not.toBeChecked();
    expect(within(row).queryByText(fill('expert.group.checked', { count: november }))).toBeNull();
  });

  it('bulk panel: the count shows before Apply; Apply clears the pick; the toast undoes exactly that step', async () => {
    const { user, mock } = await open();
    await ready();
    const shared = accountsOf(mock).find((a) => a.name === 'Roʻzgʻor uchun')!;
    const [a, b] = loadedRows(mock)
      .slice(0, 20)
      .filter((r) => plain(r) && r.currency === 'UZS' && r.accountId !== shared.id);
    await check(user, a!.id);
    await check(user, b!.id);
    const bulk = bulkPanel(2);
    const picker = within(bulk).getByRole('combobox', { name: E['expert.bulk.account'] });
    const pickRow = picker.closest('.flex')!.parentElement!;
    const applyButton = within(pickRow).getByRole('button', { name: E['expert.bulk.apply'] });
    expect(applyButton).toBeDisabled();

    await user.type(picker, 'Roʻzgʻor{Enter}');
    expect(within(pickRow).getByText(fill('expert.bulk.willApply', { count: 2 }))).toBeInTheDocument();
    expect(applyButton).toHaveAccessibleDescription(fill('expert.bulk.willApply', { count: 2 }));
    expect(batches(mock)).toHaveLength(0);
    await user.click(applyButton);

    const said = fill('expert.multi.edited', { count: 2 });
    const undo = await toastUndo(said);
    expect(cellOf(a!.id, 'account')).toHaveTextContent(shared.name);
    expect(cellOf(b!.id, 'account')).toHaveTextContent(shared.name);
    // The pick is gone: the next Apply needs a fresh one. Text that names no account picks nothing.
    expect(picker).toHaveValue('');
    expect(applyButton).toBeDisabled();
    await user.type(picker, 'Humo kartaUzcard{Enter}');
    expect(applyButton).toBeDisabled();
    expect(within(pickRow).queryByText(/qatorga qoʻllanadi/)).toBeNull();

    await user.click(undo);
    expect(cellOf(a!.id, 'account')).not.toHaveTextContent(shared.name);
    expect(screen.getByText(E['expert.draft.clean'])).toBeInTheDocument();
  });

  it('the toast’s Undo refuses when something else was done after the step', async () => {
    const { user, mock } = await open();
    await ready();
    const [a, b, c] = loadedRows(mock).slice(0, 20).filter(plain);
    await check(user, a!.id);
    await check(user, b!.id);
    const bulk = bulkPanel(2);
    await user.type(within(bulk).getByRole('textbox', { name: E['expert.bulk.text'] }), 'qoʻshimcha');
    await user.click(within(bulk).getAllByRole('button', { name: E['expert.bulk.apply'] }).at(-1)!);
    const undo = await toastUndo(fill('expert.multi.edited', { count: 2 }));
    await editText(user, c!.id, 'note', 'Keyin');

    await user.click(undo);
    expect(await screen.findByText(E['expert.undo.stale'])).toBeInTheDocument();
    expect(cellOf(c!.id, 'note')).toHaveTextContent('Keyin');
    expect(cellOf(a!.id, 'note')).toHaveTextContent('qoʻshimcha');
    expect(screen.getByText(fill('expert.draft.count', { count: 3 }))).toBeInTheDocument();
  });

  it('Delete on new rows says they were removed (not marked for deletion), with Undo', async () => {
    const { user, mock } = await open();
    const grid = await ready();
    const category = (mock.find('GET', /\/categories$/).at(-1)!.response as { items: Category[] }).items.find((c) => c.kind === 'expense' && !c.archived && c.name === 'Transport')!;
    grid.focus();
    await user.paste(['Sana\tSumma\tToifa\tHisob\tIzoh', `10.11.2026\t-25 000\t${category.name}\tUzcard\ttaksi`, `11.11.2026\t-18 000\t${category.name}\tUzcard\tavtobus`].join('\n'));
    const dialog = await screen.findByRole('dialog', { name: E['expert.tools.paste.title'] });
    await user.click(within(dialog).getByRole('button', { name: fill('expert.import.add', { count: 2 }) }));
    await screen.findByText(fill('expert.import.added', { count: 2 }));

    // The imported rows are checked.
    grid.focus();
    await user.keyboard('{Delete}');
    const undo = await toastUndo(fill('expert.multi.removedNew', { count: 2 }));
    expect(screen.queryByText(fill('expert.multi.deleted', { count: 2 }))).toBeNull();
    expect(screen.getByText(E['expert.draft.clean'])).toBeInTheDocument();
    await user.click(undo);
    expect(screen.getByText(fill('expert.draft.count', { count: 2 }))).toBeInTheDocument();
  });

  it('a save that deletes asks first: counts per kind; Escape sends nothing, Enter sends it', async () => {
    const { user, mock } = await open();
    const grid = await ready();
    const [a, b] = loadedRows(mock).slice(0, 15).filter(plain);
    await editText(user, a!.id, 'note', 'Tahrir');
    await user.click(cellOf(b!.id, 'date'));
    await user.keyboard('{Delete}');
    expect(within(cellOf(b!.id, 'status')).getByText(E['expert.status.deleted'])).toBeInTheDocument();

    grid.focus();
    await user.keyboard('{Control>}s{/Control}');
    const dialog = await screen.findByRole('dialog', { name: E['expert.saveConfirm.title'] });
    expect(dialog).toHaveTextContent(`${fill('expert.saveConfirm.edits', { count: 1 })} · ${fill('expert.saveConfirm.deletes', { count: 1 })}`);
    expect(batches(mock)).toHaveLength(0);
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(batches(mock)).toHaveLength(0);
    expect(screen.getByText(fill('expert.draft.count', { count: 2 }))).toBeInTheDocument();

    grid.focus();
    await user.keyboard('{Control>}s{/Control}');
    await confirmSave(user);
    await screen.findByText(fill('expert.saved', { count: 2 }));
    expect(batches(mock)).toHaveLength(1);
    expect(opsKinds(mock)).toEqual(['delete', 'update']);
  });

  it('twenty or more operations ask first too, with the count; nothing is sent until confirmed', async () => {
    const { user, mock } = await open();
    const grid = await ready();
    grid.focus();
    await user.keyboard('{Control>}a{/Control}');
    const total = loadedRows(mock).length;
    const bulk = bulkPanel(total);
    await user.type(within(bulk).getByRole('textbox', { name: E['expert.bulk.text'] }), 'tekshirildi');
    const preview = within(bulk).getByText(/ta qatorga qoʻllanadi/);
    const count = Number(/^(\d+)/.exec(preview.textContent ?? '')![1]);
    expect(count).toBeGreaterThanOrEqual(20);
    await user.click(within(bulk).getAllByRole('button', { name: E['expert.bulk.apply'] }).at(-1)!);
    await toastUndo(fill('expert.multi.edited', { count }));

    await user.click(saveButton());
    const dialog = await screen.findByRole('dialog', { name: E['expert.saveConfirm.title'] });
    expect(dialog).toHaveTextContent(fill('expert.saveConfirm.edits', { count }));
    expect(dialog).not.toHaveTextContent(E['expert.saveConfirm.deleteNote']);
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(batches(mock)).toHaveLength(0);
  });
});

describe('while a save is on its way', () => {
  it('nothing reaches the draft or the batch: typing, a bulk apply, Delete, paste, undo/redo, a new row, split', async () => {
    let release!: () => void;
    const gate = new Promise<void>((resolve) => (release = resolve));
    const sent: string[] = [];
    const held = override('POST', /\/transactions\/batch$/, async (request, inner) => {
      sent.push(await request.clone().text());
      await gate;
      return inner(request);
    });
    const { user, mock } = await open({}, held);
    const grid = await ready();
    const free = (tx: Transaction) => plain(tx) && tx.utilityServiceId === null && tx.recurringRuleId === null && tx.receiptRef === null;
    const [a, b, c, d] = loadedRows(mock).slice(0, 25).filter(free);
    const rows = [a!, b!, c!, d!];
    const check = (id: number) => user.click(within(rowOf(id)).getByRole('checkbox', { name: E['expert.grid.selectRow'] }));

    // The draft: one edit to send; one more taken back (so Redo has a step to take again).
    await editText(user, a!.id, 'note', 'Yoʻlda');
    await editText(user, b!.id, 'note', 'Qaytarilgan');
    await user.keyboard('{Control>}z{/Control}');
    expect(cellOf(b!.id, 'note')).toHaveTextContent(b!.note);
    await check(c!.id);
    await check(d!.id);
    const expected = { operations: [{ op: 'update', id: a!.id, expectedUpdatedAt: a!.updatedAt, patch: { note: 'Yoʻlda' } }] };

    await user.click(saveButton());
    expect(await screen.findByRole('button', { name: new RegExp(`^${E['expert.saving']}`) })).toBeDisabled();
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(JSON.parse(sent[0]!)).toEqual(expected);

    // Rows created in the draft have keys "n…" (filtered by hand: jsdom's `^=` matches every element).
    const newRows = () => [...document.querySelectorAll('[data-row-key]')].filter((el) => el.getAttribute('data-row-key')!.startsWith('n')).length;
    const snapshot = () => ({
      cells: rows.map((r) => (['note', 'amount', 'account', 'category', 'status'] as const).map((col) => cellOf(r.id, col).textContent)),
      newRows: newRows(),
      editors: within(grid).queryAllByRole('textbox').length + within(grid).queryAllByRole('combobox').length,
      dialogs: screen.queryAllByRole('dialog').length,
    });
    const before = snapshot();
    expect(before.cells[0]![0]).toContain('Yoʻlda');
    expect(before.newRows).toBe(0);

    // A bulk apply on the two checked rows: the pickers are shut, the note row neither applies on
    // its button nor on Enter.
    const bulk = screen.getByText(fill('expert.bulk.title', { count: 2 })).parentElement!.parentElement!;
    expect(within(bulk).getByRole('combobox', { name: E['expert.bulk.account'] })).toBeDisabled();
    const bulkText = within(bulk).getByRole('textbox', { name: E['expert.bulk.text'] });
    await user.type(bulkText, 'Ommaviy');
    const bulkApply = within(bulk).getAllByRole('button', { name: E['expert.bulk.apply'] }).at(-1)!;
    expect(bulkApply).toBeDisabled();
    await user.click(bulkApply);
    await user.type(bulkText, '{Enter}');
    expect(snapshot()).toEqual(before);

    // Delete on the checked rows.
    grid.focus();
    await user.keyboard('{Delete}');
    expect(snapshot()).toEqual(before);

    // Typing into a cell: a key on the focused cell, a double click — no editor opens.
    await user.click(cellOf(b!.id, 'note'));
    grid.focus();
    await user.keyboard('X');
    await user.dblClick(cellOf(b!.id, 'note'));
    expect(snapshot()).toEqual(before);

    // Paste: one cell onto the checked rows' column, and a block (no preview opens).
    grid.focus();
    await user.paste('Joylandi');
    await user.paste(['Sana\tSumma\tIzoh', '10.11.2026\t-25 000\ttaksi'].join('\n'));
    expect(snapshot()).toEqual(before);

    // Undo would take back the edit being saved; Redo would bring back the one taken back.
    expect(screen.getByRole('button', { name: new RegExp(`^${E['expert.undo']}`) })).toBeDisabled();
    expect(screen.getByRole('button', { name: new RegExp(`^${E['expert.redo']}`) })).toBeDisabled();
    await user.keyboard('{Control>}z{/Control}');
    expect(await screen.findByText(E['expert.save.hold'])).toBeInTheDocument();
    await user.keyboard('{Control>}y{/Control}');
    expect(snapshot()).toEqual(before);

    // A new row: Insert and the toolbar button.
    grid.focus();
    await user.keyboard('{Insert}');
    expect(screen.getByRole('button', { name: E['expert.newRow'] })).toBeDisabled();
    expect(snapshot()).toEqual(before);

    // Split: one row in focus (nothing checked); the inspector's and the tools' buttons are shut, and
    // the inspector shows the row without fields to type into.
    grid.focus();
    await user.keyboard('{Escape}');
    await user.click(cellOf(d!.id, 'amount'));
    expect(screen.queryByRole('textbox', { name: E['expert.col.note'] })).toBeNull();
    const inspectorSplit = screen.getByRole('button', { name: E['expert.tools.split.open'] });
    expect(inspectorSplit).toBeDisabled();
    await user.click(inspectorSplit);
    await user.click(screen.getByRole('tab', { name: E['expert.tab.tools'] }));
    const toolsSplit = screen.getByRole('button', { name: E['expert.tools.split.open'] });
    expect(toolsSplit).toBeDisabled();
    await user.click(toolsSplit);
    expect(snapshot()).toEqual(before);
    expect(sent).toHaveLength(1);

    // The batch comes back: exactly what was sent is settled, and nothing else is in the draft.
    await act(async () => {
      release();
      await gate;
    });
    await screen.findByText(fill('expert.saved', { count: 1 }));
    expect(batches(mock)).toHaveLength(1);
    expect(batches(mock)[0]!.body).toEqual(expected);
    expect(screen.getByText(E['expert.draft.clean'])).toBeInTheDocument();
    expect(cellOf(a!.id, 'note')).toHaveTextContent('Yoʻlda');
    for (const r of [b!, c!, d!]) expect(cellOf(r.id, 'note')).toHaveTextContent(r.note);
    expect(newRows()).toBe(0);
    // Nothing here waits on the clock: some thirty interactions, each re-rendering the whole workbench,
    // and a dozen full-grid snapshots. About 3–4 s alone (the same before checkpoints), so a full run
    // that loads every core can push it past the default 5 s.
  }, 15_000);
});

describe('keyboard', () => {
  it('moves the cursor, selects with Space, clears with Escape and opens the key sheet with ?', async () => {
    const { user, mock } = await open();
    const grid = await ready();
    await waitFor(() => expect(grid).toHaveFocus());
    const rows = loadedRows(mock);
    const first = rows[0]!;
    const second = rows[1]!;
    await waitFor(() => expect(grid.getAttribute('aria-activedescendant')).toMatch(new RegExp(`-t${first.id}-date$`)));

    await user.keyboard('{ArrowRight}');
    expect(grid.getAttribute('aria-activedescendant')).toMatch(new RegExp(`-t${first.id}-time$`));
    await user.keyboard('{ArrowDown}');
    expect(grid.getAttribute('aria-activedescendant')).toMatch(new RegExp(`-t${second.id}-time$`));

    await user.keyboard(' ');
    expect(rowOf(second.id)).toHaveAttribute('aria-selected', 'true');
    await user.keyboard('{Shift>}{ArrowUp}{/Shift}');
    expect(rowOf(first.id)).toHaveAttribute('aria-selected', 'true');
    expect(screen.getByText(fill('expert.stats.selected', { count: 2 }))).toBeInTheDocument();
    await user.keyboard('{Escape}');
    expect(rowOf(first.id)).toHaveAttribute('aria-selected', 'false');
    expect(rowOf(second.id)).toHaveAttribute('aria-selected', 'false');

    await user.keyboard('?');
    const sheet = await screen.findByRole('dialog', { name: E['expert.keys.title'] });
    await user.keyboard('{Escape}');
    await waitFor(() => expect(sheet).not.toBeInTheDocument());
  });

  it('typing on a cell starts editing it with that character; Enter writes it and moves down', async () => {
    const { user, mock } = await open();
    const grid = await ready();
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await user.click(cellOf(tx.id, 'note'));
    grid.focus();
    await user.keyboard('X');
    const input = within(cellOf(tx.id, 'note')).getByRole('textbox');
    expect(input).toHaveValue('X');
    await user.keyboard('yz{Enter}');
    expect(cellOf(tx.id, 'note')).toHaveTextContent('Xyz');
    expect(grid).toHaveFocus();
    expect(grid.getAttribute('aria-activedescendant')).not.toMatch(new RegExp(`-t${tx.id}-note$`));
    expect(grid.getAttribute('aria-activedescendant')).toMatch(/-note$/);
  });

  /** Ctrl+S as the browser sees it: whether the page took it from the browser ("save page"). */
  const ctrlS = (target: Element) => {
    const event = new KeyboardEvent('keydown', { key: 's', code: 'KeyS', ctrlKey: true, bubbles: true, cancelable: true });
    act(() => void target.dispatchEvent(event));
    return event;
  };

  it('Ctrl+S inside an open cell editor writes the cell and saves (the editor does not swallow it)', async () => {
    const { user, mock } = await open();
    await ready();
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await user.dblClick(cellOf(tx.id, 'note'));
    const input = await within(cellOf(tx.id, 'note')).findByRole('textbox');
    await user.clear(input);
    await user.type(input, 'Tahrirda');
    expect(ctrlS(input).defaultPrevented).toBe(true);
    await screen.findByText(fill('expert.saved', { count: 1 }));
    expect(batches(mock)[0]!.body).toEqual({ operations: [{ op: 'update', id: tx.id, expectedUpdatedAt: tx.updatedAt, patch: { note: 'Tahrirda' } }] });
  });

  it('Ctrl+F inside an open cell editor goes to the search', async () => {
    const { user, mock } = await open();
    await ready();
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await user.dblClick(cellOf(tx.id, 'note'));
    await within(cellOf(tx.id, 'note')).findByRole('textbox');
    await user.keyboard('{Control>}f{/Control}');
    expect(screen.getByRole('searchbox', { name: E['expert.search.label'] })).toHaveFocus();
  });

  it('Ctrl+S with the inspector’s field still focused commits it first, then saves it', async () => {
    const { user, mock } = await open();
    await ready();
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await user.click(cellOf(tx.id, 'date'));
    await user.click(screen.getByRole('tab', { name: E['expert.tab.selection'] }));
    const note = await screen.findByRole('textbox', { name: E['expert.col.note'] });
    await user.clear(note);
    await user.type(note, 'Inspektorda');
    expect(note).toHaveFocus();
    expect(ctrlS(note).defaultPrevented).toBe(true);
    await screen.findByText(fill('expert.saved', { count: 1 }));
    expect(batches(mock)[0]!.body).toMatchObject({ operations: [{ op: 'update', id: tx.id, patch: { note: 'Inspektorda' } }] });
  });

  it('the browser’s own Ctrl+S never runs in the workbench, with or without anything to save', async () => {
    const { mock } = await open();
    const grid = await ready();
    expect(ctrlS(grid).defaultPrevented).toBe(true);
    expect(await screen.findByText(E['expert.save.empty'])).toBeInTheDocument();
    expect(batches(mock)).toHaveLength(0);
  });
});

describe('the period', () => {
  const periodButton = () => screen.getByRole('button', { name: new RegExp(`^${E['expert.period.label']}:`) });
  /** The first instant asked for by the latest list request (1 October in Tashkent: 30 September, 19:00 UTC). */
  const lastFrom = (mock: ReturnType<typeof recordingMock>) => mock.find('GET', /\/transactions$/).at(-1)!.query.get('from');

  it('Alt+PageUp and Alt+PageDown step it, never past the unit that holds today; Alt+P opens the picker on the current preset', async () => {
    const { user, mock } = await open();
    const grid = await ready();
    await waitFor(() => expect(grid).toHaveFocus());
    expect(periodButton()).toHaveAccessibleName(new RegExp(`^Davr: ${E['expert.period.last2']}, `));
    const listed = mock.find('GET', /\/transactions$/).length;

    // Already at today: forward does nothing.
    await user.keyboard('{Alt>}{PageDown}{/Alt}');
    expect(mock.find('GET', /\/transactions$/)).toHaveLength(listed);
    await user.keyboard('{Alt>}{PageUp}{/Alt}');
    await waitFor(() => expect(periodButton()).toHaveAccessibleName(/avgust.*sentabr/i));
    await waitFor(() => expect(lastFrom(mock)).toBe('2026-07-31T19:00:00.000Z'));
    await user.keyboard('{Alt>}{PageDown}{/Alt}');
    await waitFor(() => expect(periodButton()).toHaveAccessibleName(new RegExp(`^Davr: ${E['expert.period.last2']}, `)));

    await user.keyboard('{Alt>}p{/Alt}');
    const picker = await screen.findByRole('dialog', { name: E['expert.period.label'] });
    expect(within(picker).getByRole('button', { name: new RegExp(`^${E['expert.period.last2']}`) })).toHaveFocus();
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(periodButton()).toHaveFocus();
  });

  it('a chosen preset is what the next opening starts with; a period in the URL still wins', async () => {
    const { user, mock, view } = await open();
    await ready();
    await user.click(periodButton());
    const picker = screen.getByRole('dialog', { name: E['expert.period.label'] });
    await user.click(within(picker).getByRole('button', { name: new RegExp(`^${E['expert.period.thisMonth']}`) }));
    await waitFor(() => expect(lastFrom(mock)).toBe('2026-10-31T19:00:00.000Z'));
    // The view settings are written a moment later; only the preset's name, never its dates.
    await waitFor(() => expect(JSON.parse(localStorage.getItem('rozgor.expert.view.v1') ?? '{}')).toMatchObject({ periodPreset: 'thisMonth' }));
    view.unmount();

    const again = await open();
    await ready();
    expect(periodButton()).toHaveAccessibleName(/^Davr: Shu oy, Noyabr 2026, 30 kun$/);
    expect(lastFrom(again.mock)).toBe('2026-10-31T19:00:00.000Z');
    again.view.unmount();

    await open({}, undefined, '/expert?from=2026-09-01&to=2026-09-30');
    await ready();
    expect(periodButton()).toHaveAccessibleName(/^Davr: Sentabr 2026, 30 kun$/);
  });

  it('the key sheet lists the period’s keys', async () => {
    const { user } = await open();
    const grid = await ready();
    await waitFor(() => expect(grid).toHaveFocus());
    await user.keyboard('?');
    const sheet = await screen.findByRole('dialog', { name: E['expert.keys.title'] });
    for (const key of ['expert.keys.period', 'expert.keys.periodStep', 'expert.keys.periodOpen', 'expert.keys.periodMove', 'expert.keys.periodYear'] as const) {
      expect(within(sheet).getByText(E[key])).toBeInTheDocument();
    }
    expect(sheet).toHaveTextContent(/Alt\s*\+?\s*PgUp/);
  });
});

describe('tools', () => {
  /** A plain expense no tool refuses (no link, receipt, rule or confirmation). */
  const free = (tx: Transaction) => plain(tx) && tx.utilityServiceId === null && tx.recurringRuleId === null && tx.receiptRef === null;
  const opsOf = (mock: ReturnType<typeof recordingMock>, i = 0) => (batches(mock)[i]!.body as { operations: Record<string, unknown>[] }).operations;
  const expenseCategory = (mock: ReturnType<typeof recordingMock>) =>
    (mock.find('GET', /\/categories$/).at(-1)!.response as { items: Category[] }).items.find(
      (c) => c.kind === 'expense' && !c.archived && c.systemKey !== 'secret' && c.parentId === null && c.name === 'Transport',
    )!;
  const openTools = async (user: ReturnType<typeof userEvent.setup>) => user.click(screen.getByRole('tab', { name: E['expert.tab.tools'] }));

  it('Insert adds a row that opens on its amount; a pasted cell fills the focused column; Save creates it once', async () => {
    const { user, mock } = await open();
    const grid = await ready();
    const category = expenseCategory(mock);
    grid.focus();
    await user.keyboard('{Insert}');
    const row = await waitFor(() => {
      // Filtered by hand: jsdom's `^=` matches every element, the page itself included.
      const r = [...document.querySelectorAll<HTMLElement>('[data-row-key]')].find((el) => el.getAttribute('data-row-key')!.startsWith('n'));
      if (!r) throw new Error('no new row');
      return r;
    });
    const amount = within(row).getByRole('textbox');
    await user.type(amount, '12 500{Enter}');
    const cell = (col: string) => row.querySelector<HTMLElement>(`[role="gridcell"][id$="-${col}"]`)!;
    expect(cell('amount')).toHaveTextContent('12 500');

    await user.click(cell('category'));
    grid.focus();
    await user.paste(category.name);
    expect(cell('category')).toHaveTextContent(category.name);

    await user.click(saveButton());
    await screen.findByText(fill('expert.saved', { count: 1 }));
    const [op] = opsOf(mock);
    expect(op).toMatchObject({ op: 'create', transaction: { type: 'expense', amountMinor: 1_250_000, categoryId: category.id, clientId: expect.any(String) as string } });
  });

  it('a pasted block opens the preview; its rows come in as one step that one undo takes back', async () => {
    const { user, mock } = await open();
    const grid = await ready();
    const category = expenseCategory(mock);
    grid.focus();
    await user.paste(['Sana\tSumma\tToifa\tHisob\tIzoh', `10.11.2026\t-25 000\t${category.name}\tUzcard\ttaksi`, `11.11.2026\t-18 000\t${category.name}\tUzcard\tavtobus`].join('\n'));
    const dialog = await screen.findByRole('dialog', { name: E['expert.tools.paste.title'] });
    await user.click(within(dialog).getByRole('button', { name: fill('expert.import.add', { count: 2 }) }));
    expect(await screen.findByText(fill('expert.import.added', { count: 2 }))).toBeInTheDocument();
    expect(screen.getByText(fill('expert.draft.count', { count: 2 }))).toBeInTheDocument();

    grid.focus();
    await user.keyboard('{Control>}z{/Control}');
    expect(screen.getByText(E['expert.draft.clean'])).toBeInTheDocument();
    await user.keyboard('{Control>}y{/Control}');
    await user.click(saveButton());
    await screen.findByText(fill('expert.saved', { count: 2 }));
    expect(opsOf(mock).map((o) => (o.transaction as Transaction).note).sort()).toEqual(['avtobus', 'taksi']);
    expect(opsOf(mock).every((o) => o.op === 'create')).toBe(true);
  });

  it('the paste preview keeps work: the backdrop never closes it, and Escape asks once something was changed', async () => {
    const { user, mock } = await open();
    const grid = await ready();
    const category = expenseCategory(mock);
    const block = ['Sana\tSumma\tToifa\tHisob\tIzoh', `10.11.2026\t-25 000\t${category.name}\tUzcard\ttaksi`, `11.11.2026\t-18 000\t${category.name}\tUzcard\tavtobus`].join('\n');

    // Nothing changed yet: Escape just closes.
    grid.focus();
    await user.paste(block);
    await screen.findByRole('dialog', { name: E['expert.tools.paste.title'] });
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());

    grid.focus();
    await user.paste(block);
    const dialog = await screen.findByRole('dialog', { name: E['expert.tools.paste.title'] });
    await user.pointer({ keys: '[MouseLeft]', target: dialog.parentElement! });
    expect(screen.getByRole('dialog', { name: E['expert.tools.paste.title'] })).toBe(dialog);

    // One row left out is work: Escape (and the close button) asks; «Davom etish» keeps it.
    await user.click(within(dialog).getByRole('checkbox', { name: `${E['expert.import.include']}: 2` }));
    expect(within(dialog).getByRole('button', { name: fill('expert.import.add', { count: 1 }) })).toBeInTheDocument();
    await user.keyboard('{Escape}');
    expect(within(dialog).getByRole('alert')).toHaveTextContent(E['expert.import.leave.text']);
    await user.click(within(dialog).getByRole('button', { name: E['expert.import.leave.stay'] }));
    expect(within(dialog).queryByRole('alert')).toBeNull();
    expect(within(dialog).getByRole('checkbox', { name: `${E['expert.import.include']}: 2` })).not.toBeChecked();

    await user.click(within(dialog).getByRole('button', { name: E['expert.dismiss'] }));
    await user.click(within(dialog).getByRole('button', { name: E['expert.import.leave.close'] }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(screen.getByText(E['expert.draft.clean'])).toBeInTheDocument();
  });

  it('duplicates: a group of two, keep one, the other is deleted on Save', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    // A copy of a saved expense, a minute later, entered before the screen opens.
    const get = async <T,>(path: string) => (await (await mock.fetch(new Request(`http://app.test${path}`))).json()) as T;
    const hid = (await get<{ households: { id: number }[] }>('/api/v1/me')).households[0]!.id;
    const page = await get<TransactionPage>(`/api/v1/households/${hid}/transactions?limit=100`);
    const original = page.items.find((t) => free(t) && t.note.length > 2 && Date.parse(t.occurredAt) < NOW.getTime() - 86_400_000)!;
    const created = await mock.fetch(
      new Request(`http://app.test/api/v1/households/${hid}/transactions`, {
        method: 'POST',
        body: JSON.stringify({
          type: 'expense',
          amountMinor: original.amountMinor,
          accountId: original.accountId,
          categoryId: original.categoryId,
          memberId: original.memberId,
          note: original.note,
          occurredAt: new Date(Date.parse(original.occurredAt) + 60_000).toISOString(),
          clientId: 'nusxa-1',
        }),
      }),
    );
    const copy = (await created.json()) as Transaction;
    mock.requests.splice(0);
    renderWithApp(<App />, mock.fetch, undefined, '/expert');
    await ready();

    await openTools(user);
    await user.click(screen.getByRole('button', { name: E['expert.tools.dup.open'] }));
    const groups = await screen.findAllByRole('button', { name: new RegExp(`^${E['expert.dup.open'].replace(/\{\w+\}/g, '.*')}$`) });
    expect(groups).toHaveLength(1);
    expect(groups[0]).toHaveTextContent(E['expert.dup.strong']);
    await user.click(groups[0]!);
    await user.click(screen.getByRole('button', { name: E['expert.dup.keepOne'] }));
    expect(await screen.findByText(fill('expert.multi.deleted', { count: 1 }))).toBeInTheDocument();

    await user.click(saveButton());
    const dialog = await confirmSave(user);
    expect(dialog).toHaveTextContent(fill('expert.saveConfirm.deletes', { count: 1 }));
    expect(dialog).toHaveTextContent(E['expert.saveConfirm.deleteNote']);
    await screen.findByText(fill('expert.saved', { count: 1 }));
    expect(opsOf(mock)).toEqual([{ op: 'delete', id: copy.id, expectedUpdatedAt: copy.updatedAt }]);
  });

  it('split: two equal parts by default, one row updated and one created', async () => {
    const { user, mock } = await open();
    await ready();
    const tx = loadedRows(mock).slice(0, 15).find(free)!;
    await user.click(cellOf(tx.id, 'amount'));
    await openTools(user);
    await user.click(screen.getByRole('button', { name: E['expert.tools.split.open'] }));
    const dialog = await screen.findByRole('dialog', { name: E['expert.split.title'] });
    expect(within(dialog).getByText(E['expert.split.balanceNote'])).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: E['expert.split.ok'] }));
    expect(await screen.findByText(fill('expert.split.done', { count: 2 }))).toBeInTheDocument();

    await user.click(saveButton());
    await screen.findByText(fill('expert.saved', { count: 2 }));
    const ops = opsOf(mock);
    const update = ops.find((o) => o.op === 'update')!;
    const create = ops.find((o) => o.op === 'create')!;
    expect(update).toMatchObject({ id: tx.id, patch: { amountMinor: expect.any(Number) as number } });
    const parts = [(update.patch as Transaction).amountMinor, (create.transaction as Transaction).amountMinor];
    expect(parts[0]! + parts[1]!).toBe(tx.amountMinor);
    expect(Math.abs(parts[0]! - parts[1]!)).toBeLessThanOrEqual(1);
    expect(create.transaction).toMatchObject({ type: 'expense', accountId: tx.accountId, categoryId: tx.categoryId, occurredAt: tx.occurredAt });
  });

  it('merge: the first saved row keeps the sum, the other is deleted', async () => {
    const { user, mock } = await open();
    await ready();
    const byAccount = new Map<number, Transaction[]>();
    for (const r of loadedRows(mock).slice(0, 15).filter(free)) byAccount.set(r.accountId ?? 0, [...(byAccount.get(r.accountId ?? 0) ?? []), r]);
    const [a, b] = [...byAccount.values()].find((list) => list.length >= 2)!;
    for (const r of [a!, b!]) await user.click(within(rowOf(r.id)).getByRole('checkbox', { name: E['expert.grid.selectRow'] }));
    await openTools(user);
    await user.click(screen.getByRole('button', { name: E['expert.tools.merge.open'] }));
    const dialog = await screen.findByRole('dialog', { name: fill('expert.merge.title', { count: 2 }) });
    await user.click(within(dialog).getByRole('button', { name: E['expert.merge.ok'] }));
    expect(await screen.findByText(fill('expert.merge.done', { count: 2 }))).toBeInTheDocument();

    await user.click(saveButton());
    expect(await confirmSave(user)).toHaveTextContent(`${fill('expert.saveConfirm.edits', { count: 1 })} · ${fill('expert.saveConfirm.deletes', { count: 1 })}`);
    await screen.findByText(fill('expert.saved', { count: 2 }));
    const [keeper, gone] = a!.id < b!.id ? [a!, b!] : [b!, a!];
    const ops = opsOf(mock);
    expect(ops).toContainEqual({ op: 'delete', id: gone.id, expectedUpdatedAt: gone.updatedAt });
    expect(ops.find((o) => o.op === 'update')).toMatchObject({ id: keeper.id, patch: { amountMinor: a!.amountMinor + b!.amountMinor } });
  });

  it('reconciliation: a balance column from the statement, a checkpoint, and the correction it leads to', async () => {
    const { user, mock } = await open();
    await ready();
    await openTools(user);
    await user.click(screen.getByRole('button', { name: E['expert.tools.rec.open'] }));
    expect(await screen.findByRole('columnheader', { name: E['expert.col.balance'] })).toBeInTheDocument();
    expect(await screen.findByText(E['expert.rec.matches'])).toBeInTheDocument();
    const call = mock.find('GET', /\/statement$/).at(-1)!;
    const accountId = Number(/accounts\/(\d+)\/statement/.exec(call.path)![1]);
    const statement = call.response as AccountStatement;
    const first = statement.lines[0]!;

    // The bank says 10 000 less right after the first row.
    await user.click(cellOf(first.transactionId, 'amount'));
    await user.type(screen.getByLabelText(E['expert.rec.bankBalance']), String((first.balanceMinor - 1_000_000) / 100));
    await user.click(screen.getByRole('button', { name: E['expert.rec.mark'] }));
    await user.click(await screen.findByRole('button', { name: E['expert.rec.adjust'] }));
    const confirm = await screen.findByRole('dialog', { name: E['expert.rec.adjust.title'] });
    await user.click(within(confirm).getByRole('button', { name: E['expert.rec.adjust.ok'] }));
    expect(await screen.findByText(E['expert.rec.adjusted'])).toBeInTheDocument();
    const adjust = mock.find('POST', new RegExp(`/accounts/${accountId}/adjust$`));
    expect(adjust).toHaveLength(1);
    expect(adjust[0]!.body).toEqual({ actualBalanceMinor: statement.closingBalanceMinor - 1_000_000, expectedBalanceMinor: statement.closingBalanceMinor, note: E['expert.rec.adjust.note'] });
  });

  it('reconciliation: if the account moves before the yes arrives, nothing is booked and the dialog asks again with new numbers', async () => {
    const { user, mock } = await open();
    await ready();
    await openTools(user);
    await user.click(screen.getByRole('button', { name: E['expert.tools.rec.open'] }));
    expect(await screen.findByText(E['expert.rec.matches'])).toBeInTheDocument();
    const call = mock.find('GET', /\/statement$/).at(-1)!;
    const accountId = Number(/accounts\/(\d+)\/statement/.exec(call.path)![1]);
    const statement = call.response as AccountStatement;
    const first = statement.lines[0]!;
    await user.click(cellOf(first.transactionId, 'amount'));
    await user.type(screen.getByLabelText(E['expert.rec.bankBalance']), String((first.balanceMinor - 1_000_000) / 100));
    await user.click(screen.getByRole('button', { name: E['expert.rec.mark'] }));
    await user.click(await screen.findByRole('button', { name: E['expert.rec.adjust'] }));
    let confirm = await screen.findByRole('dialog', { name: E['expert.rec.adjust.title'] });

    // Meanwhile someone records 5 000 spent from the account.
    const spent = await act(() =>
      mock.fetch(
        new Request(`http://app.test${householdBase(mock)}/transactions`, {
          method: 'POST',
          body: JSON.stringify({ type: 'expense', amountMinor: 500_000, accountId, categoryId: loadedRows(mock).find((r) => r.type === 'expense' && r.categoryId !== null)!.categoryId, clientId: 'boshqa-1' }),
        }),
      ),
    );
    expect(spent.status).toBe(201);

    await user.click(within(confirm).getByRole('button', { name: E['expert.rec.adjust.ok'] }));
    confirm = await screen.findByRole('dialog', { name: E['expert.rec.adjust.title'] });
    expect(within(confirm).getByText(E['expert.rec.adjust.changed'])).toBeInTheDocument();
    const adjust = mock.find('POST', new RegExp(`/accounts/${accountId}/adjust$`));
    expect(adjust.map((r) => r.status)).toEqual([409]);

    await user.click(within(confirm).getByRole('button', { name: E['expert.rec.adjust.ok'] }));
    expect(await screen.findByText(E['expert.rec.adjusted'])).toBeInTheDocument();
    const sent = mock.find('POST', new RegExp(`/accounts/${accountId}/adjust$`));
    expect(sent.map((r) => r.status)).toEqual([409, 200]);
    const now = statement.closingBalanceMinor - 500_000;
    expect(sent[1]!.body).toEqual({ actualBalanceMinor: now - 1_000_000, expectedBalanceMinor: now, note: E['expert.rec.adjust.note'] });
  });

  it('reconciliation: the date header flips the time order; the other headers say why they do not sort', async () => {
    const { user, mock } = await open();
    const grid = await ready();
    await openTools(user);
    await user.click(screen.getByRole('button', { name: E['expert.tools.rec.open'] }));
    expect(await screen.findByText(E['expert.rec.matches'])).toBeInTheDocument();
    const lines = (mock.find('GET', /\/statement$/).at(-1)!.response as AccountStatement).lines;
    const header = (name: string) => screen.getAllByRole('columnheader').find((h) => h.textContent?.startsWith(name))!;
    const firstRow = () => grid.querySelector<HTMLElement>('[data-row-key]')!.dataset.rowKey;

    expect(header(E['expert.col.date'])).toHaveAttribute('aria-sort', 'ascending');
    expect(firstRow()).toBe(`t${lines[0]!.transactionId}`);
    await user.click(within(header(E['expert.col.date'])).getByRole('button'));
    expect(header(E['expert.col.date'])).toHaveAttribute('aria-sort', 'descending');
    expect(firstRow()).toBe(`t${lines.at(-1)!.transactionId}`);

    // The amount header is no button here: its hint says why, and a click changes nothing.
    const amount = header(E['expert.col.amount']);
    expect(within(amount).queryByRole('button')).toBeNull();
    expect(within(amount).getByTitle(E['expert.rec.sortHint'])).toBeInTheDocument();
    await user.click(within(amount).getByTitle(E['expert.rec.sortHint']));
    expect(header(E['expert.col.date'])).toHaveAttribute('aria-sort', 'descending');
    expect(firstRow()).toBe(`t${lines.at(-1)!.transactionId}`);
  });
});

describe('leaving', () => {
  it('Back with unsaved changes asks first', async () => {
    const { user, mock } = await open();
    await ready();
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await editText(user, tx.id, 'note', 'Qoralama');
    await user.click(screen.getByRole('button', { name: E['expert.back'] }));
    const dialog = await screen.findByRole('dialog', { name: E['expert.leave.title'] });
    expect(dialog).toHaveTextContent(fill('expert.leave.body', { count: 1 }));
    await user.click(within(dialog).getByText(E['expert.leave.stay']));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(cellOf(tx.id, 'note')).toHaveTextContent('Qoralama');
  });

  it('an unsaved draft left behind (browser Back) is there again on return; logout clears it', async () => {
    const first = await open();
    await ready();
    const tx = loadedRows(first.mock).slice(0, 15).find(plain)!;
    await editText(first.user, tx.id, 'note', 'Qaytib keldim');
    first.view.unmount();

    const second = await open();
    await ready();
    expect(await screen.findByText(E['expert.restored'])).toBeInTheDocument();
    expect(cellOf(tx.id, 'note')).toHaveTextContent('Qaytib keldim');
    expect(screen.getByText(fill('expert.draft.count', { count: 1 }))).toBeInTheDocument();
    second.view.unmount();

    clearDrafts();
    await open();
    await ready();
    expect(cellOf(tx.id, 'note')).toHaveTextContent(tx.note);
    expect(screen.queryByText(E['expert.restored'])).toBeNull();
  });

  /** A way to move the router from outside the workbench (history, a link): the probe's navigate. */
  function withProbe() {
    const probe: { go: ReturnType<typeof useNavigate> | null } = { go: null };
    function Probe() {
      probe.go = useNavigate();
      return null;
    }
    return { probe, ui: () => <Probe /> };
  }

  it('changing the period replaces the history entry: Back leaves the workbench, never steps to the old period', async () => {
    const { probe, ui: Probe } = withProbe();
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(
      <>
        <App />
        <Probe />
      </>,
      mock.fetch,
      undefined,
      '/history',
    );
    await user.click(await screen.findByRole('link', { name: uz['history.expert'] }, { timeout: 5000 }));
    await ready();
    await user.click(screen.getByRole('button', { name: new RegExp(`^${E['expert.period.prev']}`) }));
    await waitFor(() => expect(screen.getByRole('button', { name: /avgust.*sentabr/i })).toBeInTheDocument());
    await act(() => probe.go!(-1));
    expect(await screen.findByRole('link', { name: uz['history.expert'] }, { timeout: 5000 })).toBeInTheDocument();
    expect(screen.queryByRole('grid')).toBeNull();
  });

  it('a URL that asks for another period while edits are unsaved asks first; "stay" keeps the period and the edits', async () => {
    const { probe, ui: Probe } = withProbe();
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(
      <>
        <App />
        <Probe />
      </>,
      mock.fetch,
      undefined,
      '/expert',
    );
    await ready();
    const tx = loadedRows(mock).slice(0, 15).find(plain)!;
    await editText(user, tx.id, 'note', 'Saqlanmagan');
    const listed = mock.find('GET', /\/transactions$/).length;

    await act(() => probe.go!('/expert?from=2026-09-01&to=2026-09-30'));
    const dialog = await screen.findByRole('dialog', { name: E['expert.periodGuard.title'] });
    expect(dialog).toHaveTextContent(fill('expert.periodGuard.body', { count: 1 }));
    // Nothing loaded for the other period, nothing dropped.
    expect(mock.find('GET', /\/transactions$/)).toHaveLength(listed);
    await user.click(within(dialog).getByText(E['expert.leave.stay']));
    expect(screen.getByRole('button', { name: /1-oktabr.*30-noyabr|oktabr.*noyabr/i })).toBeInTheDocument();
    expect(cellOf(tx.id, 'note')).toHaveTextContent('Saqlanmagan');
    expect(screen.getByText(fill('expert.draft.count', { count: 1 }))).toBeInTheDocument();
  });

  it('the workbench scales the page only while it is open: leaving restores the root font size', async () => {
    // 4K: the workbench defaults to 150 %.
    setWidth(3840);
    document.documentElement.style.fontSize = '';
    const { user } = await open({}, undefined, '/history');
    await user.click(await screen.findByRole('link', { name: uz['history.expert'] }, { timeout: 5000 }));
    await ready();
    expect(document.documentElement.style.fontSize).toBe('150%');
    await user.click(screen.getByRole('button', { name: E['expert.back'] }));
    await screen.findByRole('link', { name: uz['history.expert'] }, { timeout: 5000 });
    expect(document.documentElement.style.fontSize).toBe('');
  });
});
