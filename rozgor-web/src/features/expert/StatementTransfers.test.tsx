import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { Account } from '../../api/types';
import { recordingMock, renderWithApp } from '../../test/render';
import { clearDrafts } from './data/draftMemory';
import { translateExpert, type ExpertT } from './i18n';

/**
 * "Bank koʻchirmasi" over the seeded mock, through to the save: card-to-card moves on my Humo card
 * are made transfers to Jasur's Uzcard in the review, the dialog says beforehand that Jasur will be
 * asked to confirm them, and the save sends them as plain transfer creates — both accounts, no
 * category, no received amount. The clock is fixed (Date only) to 15 November 2026.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const t: ExpertT = (key, params) => translateExpert('uz', key, params);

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

describe('bank statement rows as transfers', () => {
  it('picked for one row and its note, told before, saved as transfer creates', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/expert');
    const grid = await screen.findByRole('grid', { name: t('expert.grid.label') }, { timeout: 8000 });
    await waitFor(() => expect(grid.querySelector('[data-row-key]')).not.toBeNull());
    const accounts = (mock.find('GET', /\/accounts$/).at(-1)!.response as { items: Account[] }).items;
    const humo = accounts.find((a) => a.name === 'Humo karta')!;
    const uzcard = accounts.find((a) => a.name === 'Uzcard')!;

    await user.click(screen.getByRole('tab', { name: t('expert.tab.tools') }));
    await user.click(screen.getByRole('button', { name: t('expert.tools.stmt.open') }));
    const dialog = await screen.findByRole('dialog', { name: t('expert.stmt.title') }, { timeout: 8000 });
    const account = within(dialog).getByRole('combobox', { name: t('expert.stmt.account') });
    await user.clear(account);
    await user.type(account, 'Humo');
    await user.click(await screen.findByRole('option', { name: /^Humo karta/ }));
    await user.click(within(dialog).getByLabelText(t('expert.stmt.text')));
    // Two moves on one day: neither can be taken for another amount of a seeded row (that needs one
    // statement row of the day), so both are new.
    await user.paste(['sana;vaqt;summa;izoh', '2026-11-03;10:00;-123456;P2P Uzcard', '2026-11-03;18:00;-65432;P2P Uzcard'].join('\n'));
    await user.click(within(dialog).getByRole('button', { name: t('expert.stmt.read') }));
    await user.click(await within(dialog).findByRole('button', { name: t('expert.stmt.toReview') }));
    expect(within(dialog).getByRole('radio', { name: t('expert.stmt.cat.fresh', { count: 2 }) })).toHaveAttribute('aria-checked', 'true');

    // The first becomes a transfer to Jasur's card, then every row of its note.
    const picker = within(dialog).getByRole('combobox', { name: (name) => name.startsWith(`${t('expert.stmt.fresh.target')}: ${t('expert.stmt.rowNo', { n: 2 })},`) });
    await user.click(picker);
    await user.click(screen.getByRole('option', { name: t('expert.stmt.fresh.transferOut', { account: 'Uzcard · Jasur' }) }));
    await user.click(within(dialog).getByRole('button', { name: t('expert.stmt.fresh.sameNote', { count: 2 }) }));
    expect(within(dialog).getByText(t('expert.confirm.notice', { count: 2, names: t('expert.confirm.member', { name: 'Jasur', count: 2 }) }))).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: t('expert.stmt.result.add', { count: 2 }) }));
    await user.click(within(dialog).getAllByRole('button', { name: t('expert.dismiss') }).at(-1)!);
    await waitFor(() => expect(screen.queryByRole('dialog', { name: t('expert.stmt.title') })).toBeNull());

    await user.click(screen.getByRole('button', { name: new RegExp(`^${t('expert.save')}`) }));
    await screen.findByText(t('expert.saved', { count: 2 }), undefined, { timeout: 8000 });
    const [batch] = mock.find('POST', /\/transactions\/batch$/);
    expect(batch!.status).toBe(200);
    const sent = { type: 'transfer', accountId: humo.id, toAccountId: uzcard.id, memberId: humo.ownerMemberId, note: 'P2P Uzcard', clientId: expect.any(String) as string };
    expect(batch!.body).toEqual({
      operations: [
        { op: 'create', transaction: { ...sent, amountMinor: 12_345_600, occurredAt: '2026-11-03T05:00:00.000Z' } },
        { op: 'create', transaction: { ...sent, amountMinor: 6_543_200, occurredAt: '2026-11-03T13:00:00.000Z' } },
      ],
    });
    // The whole workbench and the dialog: about 3 s alone, past the default 5 s when the suite runs in parallel.
  }, 30_000);
});
