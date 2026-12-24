import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import type { Account, Category, StatementRule } from '../../api/types';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';
import { clearDrafts } from './data/draftMemory';
import { translateExpert, type ExpertT } from './i18n';

/**
 * «Izoh qoidalari» over the seeded mock: a rule saved from a statement row, the transfer rule's
 * question, the rule followed by a statement opened later in a fresh app, the manager (edit with its
 * live preview, delete, an unusable rule, a duplicate), and rules that cannot be read. All notes and
 * amounts are made up. The clock is fixed (Date only) to 15 November 2026.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const t: ExpertT = (key, params) => translateExpert('uz', key, params);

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

type Mock = ReturnType<typeof recordingMock>;

async function call(fetch: FetchLike, method: string, path: string, body?: unknown) {
  const res = await fetch(new Request(`http://app.test${path}`, { method, body: body === undefined ? undefined : JSON.stringify(body) }));
  return (res.status === 204 ? null : await res.json()) as Record<string, unknown> & { items?: unknown[] };
}

/** The seeded household, as the server gives it (rules are written straight to the mock). */
async function household(mock: Mock) {
  const me = await call(mock.fetch, 'GET', '/api/v1/me');
  const hid = (me.households as { id: number }[])[0]!.id;
  const base = `/api/v1/households/${hid}`;
  const accounts = (await call(mock.fetch, 'GET', `${base}/accounts`)).items as Account[];
  const categories = (await call(mock.fetch, 'GET', `${base}/categories`)).items as Category[];
  const category = (name: string) => categories.find((c) => c.name === name)!;
  const rule = async (body: Record<string, unknown>) => (await call(mock.fetch, 'POST', `${base}/statement-rules`, body)) as unknown as StatementRule;
  const members = (await call(mock.fetch, 'GET', base)).members as { id: number; displayName: string }[];
  // As the workbench names an account: "Humo karta · Dilnoza" for a personal one.
  const label = (a: Account) => {
    const owner = members.find((m) => m.id === a.ownerMemberId);
    return owner ? `${a.name} · ${owner.displayName}` : a.name;
  };
  const humo = accounts.find((a) => a.name === 'Humo karta')!;
  return { hid, base, humo, humoLabel: label(humo), uzcard: accounts.find((a) => a.name === 'Uzcard')!, category, rule };
}

async function startApp(fetch: FetchLike) {
  const rendered = renderWithApp(<App />, fetch, undefined, '/expert');
  const grid = await screen.findByRole('grid', { name: t('expert.grid.label') }, { timeout: 8000 });
  await waitFor(() => expect(grid.querySelector('[data-row-key]')).not.toBeNull());
  return rendered;
}

/** Opens «Bank koʻchirmasi» for the Humo card with these rows (`sana;vaqt;summa;izoh`) and goes to the review. */
async function openStatement(user: UserEvent, lines: string[]) {
  await user.click(screen.getByRole('tab', { name: t('expert.tab.tools') }));
  await user.click(screen.getByRole('button', { name: t('expert.tools.stmt.open') }));
  const dialog = await screen.findByRole('dialog', { name: t('expert.stmt.title') }, { timeout: 8000 });
  const account = within(dialog).getByRole('combobox', { name: t('expert.stmt.account') });
  await user.clear(account);
  await user.type(account, 'Humo');
  await user.click(await screen.findByRole('option', { name: /^Humo karta/ }));
  await user.click(within(dialog).getByLabelText(t('expert.stmt.text')));
  await user.paste(['sana;vaqt;summa;izoh', ...lines].join('\n'));
  await user.click(within(dialog).getByRole('button', { name: t('expert.stmt.read') }));
  await user.click(await within(dialog).findByRole('button', { name: t('expert.stmt.toReview') }));
  return dialog;
}

/** A new row of the review by its number in the pasted table (the header is row 1). */
async function rowOf(dialog: HTMLElement, n: number) {
  const picker = await within(dialog).findByRole('combobox', { name: (name) => name.startsWith(`${t('expert.stmt.fresh.target')}: ${t('expert.stmt.rowNo', { n })},`) });
  return { li: picker.closest('li')!, picker };
}

