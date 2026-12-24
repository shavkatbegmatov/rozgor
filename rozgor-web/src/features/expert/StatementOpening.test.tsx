import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { Account, TransactionPage } from '../../api/types';
import { formatMoney } from '../../lib/money';
import { recordingMock, renderWithApp } from '../../test/render';
import { clearDrafts } from './data/draftMemory';
import { translateExpert, type ExpertT } from './i18n';

/**
 * Older history from a statement over the seeded mock: a card added to the app today with what it held,
 * and the bank's rows since 5 November. The dialog offers to move the opening balance to the
 * statement's start with the bank's balance there (written at once, after a confirmation); with the
 * statement's rows saved, the account's current balance is the one it was opened with. The clock is
 * fixed (Date only) to 15 November 2026.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const t: ExpertT = (key, params) => translateExpert('uz', key, params);
/** What the card held when it was added to the app, in tiyin. */
const OPENED = 630_000_000;
const norm = (text: string) => text.replace(/\s+/g, ' ');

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

describe('older history from a statement', () => {
  it('moves the opening balance to the statement’s start; with the rows saved the card holds what it was opened with', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    const api = async (path: string, body?: unknown) =>
      (await (await mock.fetch(new Request(`http://localhost/api/v1${path}`, body ? { method: 'POST', body: JSON.stringify(body), headers: { 'Content-Type': 'application/json' } } : {}))).json()) as unknown;
    const hid = ((await api('/households')) as { items: { id: number }[] }).items[0]!.id;
    await api(`/households/${hid}/accounts`, { name: 'Yangi karta', type: 'card', currency: 'UZS', openingBalanceMinor: OPENED });
    renderWithApp(<App />, mock.fetch, undefined, '/expert');
    const grid = await screen.findByRole('grid', { name: t('expert.grid.label') }, { timeout: 8000 });
    await waitFor(() => expect(grid.querySelector('[data-row-key]')).not.toBeNull());
    const card = () => (mock.find('GET', /\/accounts$/).at(-1)!.response as { items: Account[] }).items.find((a) => a.name === 'Yangi karta')!;
    expect(card().balanceMinor).toBe(OPENED);

    await user.click(screen.getByRole('tab', { name: t('expert.tab.tools') }));
    await user.click(screen.getByRole('button', { name: t('expert.tools.stmt.open') }));
    const dialog = await screen.findByRole('dialog', { name: t('expert.stmt.title') }, { timeout: 8000 });
    const picker = within(dialog).getByRole('combobox', { name: t('expert.stmt.account') });
    await user.clear(picker);
    await user.type(picker, 'Yangi');
    await user.click(await screen.findByRole('option', { name: /^Yangi karta/ }));
    await user.click(within(dialog).getByLabelText(t('expert.stmt.text')));
    // The bank had 6 343 000 before the first row; the last one leaves what the card was opened with.
    await user.paste(['sana;vaqt;summa;qoldiq;izoh', '2026-11-05;10:00;-25000;6318000;taksi', '2026-11-14;11:00;-18000;6300000;avtobus'].join('\n'));
    await user.click(within(dialog).getByRole('button', { name: t('expert.stmt.read') }));
    await user.click(await within(dialog).findByRole('button', { name: t('expert.stmt.toReview') }));

    const section = await within(dialog).findByRole('region', { name: t('expert.opening.title') });
    const opening = (mock.find('GET', /\/transactions$/).find((r) => r.query.get('type') === 'opening')!.response as TransactionPage).items[0]!;
    expect(opening).toMatchObject({ accountId: card().id, amountMinor: OPENED });
    expect(within(section).getByText(t('expert.stmt.op.why', { date: '15.11.2026' }))).toBeInTheDocument();
    expect(norm(section.textContent)).toContain(norm(`${t('expert.stmt.op.to')}05.11.2026${formatMoney(634_300_000, 'UZS')}`));
    expect(within(section).getByText(t('expert.stmt.op.interim'))).toBeInTheDocument();
    expect(within(section).queryByText(t('expert.stmt.op.hole', { date: '15.11.2026' }))).toBeNull();

    // Nothing is written before the confirmation.
    await user.click(within(section).getByRole('button', { name: t('expert.stmt.op.move') }));
    expect(mock.find('POST', /\/transactions\/batch$/)).toHaveLength(0);
    await user.click(within(section).getByRole('button', { name: t('expert.opening.apply') }));
    expect(await within(section).findByText(t('expert.opening.done'))).toBeInTheDocument();
    expect(mock.find('POST', /\/transactions\/batch$/).map((r) => r.body)).toEqual([
      { operations: [{ op: 'update', id: opening.id, expectedUpdatedAt: opening.updatedAt, patch: { amountMinor: 634_300_000, occurredAt: '2026-11-04T19:00:00.000Z' } }] },
    ]);
    await waitFor(() => expect(card().balanceMinor).toBe(634_300_000));
    expect(within(section).queryByRole('button', { name: t('expert.stmt.op.move') })).toBeNull();

    // The rows go the usual way: into the draft, then the save.
    const defaults = within(dialog).getByRole('group', { name: t('expert.stmt.fresh.defaults') });
    await user.type(within(defaults).getAllByRole('combobox')[0]!, 'Taksi');
    await user.click(await screen.findByRole('option', { name: /Taksi/ }));
    await user.click(within(dialog).getByRole('button', { name: t('expert.stmt.result.add', { count: 2 }) }));
    await user.click(within(dialog).getAllByRole('button', { name: t('expert.dismiss') }).at(-1)!);
    await waitFor(() => expect(screen.queryByRole('dialog', { name: t('expert.stmt.title') })).toBeNull());
    await user.click(screen.getByRole('button', { name: new RegExp(`^${t('expert.save')}`) }));
    await screen.findByText(t('expert.saved', { count: 2 }), undefined, { timeout: 8000 });
    await waitFor(() => expect(card().balanceMinor).toBe(OPENED));
    // The whole workbench and the dialog: about 3 s alone, past the default 5 s when the suite runs in parallel.
  }, 30_000);
});
