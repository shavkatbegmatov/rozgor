import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { MockOptions } from '../../api/mock';
import type { Account, AccountCheckpoint, AccountStatement, Transaction, TransactionPage } from '../../api/types';
import { formatMoney } from '../../lib/money';
import { uz } from '../../i18n/uz';
import { recordingMock, renderWithApp } from '../../test/render';
import { clearDrafts } from './data/draftMemory';
import { uzExpert } from './strings';
import { signedMoney } from './table/markText';

/**
 * Durable checkpoints through the reconciliation panel over the seeded mock: stating the bank's
 * balance, marking the interval as reconciled, an edit that breaks it (warned before the save, named
 * after it) and the edit taken back; the server's refusals; the opening balance. The clock is fixed
 * (Date only) to 15 November 2026, 12:00 in Tashkent: a new checkpoint defaults to the end of that day.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const END_OF_TODAY = Date.parse('2026-11-15T19:00:00Z');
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
  clearDrafts();
});
afterEach(() => {
  vi.useRealTimers();
  setWidth(realWidth);
});

type Mock = ReturnType<typeof recordingMock>;
type User = ReturnType<typeof userEvent.setup>;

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
const loadedRows = (mock: Mock): Transaction[] => mock.find('GET', /\/transactions$/).flatMap((r) => (r.response as TransactionPage).items);
/** The account's oldest plain expense before the end of today: near the top of the reconciliation's grid (time order). */
const oldestPlain = (mock: Mock, accountId: number) =>
  [...loadedRows(mock)]
    .reverse()
    .find((r) => r.accountId === accountId && r.type === 'expense' && r.relatedId === null && !r.secret && r.debtId === null && r.confirmStatus === 'none' && Date.parse(r.occurredAt) < END_OF_TODAY)!;
/** Text as the DOM matchers compare it: spaces collapsed (money is grouped with no-break spaces). */
const norm = (text: string) => text.replace(/\s+/g, ' ');
const saveButton = () => screen.getByRole('button', { name: new RegExp(`^${E['expert.save']}`) });

async function editText(user: User, id: number, col: string, text: string) {
  await user.dblClick(cellOf(id, col));
  const input = await within(cellOf(id, col)).findByRole('textbox');
  await user.clear(input);
  await user.type(input, `${text}{Enter}`);
}

/** The workbench in a reconciliation of the first account, its statement read. */
async function reconciling(options: MockOptions = {}) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  renderWithApp(<App />, mock.fetch, undefined, '/expert');
  const grid = await screen.findByRole('grid', { name: E['expert.grid.label'] }, { timeout: 8000 });
  await waitFor(() => expect(grid.querySelector('[data-row-key]')).not.toBeNull());
  await user.click(screen.getByRole('tab', { name: E['expert.tab.tools'] }));
  await user.click(screen.getByRole('button', { name: E['expert.tools.rec.open'] }));
  expect(await screen.findByText(E['expert.rec.matches'])).toBeInTheDocument();
  const call = mock.find('GET', /\/statement$/).at(-1)!;
  const accountId = Number(/accounts\/(\d+)\/statement/.exec(call.path)![1]);
  const statement = call.response as AccountStatement;
  const account = (mock.find('GET', /\/accounts$/).at(-1)!.response as { items: Account[] }).items.find((a) => a.id === accountId)!;
  const base = /^\/api\/v1\/households\/\d+/.exec(call.path)![0];
  return { user, mock, accountId, account, statement, base };
}

/** "Nazorat nuqtasi qoʻyish" with this balance, at the end of the default day (today) or of `day`. */
async function addCheckpoint(user: User, balanceMinor: number, day?: string) {
  await user.click(await screen.findByRole('button', { name: E['expert.cp.add'] }));
  const form = await screen.findByRole('dialog', { name: E['expert.cp.addTitle'] });
  const dayInput = within(form).getByLabelText(E['expert.cp.day']);
  expect(dayInput).toHaveValue('2026-11-15');
  // A date input takes a whole value (typing it digit by digit passes through invalid ones).
  if (day) fireEvent.change(dayInput, { target: { value: day } });
  await user.type(within(form).getByLabelText(new RegExp(`^${E['expert.cp.balance']}`)), String(balanceMinor / 100));
  await user.click(within(form).getByRole('button', { name: E['common.save'] }));
  expect(await screen.findByText(E['expert.cp.created'])).toBeInTheDocument();
}