async function pick(user: UserEvent, picker: HTMLElement, option: string | RegExp) {
  await user.click(picker);
  await user.click(screen.getByRole('option', { name: option }));
}

const savedRules = (mock: Mock) => mock.find('POST', /\/statement-rules$/).concat(mock.find('PATCH', /\/statement-rules\/\d+$/));

// Two rows of one day: neither can be taken for another amount of a seeded row (that needs one
// statement row of the day), so both are new.
const day = '2026-11-03';

describe('saving a rule from a row', () => {
  it('a category: saved at once, its rows read «qoidadan» — and a statement opened later follows it', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const h = await household(mock);
    const transport = h.category('Transport');
    const first = await startApp(mock.fetch);
    const dialog = await openStatement(user, [`${day};10:00;-123456;Oziq market 1`, `${day};18:00;-65432;OZIQ MARKET 2`]);

    const row = await rowOf(dialog, 2);
    await pick(user, row.picker, /^Transport/);
    expect(within(row.li).getByText(t('expert.stmt.from.row'))).toBeInTheDocument();
    await user.click(within(row.li).getByRole('button', { name: t('expert.rules.fromRow') }));

    // Both rows of the note now follow the rule (the row's own pick only repeated it and went).
    await waitFor(() => expect(within(dialog).getAllByRole('button', { name: t('expert.stmt.from.rule') })).toHaveLength(2));
    const [post] = savedRules(mock);
    expect(post).toMatchObject({ method: 'POST', status: 201, body: { kind: 'expense', match: 'exact', text: 'Oziq market 1', accountId: null, categoryId: transport.id } });
    expect(within(dialog).getByRole('button', { name: t('expert.rules.open', { count: 1 }) })).toBeInTheDocument();
    // A category rule asks nothing; nothing of it reaches browser storage.
    expect(within(dialog).queryByText(t('expert.rules.askWhy'))).toBeNull();
    for (const store of [localStorage, sessionStorage]) expect(JSON.stringify({ ...store }).toLowerCase()).not.toContain('oziq market');

    // A new app (rules read again from the server) and another statement.
    first.unmount();
    clearDrafts();
    await startApp(mock.fetch);
    const later = await openStatement(user, [`2026-11-05;09:00;-77777;OZIQ MARKET #77`, `2026-11-05;19:00;-88888;Boshqa joy`]);
    const next = await rowOf(later, 2);
    expect(within(next.li).getByRole('button', { name: t('expert.stmt.from.rule') })).toBeInTheDocument();
    expect(next.picker).toHaveValue('Transport');
    const other = await rowOf(later, 3);
    expect(within(other.li).queryByRole('button', { name: t('expert.stmt.from.rule') })).toBeNull();
  }, 30_000);

  it('a transfer: asked first (cancel writes nothing), then scoped to the card; the list warns about it', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const h = await household(mock);
    await startApp(mock.fetch);
    const dialog = await openStatement(user, [`${day};10:00;-123456;P2P Uzcard`, `${day};18:00;-65432;P2P Uzcard`]);

    const row = await rowOf(dialog, 2);
    const target = t('expert.stmt.fresh.transferOut', { account: 'Uzcard · Jasur' });
    await pick(user, row.picker, target);
    const save = within(row.li).getByRole('button', { name: t('expert.rules.fromRow') });
    await user.click(save);
    const ask = t('expert.rules.askOut', { statement: h.humoLabel, note: 'P2P Uzcard', target });
    expect(within(row.li).getByText(ask)).toBeInTheDocument();
    expect(within(row.li).getByText(t('expert.rules.askWhy'))).toBeInTheDocument();
    expect(within(row.li).getByRole('button', { name: t('expert.rules.askYes') })).toHaveFocus();
    await user.click(within(row.li).getByRole('button', { name: t('common.cancel') }));
    expect(within(row.li).queryByText(ask)).toBeNull();
    expect(save).toHaveFocus();
    expect(savedRules(mock)).toEqual([]);

    await user.click(save);
    await user.click(within(row.li).getByRole('button', { name: t('expert.rules.askYes') }));
    await waitFor(() => expect(within(dialog).getAllByRole('button', { name: t('expert.stmt.from.rule') })).toHaveLength(2));
    expect(savedRules(mock)[0]).toMatchObject({ status: 201, body: { kind: 'expense', match: 'exact', text: 'P2P Uzcard', accountId: h.humo.id, transferAccountId: h.uzcard.id } });
    expect(within(dialog).getByText(t('expert.rules.transfers', { count: 2 }))).toBeInTheDocument();
    // Still told before anything is added: Jasur will be asked to confirm both.
    expect(within(dialog).getByText(t('expert.confirm.notice', { count: 2, names: t('expert.confirm.member', { name: 'Jasur', count: 2 }) }))).toBeInTheDocument();
  }, 30_000);
});

