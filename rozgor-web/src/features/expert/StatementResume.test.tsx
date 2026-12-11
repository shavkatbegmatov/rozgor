import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { recordingMock, renderWithApp } from '../../test/render';
import { clearDrafts } from './data/draftMemory';
import { translateExpert, type ExpertT } from './i18n';
import { monthLabel } from './model/periodLabel';

/**
 * "Bank koʻchirmasi" in the workbench over the seeded mock: a pasted statement whose rows lie in a
 * month before the period. Opening that month closes the dialog, changes the workbench's period and —
 * once that period's rows are in — brings the dialog back over them, the statement and the review
 * step kept. The clock is fixed (Date only) to 15 November 2026.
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

describe('bank statement in the workbench', () => {
  it('opens a month outside the period and comes back over its rows; the kept statement is forgotten', async () => {
    const user = userEvent.setup();
    renderWithApp(<App />, recordingMock().fetch, undefined, '/expert');
    const grid = await screen.findByRole('grid', { name: t('expert.grid.label') }, { timeout: 8000 });
    await waitFor(() => expect(grid.querySelector('[data-row-key]')).not.toBeNull());
    await user.click(screen.getByRole('tab', { name: t('expert.tab.tools') }));
    await user.click(screen.getByRole('button', { name: t('expert.tools.stmt.open') }));

    // Step 1: the account and the pasted text (September: before the workbench's default period).
    const dialog = await screen.findByRole('dialog', { name: t('expert.stmt.title') }, { timeout: 8000 });
    const picker = within(dialog).getByRole('combobox', { name: t('expert.stmt.account') });
    await user.clear(picker);
    await user.type(picker, 'Uzcard');
    await user.click(await screen.findByRole('option', { name: /^Uzcard/ }));
    await user.click(within(dialog).getByLabelText(t('expert.stmt.text')));
    await user.paste(['sana;vaqt;summa;qoldiq;izoh', '2026-09-05;10:00;-25000;975000;taksi', '2026-09-06;11:00;-18000;957000;avtobus'].join('\n'));
    await user.click(within(dialog).getByRole('button', { name: t('expert.stmt.read') }));
    await user.click(await within(dialog).findByRole('button', { name: t('expert.stmt.toReview') }));

    // Nothing of the statement is in the period: the month it covers is offered.
    expect(within(dialog).getByText(t('expert.stmt.empty.rows'))).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: t('expert.stmt.cmp.month', { month: `${monthLabel(t, 9)} 2026`, count: 2 }) }));

    // Back over September, in the review.
    const back = await screen.findByRole('dialog', { name: t('expert.stmt.title') }, { timeout: 8000 });
    expect(await within(back).findByText(t('expert.stmt.cmp.period', { period: '01.09.2026 — 30.09.2026' }), undefined, { timeout: 8000 })).toBeInTheDocument();
    expect(within(back).getByText(t('expert.stmt.cmp.covered', { from: '05.09.2026', to: '06.09.2026' }))).toBeInTheDocument();
    expect(within(back).getByRole('button', { name: t('expert.stmt.step.review') })).toHaveAttribute('aria-current', 'step');
    expect(within(back).queryByText(t('expert.stmt.empty.rows'))).toBeNull();

    // Closed, the statement is kept; nothing was decided on it, so «Unutish» forgets it at once.
    await user.click(within(back).getAllByRole('button', { name: t('expert.dismiss') }).at(-1)!);
    await waitFor(() => expect(screen.queryByRole('dialog', { name: t('expert.stmt.title') })).toBeNull());
    await user.click(screen.getByRole('button', { name: t('expert.tools.stmt.forget') }));
    expect(screen.getByRole('button', { name: t('expert.tools.stmt.open') })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: t('expert.tools.stmt.continue') })).toBeNull();
    // The whole workbench and the dialog: about 3 s alone, past the default 5 s when the suite runs in parallel.
  }, 30_000);
});