/** The account's balance at an instant (by default the end of today), from the statement (the app's own number). */
const balanceAtEndOfToday = (statement: AccountStatement, end = END_OF_TODAY) =>
  statement.lines.filter((l) => Date.parse(l.occurredAt) < end).at(-1)?.balanceMinor ?? statement.openingBalanceMinor;

const card = () => screen.getByRole('region', { name: E['expert.cp.title'] });
/** "N ta tekshirilmagan amal", whatever N. */
const UNMARKED = new RegExp(E['expert.cp.unmarked'].replace('{count}', '\\d+'));

describe('a durable checkpoint', () => {
  it('stated, balanced and reconciled; an edit in its interval is warned, breaks it and is named; taken back, it holds again', async () => {
    const { user, mock, accountId, statement } = await reconciling();
    await addCheckpoint(user, balanceAtEndOfToday(statement));
    // It adds up: one click marks the interval. Before the first marking every row is unmarked by
    // definition: no count of them, and no detail read for it.
    expect(within(card()).getAllByText(E['expert.cp.status.balanced']).length).toBeGreaterThan(0);
    expect(card()).not.toHaveTextContent(UNMARKED);
    expect(mock.find('GET', /\/checkpoints\/\d+$/)).toEqual([]);
    await user.click(within(card()).getByRole('button', { name: E['expert.cp.reconcile'] }));
    expect(await screen.findByText(/^Oraliq tekshirildi/)).toBeInTheDocument();
    const reconcile = mock.find('POST', /\/checkpoints\/\d+\/reconcile$/);
    expect(reconcile.map((r) => r.status)).toEqual([200]);
    const checkpoint = reconcile[0]!.response as AccountCheckpoint;
    expect(checkpoint.status).toBe('reconciled');

    // The grid: the account's rows carry the mark, and the checkpoint is a line after the rows it counts.
    const target = oldestPlain(mock, accountId);
    await waitFor(() => expect(cellOf(target.id, 'mark')).toHaveTextContent(E['expert.mark.ok']));

    // An amount changed in the draft: the row warns, and the save says what it costs.
    const before = target.amountMinor / 100;
    await editText(user, target.id, 'amount', String(before + 10));
    expect(cellOf(target.id, 'mark')).toHaveTextContent(E['expert.mark.lose']);
    await user.click(saveButton());
    const dialog = await screen.findByRole('dialog', { name: E['expert.saveConfirm.title'] });
    expect(dialog).toHaveTextContent(fill('expert.saveConfirm.marks', { count: 1 }));
    await user.click(within(dialog).getByRole('button', { name: E['expert.save'] }));
    await screen.findByText(fill('expert.saved', { count: 1, left: 0 }));

    // Broken, and the detail names the row with what was confirmed and what it is now.
    expect(await within(card()).findByText(E['expert.cp.brokenHint'])).toBeInTheDocument();
    const change = await within(card()).findByRole('button', { name: new RegExp(E['expert.cp.change.changed']) });
    const currency = statement.currency;
    expect(change).toHaveTextContent(norm(signedMoney(-target.amountMinor, currency)));
    expect(change).toHaveTextContent(norm(fill('expert.cp.current', { value: signedMoney(-(target.amountMinor + 1000), currency) })));
    await waitFor(() => expect(cellOf(target.id, 'mark')).toHaveTextContent(E['expert.mark.broken']));
    // The named row, pinned: the grid narrows to it.
    await user.click(change);
    await waitFor(() => expect(document.querySelectorAll('[data-row-key]')).toHaveLength(1));
    expect(rowOf(target.id)).toBeInTheDocument();

    // The amount put back: the mark holds again, and so does the checkpoint — no re-reconciling needed.
    await editText(user, target.id, 'amount', String(before));
    expect(cellOf(target.id, 'mark')).toHaveTextContent(E['expert.mark.ok']);
    await user.click(saveButton());
    await screen.findByText(fill('expert.saved', { count: 1, left: 0 }));
    await waitFor(() => expect(within(card()).queryByText(E['expert.cp.brokenHint'])).toBeNull());
    expect(within(card()).getByRole('button', { name: E['expert.cp.unreconcile'] })).toBeInTheDocument();
    expect(mock.find('POST', /\/reconcile$/)).toHaveLength(1);

    // Newest first, the checkpoint (end of today, after every row) is the grid's first line; it picks itself.
    await user.click(screen.getByRole('button', { name: E['expert.pinned.clear'] }));
    const date = screen.getAllByRole('columnheader').find((h) => h.textContent?.startsWith(E['expert.col.date']))!;
    await user.click(within(date).getByRole('button'));
    // The line is named by what it shows ("Nazorat nuqtasi · <date> …").
    const line = await screen.findByRole('gridcell', { name: new RegExp(`^${E['expert.cp.line'].split('{')[0]}`) });
    expect(line.closest('[role="row"]')).toHaveAttribute('aria-rowindex', '2');
    // A whole story in one test (two saves, a reconciliation, a dozen reads): more than the default 5 s under a full run.
  }, 20_000);

  it('a reconciliation the ledger no longer adds up to: refused, with the numbers', async () => {
    const { user, mock, accountId, statement, base } = await reconciling();
    await addCheckpoint(user, balanceAtEndOfToday(statement));
    expect(within(card()).getByRole('button', { name: E['expert.cp.reconcile'] })).toBeInTheDocument();

    // Meanwhile someone records 5 000 spent from the account inside the interval.
    const category = loadedRows(mock).find((r) => r.type === 'expense' && r.categoryId !== null)!.categoryId;
    const spent = await act(() =>
      mock.fetch(
        new Request(`http://app.test${base}/transactions`, {
          method: 'POST',
          body: JSON.stringify({ type: 'expense', amountMinor: 500_000, accountId, categoryId: category, occurredAt: '2026-11-10T07:00:00Z', clientId: 'boshqa-1' }),
        }),
      ),
    );
    expect(spent.status).toBe(201);

    await user.click(within(card()).getByRole('button', { name: E['expert.cp.reconcile'] }));
    const alert = await within(card()).findByRole('alert');
    const refused = mock.find('POST', /\/reconcile$/)[0]!;
    expect(refused.status).toBe(409);
    const details = (refused.response as { error: { code: string; details: { ledgerDeltaMinor: number; statedDeltaMinor: number; diffMinor: number } } }).error;
    expect(details.code).toBe('balance_mismatch');
    const d = details.details;
    expect(d.diffMinor).toBe(-500_000);
    expect(alert).toHaveTextContent(
      norm(fill('expert.cp.mismatch', { ledger: signedMoney(d.ledgerDeltaMinor, statement.currency), stated: signedMoney(d.statedDeltaMinor, statement.currency), diff: signedMoney(d.diffMinor, statement.currency) })),
    );
    // Everything is read again: the checkpoint now shows the difference.
    expect(await within(card()).findByText(E['expert.cp.openHint'])).toBeInTheDocument();
  });

  it('an interval with more rows than one reconciliation takes: told to split it', async () => {
    const { user, statement } = await reconciling({ reconcileLimit: 2 });
    await addCheckpoint(user, balanceAtEndOfToday(statement));
    await user.click(within(card()).getByRole('button', { name: E['expert.cp.reconcile'] }));
    // The limit the refusal names (lowered here; 20 000 on the server).
    expect(await within(card()).findByRole('alert')).toHaveTextContent(fill('expert.cp.tooMany', { max: 2 }));
  });

  it('a checkpoint inside a reconciled interval: calm guidance, the rows it took over counted, not listed', async () => {
    const { user, mock, statement } = await reconciling();
    await addCheckpoint(user, balanceAtEndOfToday(statement));
    await user.click(within(card()).getByRole('button', { name: E['expert.cp.reconcile'] }));
    expect(await screen.findByText(/^Oraliq tekshirildi/)).toBeInTheDocument();

    // The bank's balance at the end of 5 November: the rows up to then now belong to this checkpoint.
    await addCheckpoint(user, balanceAtEndOfToday(statement, Date.parse('2026-11-05T19:00:00Z')), '2026-11-05');
    const SPLIT = new RegExp(`^${E['expert.cp.split'].split(':')[0]}`);
    const split = await within(card()).findByText(SPLIT);
    const fresh = (mock.find('GET', /\/checkpoints$/).at(-1)!.response as { items: AccountCheckpoint[] }).items.find((c) => c.reconciledAt === null)!;
    expect(fresh.interval.marks).toMatchObject({ ok: 0, changed: 0, deleted: 0, unmarked: 0 });
    expect(fresh.interval.marks.moved).toBeGreaterThan(0);
    expect(split).toHaveTextContent(fill('expert.cp.split', { count: fresh.interval.marks.moved }));
    // The detail is read, and every change in it is the boundary moving: nothing is named one by one,
    // nothing is counted twice, and the rows are not "unreconciled".
    await waitFor(() => expect(mock.find('GET', /\/checkpoints\/\d+$/).length).toBeGreaterThan(0));
    expect(within(card()).queryByText(E['expert.cp.changes'])).toBeNull();
    expect(within(card()).queryByRole('button', { name: new RegExp(E['expert.cp.change.moved']) })).toBeNull();
    expect(card()).not.toHaveTextContent(new RegExp(E['expert.cp.boundary'].replace('{count}', '\\d+')));
    expect(card()).not.toHaveTextContent(UNMARKED);
    expect(within(card()).queryByRole('button', { name: E['expert.cp.showRows'] })).toBeNull();

    // One click moves the marks here.
    await user.click(within(card()).getByRole('button', { name: E['expert.cp.reconcile'] }));
    await waitFor(() => expect(within(card()).getByRole('button', { name: E['expert.cp.unreconcile'] })).toBeInTheDocument());
    expect(within(card()).queryByText(SPLIT)).toBeNull();
  });
});