describe('saving a rule from a note', () => {
  it('a transfer picked for the note: named as the bank mostly writes it, asked first, then every row follows the rule', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const h = await household(mock);
    await startApp(mock.fetch);
    const dialog = await openStatement(user, [`${day};10:00;-123456;P2P Uzcard 9`, `${day};12:00;-65432;P2P Uzcard`, `${day};18:00;-7777;P2P Uzcard`]);
    await user.click(await within(dialog).findByRole('radio', { name: t('expert.stmt.fresh.view.notes', { count: 1 }) }));
    const picker = within(dialog).getByRole('combobox', { name: `${t('expert.stmt.fresh.target')}: P2P Uzcard, ${t('expert.stmt.fresh.groupRows', { count: 3 })}` });
    const target = t('expert.stmt.fresh.transferOut', { account: 'Uzcard · Jasur' });
    await pick(user, picker, target);
    const line = within(picker.closest('li')!);
    expect(line.getByText(t('expert.stmt.from.note'))).toBeInTheDocument();
    await user.click(line.getByRole('button', { name: t('expert.rules.fromRow') }));
    expect(line.getByText(t('expert.rules.askOut', { statement: h.humoLabel, note: 'P2P Uzcard', target }))).toBeInTheDocument();
    expect(savedRules(mock)).toEqual([]);
    await user.click(line.getByRole('button', { name: t('expert.rules.askYes') }));

    // The note's own pick only repeated the rule and went; the keyboard stays on the line.
    const fromRule = await line.findByRole('button', { name: t('expert.stmt.from.rule') });
    await waitFor(() => expect(fromRule).toHaveFocus());
    expect(picker).toHaveValue(target);
    expect(savedRules(mock)[0]).toMatchObject({ status: 201, body: { kind: 'expense', match: 'exact', text: 'P2P Uzcard', accountId: h.humo.id, transferAccountId: h.uzcard.id } });
    expect(within(dialog).getByText(t('expert.rules.transfers', { count: 3 }))).toBeInTheDocument();
    expect(within(dialog).getByText(t('expert.stmt.fresh.progressDone', { count: 3 }))).toBeInTheDocument();
  }, 30_000);
});

