import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createElement } from 'react';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { Transaction, TransactionPage } from '../../api/types';
import { uz } from '../../i18n/uz';
import { recordingMock, renderWithApp } from '../../test/render';
import { clearDrafts } from './data/draftMemory';
import { uzExpert } from './strings';
import type * as TxGridModule from './table/TxGrid';
import type { TxGridProps } from './table/TxGrid';

/**
 * The grid's rows are memoised (`DataRow`): that only helps while the props they get keep their
 * identity. The screen hands the grid the same handlers on every render; a cursor move or an edit
 * then redraws the rows it touched, not every row on screen. Each grid render's props are recorded
 * by wrapping the real grid.
 */
const seen = vi.hoisted(() => ({ props: [] as TxGridProps[] }));
vi.mock('./table/TxGrid', async (importOriginal) => {
  const real = await importOriginal<typeof TxGridModule>();
  return {
    ...real,
    TxGrid: (props: TxGridProps) => {
      seen.props.push(props);
      return createElement(real.TxGrid, props);
    },
  };
});

const NOW = new Date('2026-11-15T07:00:00Z');
const E = { ...uz, ...uzExpert };
const realWidth = window.innerWidth;
const setWidth = (width: number) => Object.defineProperty(window, 'innerWidth', { configurable: true, writable: true, value: width });

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
  localStorage.clear();
  setWidth(1920);
  clearDrafts();
  seen.props.length = 0;
});
afterEach(() => {
  vi.useRealTimers();
  setWidth(realWidth);
});

const HANDLERS = ['onCursor', 'onCommand', 'onToggleCheck', 'onCommit', 'onCancelEdit', 'onMoveAfterEdit', 'choicesFor', 'fmt', 'columns'] as const;

describe('the grid gets the same handlers on every render', () => {
  it('a cursor move, a check and an edit keep every row prop that is not about the row', async () => {
    const user = userEvent.setup();
    const mock = recordingMock();
    renderWithApp(<App />, mock.fetch, undefined, '/expert');
    const grid = await screen.findByRole('grid', { name: E['expert.grid.label'] }, { timeout: 8000 });
    await waitFor(() => expect(grid.querySelector('[data-row-key]')).not.toBeNull());
    const first = seen.props.at(-1)!;
    const rendersBefore = seen.props.length;

    grid.focus();
    await user.keyboard('{ArrowDown}{ArrowDown}{ArrowRight}');
    await user.keyboard(' ');
    const tx = mock
      .find('GET', /\/transactions$/)
      .flatMap((r) => (r.response as TransactionPage).items)
      .find((t: Transaction) => t.type === 'expense' && t.relatedId === null && !t.secret && t.confirmStatus === 'none')!;
    const cell = () => document.querySelector<HTMLElement>(`[data-row-key="t${tx.id}"] [role="gridcell"][id$="-t${tx.id}-note"]`)!;
    await user.dblClick(cell());
    const input = await within(cell()).findByRole('textbox');
    await user.clear(input);
    await user.type(input, 'Boshqa izoh{Enter}');
    expect(cell()).toHaveTextContent('Boshqa izoh');

    const last = seen.props.at(-1)!;
    expect(seen.props.length).toBeGreaterThan(rendersBefore + 3);
    for (const name of HANDLERS) expect({ name, same: last[name] === first[name] }).toEqual({ name, same: true });
  });
});