describe('the opening balance', () => {
  it('refused while the draft has changes; otherwise written at once through the batch, the new balance shown first', async () => {
    const { user, mock, accountId, account } = await reconciling();
    const section = screen.getByRole('region', { name: E['expert.opening.title'] });
    const change = within(section).getByRole('button', { name: E['expert.opening.change'] });
    await waitFor(() => expect(change).toBeEnabled());

    // A draft: the button waits for it to be saved or discarded.
    await editText(user, oldestPlain(mock, accountId).id, 'note', 'Qoralama');
    expect(change).toBeDisabled();
    expect(within(section).getByText(E['expert.rec.adjustNeedsEmpty'])).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: new RegExp(`^${E['expert.undo']} \\(`) }));
    await waitFor(() => expect(change).toBeEnabled());

    const opening = (mock.find('GET', /\/transactions$/).find((r) => r.query.get('type') === 'opening')!.response as TransactionPage).items[0]!;
    await user.click(change);
    const dialog = await screen.findByRole('dialog', { name: E['expert.opening.title'] });
    const amount = within(dialog).getByLabelText(new RegExp(`^${E['expert.opening.amount']}`));
    await user.clear(amount);
    await user.type(amount, String((opening.amountMinor + 100_000) / 100));
    expect(dialog).toHaveTextContent(norm(fill('expert.opening.preview', { from: formatMoney(account.balanceMinor, account.currency), to: formatMoney(account.balanceMinor + 100_000, account.currency) })));
    await user.click(within(dialog).getByRole('button', { name: E['expert.opening.apply'] }));
    expect(await screen.findByText(E['expert.opening.done'])).toBeInTheDocument();

    const batch = mock.find('POST', /\/transactions\/batch$/);
    expect(batch).toHaveLength(1);
    expect(batch[0]!.body).toEqual({ operations: [{ op: 'update', id: opening.id, expectedUpdatedAt: opening.updatedAt, patch: { amountMinor: opening.amountMinor + 100_000, occurredAt: expect.any(String) as string } }] });
    // The day and time it had are kept.
    expect(Date.parse((batch[0]!.body as { operations: { patch: { occurredAt: string } }[] }).operations[0]!.patch.occurredAt)).toBe(Date.parse(opening.occurredAt));
  });
});