describe('the rules manager', () => {
  it('opens on the rule a row follows; edits with a live preview, shows an unusable rule, refuses a duplicate, deletes', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const h = await household(mock);
    const transport = h.category('Transport');
    const market = await h.rule({ kind: 'expense', match: 'exact', text: 'Oziq market', categoryId: transport.id });
    // An unusable one: its category goes to the archive.
    const gone = await call(mock.fetch, 'POST', `${h.base}/categories`, { kind: 'expense', name: 'Vaqtincha' });
    await h.rule({ kind: 'expense', match: 'exact', text: 'Eski joy', categoryId: gone.id });
    await call(mock.fetch, 'PATCH', `${h.base}/categories/${gone.id as number}`, { archived: true });
    const makro = await h.rule({ kind: 'expense', match: 'exact', text: 'Makro', categoryId: transport.id });

    await startApp(mock.fetch);
    const dialog = await openStatement(user, [`${day};10:00;-123456;Oziq market`, `${day};12:00;-65432;Oziq market filial`, `${day};18:00;-11111;Eski joy`]);
    const eski = await rowOf(dialog, 4);
    expect(within(eski.li).queryByRole('button', { name: t('expert.stmt.from.rule') })).toBeNull();
    const filial = await rowOf(dialog, 3);
    expect(within(filial.li).queryByRole('button', { name: t('expert.stmt.from.rule') })).toBeNull();

    // From the row: the manager, on that rule.
    const first = await rowOf(dialog, 2);
    await user.click(within(first.li).getByRole('button', { name: t('expert.stmt.from.rule') }));
    const panel = await within(dialog).findByRole('region', { name: t('expert.rules.title') });
    expect(document.activeElement).toBe(panel.querySelector(`[data-rule-id="${market.id}"]`));
    expect(within(panel).getByText(t('expert.rules.problem', { why: t('expert.rules.problem.category_archived') }))).toBeInTheDocument();

    // Edit: «izohda bor» now matches both market rows; the preview says so before anything is saved.
    await user.click(within(panel).getByRole('button', { name: `${t('expert.rules.edit')}: Oziq market` }));
    expect(within(panel).getByText(t('expert.rules.preview', { count: 1 }))).toBeInTheDocument();
    await user.click(within(panel).getByRole('radio', { name: t('expert.rules.matchOption.contains') }));
    expect(within(panel).getByText(t('expert.rules.preview', { count: 2 }))).toBeInTheDocument();
    expect(within(panel).getByText('«Oziq market filial»')).toBeInTheDocument();
    await user.click(within(panel).getByRole('button', { name: t('expert.rules.save') }));
    await waitFor(() => expect(mock.find('PATCH', /\/statement-rules\/\d+$/)).toHaveLength(1));
    expect(mock.find('PATCH', /\/statement-rules\/\d+$/)[0]).toMatchObject({ path: `${h.base}/statement-rules/${market.id}`, status: 200, body: { match: 'contains' } });
    expect(await within(panel).findByText(t('expert.rules.wins', { count: 2 }))).toBeInTheDocument();

    // Makro made into the same rule as the market one: refused here, and the way to see it.
    await user.click(within(panel).getByRole('button', { name: `${t('expert.rules.edit')}: Makro` }));
    const text = within(panel).getByLabelText(t('expert.rules.text'));
    await user.clear(text);
    await user.type(text, 'OZIQ  market');
    await user.click(within(panel).getByRole('radio', { name: t('expert.rules.matchOption.contains') }));
    await user.click(within(panel).getByRole('button', { name: t('expert.rules.save') }));
    expect(within(panel).getByText(t('expert.rules.err.exists'))).toBeInTheDocument();
    expect(mock.find('PATCH', /\/statement-rules\/\d+$/)).toHaveLength(1);
    await user.click(within(panel).getByRole('button', { name: t('expert.rules.show') }));
    await waitFor(() => expect(document.activeElement).toBe(panel.querySelector(`[data-rule-id="${market.id}"]`)));

    // Delete Makro: asked once, then gone.
    await user.click(within(panel).getByRole('button', { name: `${t('expert.rules.delete')}: Makro` }));
    await user.click(within(panel).getByRole('button', { name: t('expert.rules.deleteYes') }));
    await waitFor(() => expect(within(panel).queryByText('«Makro»')).toBeNull());
    expect(mock.find('DELETE', /\/statement-rules\/\d+$/)[0]).toMatchObject({ path: `${h.base}/statement-rules/${makro.id}`, status: 204 });

    // Escape closes the manager, not the dialog; focus goes back to where it was opened.
    await user.keyboard('{Escape}');
    await waitFor(() => expect(within(dialog).queryByRole('region', { name: t('expert.rules.title') })).toBeNull());
    expect(screen.getByRole('dialog', { name: t('expert.stmt.title') })).toBeInTheDocument();
    const after = await rowOf(dialog, 3);
    expect(within(after.li).getByRole('button', { name: t('expert.stmt.from.rule') })).toBeInTheDocument();
    expect(document.activeElement).toBe(within((await rowOf(dialog, 2)).li).getByRole('button', { name: t('expert.stmt.from.rule') }));
  }, 30_000);

  it('a new rule: a transfer makes it the card’s; invalid text is said before anything is sent', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const h = await household(mock);
    await startApp(mock.fetch);
    const dialog = await openStatement(user, [`${day};10:00;-123456;Click P2P 1`, `${day};18:00;-65432;Click P2P 2`]);
    await user.click(await within(dialog).findByRole('button', { name: t('expert.rules.open', { count: 0 }) }));
    const panel = await within(dialog).findByRole('region', { name: t('expert.rules.title') });
    expect(within(panel).getByText(t('expert.rules.empty'))).toBeInTheDocument();
    await user.click(within(panel).getByRole('button', { name: t('expert.rules.new') }));
    const text = within(panel).getByLabelText(t('expert.rules.text'));
    expect(text).toHaveFocus();
    await user.click(within(panel).getByRole('radio', { name: t('expert.rules.matchOption.contains') }));
    await user.type(text, 'cl');
    await user.click(within(panel).getByRole('button', { name: t('expert.rules.save') }));
    expect(within(panel).getByText(t('expert.rules.v.too_short', { min: 3 }))).toBeInTheDocument();
    expect(within(panel).getByText(t('expert.rules.v.target'))).toBeInTheDocument();
    expect(savedRules(mock)).toEqual([]);

    await user.type(text, 'ick p2p');
    expect(within(panel).getByText(t('expert.rules.preview', { count: 2 }))).toBeInTheDocument();
    await pick(user, within(panel).getByRole('combobox', { name: t('expert.stmt.fresh.target') }), t('expert.stmt.fresh.transferOut', { account: 'Uzcard · Jasur' }));
    expect(within(panel).getByRole('combobox', { name: t('expert.rules.scope') })).toHaveValue(h.humoLabel);
    await user.click(within(panel).getByRole('button', { name: t('expert.rules.save') }));
    await waitFor(() => expect(savedRules(mock)).toHaveLength(1));
    expect(savedRules(mock)[0]).toMatchObject({ status: 201, body: { kind: 'expense', match: 'contains', text: 'click p2p', accountId: h.humo.id, transferAccountId: h.uzcard.id } });
    await user.click(within(panel).getByRole('button', { name: t('expert.rules.back') }));
    await waitFor(() => expect(within(dialog).getAllByRole('button', { name: t('expert.stmt.from.rule') })).toHaveLength(2));
    expect(within(dialog).getByText(t('expert.rules.transfers', { count: 2 }))).toBeInTheDocument();
  }, 30_000);
});

describe('rules that cannot be read', () => {
  it('says so, plans the rows without them, and tries again', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const h = await household(mock);
    await h.rule({ kind: 'expense', match: 'exact', text: 'Oziq market', categoryId: h.category('Transport').id });
    let failing = true;
    const fetch: FetchLike = (request) =>
      failing && request.method === 'GET' && new URL(request.url).pathname.endsWith('/statement-rules')
        ? Promise.resolve(jsonResponse(500, { error: { code: 'internal', message: 'x' } }))
        : mock.fetch(request);
    await startApp(fetch);
    const dialog = await openStatement(user, [`${day};10:00;-123456;Oziq market`, `${day};18:00;-65432;Boshqa joy`]);
    expect(await within(dialog).findByText(t('expert.rules.loadFailed'))).toBeInTheDocument();
    const row = await rowOf(dialog, 2);
    expect(within(row.li).queryByRole('button', { name: t('expert.stmt.from.rule') })).toBeNull();

    failing = false;
    await user.click(within(dialog).getByRole('button', { name: t('common.retry') }));
    await waitFor(() => expect(within(dialog).queryByText(t('expert.rules.loadFailed'))).toBeNull());
    expect(within((await rowOf(dialog, 2)).li).getByRole('button', { name: t('expert.stmt.from.rule') })).toBeInTheDocument();
  }, 30_000);
});
