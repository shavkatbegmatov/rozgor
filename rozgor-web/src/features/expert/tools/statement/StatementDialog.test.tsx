import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useEffect, useMemo, useReducer, useRef, useState } from 'react';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { ApiError } from '../../../../api/errors';
import type { Account, Transaction } from '../../../../api/types';
import { makeAccount } from '../../../../test/fixtures';
import { readStatement, writeStatement } from '../../data/statementMemory';
import type * as CheckpointsModule from '../../data/useCheckpoints';
import { translateExpert, type ExpertT } from '../../i18n';
import { deriveRows, draftReducer, topUndoId, type DraftState, type Proposal } from '../../model/draft';
import type { Period } from '../../model/period';
import { ME, NOW, TZ, accounts, categories, loaded, members, queryContext, rulesContext, tx } from '../../model/testkit';
import { serverKey, type RowKey } from '../../model/types';
import type * as ReadTableModule from '../files/readTable';
import type { TableSheet } from '../files/readTable';
import { buildStatementEdits } from './plan';
import StatementDialog from './StatementDialog';
import { signedMoney } from './view';

/**
 * The dialog with the file reader and the checkpoint requests stubbed: a synthetic statement of the
 * card account is read, its columns found, its balance chain checked and compared with the period's
 * rows; the decisions of the review (a break fixed, a loose match undone, an amount pair decided)
 * move rows between the lists; the new rows and the amount edits go into the draft as one command
 * each (and come back out with their undo), and the checkpoints the balances allow are written after
 * a confirmation — with the server's refusals named per checkpoint.
 */
const h = vi.hoisted(() => {
  const created = (body: { at: string; balanceMinor: number; note?: string }) => Promise.resolve({ id: 1, ...body });
  return {
    sheet: { name: 'kochirma', rows: [] as string[][], lines: [] as number[], truncated: false },
    /** A bank bot's chat instead: a sheet per card. */
    chat: null as TableSheet[] | null,
    created,
    create: vi.fn(created),
    opening: vi.fn((): Promise<unknown> => Promise.resolve({ items: [] })),
    /** The account's opening balance row, and whether it has rows before the statement's start. */
    openingRow: null as Transaction | null,
    rowsBefore: true,
  };
});

vi.mock('../files/readTable', async (importOriginal) => {
  const real = await importOriginal<typeof ReadTableModule>();
  return { ...real, readTableFile: () => Promise.resolve({ ok: true, kind: 'csv', sheets: h.chat ?? [h.sheet] }) };
});
vi.mock('../../data/useCheckpoints', async (importOriginal) => ({
  openingMoved: (await importOriginal<typeof CheckpointsModule>()).openingMoved,
  useCheckpointList: () => ({ data: [], isPending: false, isError: false }),
  useCheckpointActions: () => ({ create: h.create, opening: h.opening }),
  useOpening: () => ({ data: h.openingRow, isPending: false, isError: false }),
  useRowsBefore: (_hid: number, _account: number, before: string | null) => ({ data: before === null ? undefined : h.rowsBefore, isPending: false, isError: false }),
}));
// No saved note rules here (they have their own tests, against the mock server: StatementRules.test.tsx).
vi.mock('../../data/useStatementRules', () => ({
  useStatementRules: () => ({ data: [], isPending: false, isError: false, refetch: () => Promise.resolve() }),
  useStatementRuleActions: () => ({ save: vi.fn(), update: vi.fn(), remove: vi.fn() }),
}));

const t: ExpertT = (key, params) => translateExpert('uz', key, params);
const USER = 7;
const HID = 3;
const CARD = 2;
const HEADER = ['Sana', 'Vaqt', 'Summa', 'Qoldiq', 'Izoh'];
const NON = ['01.11.2026', '09:00', '-50 000,00', '950 000,00', 'Non'];
const TAKSI = ['03.11.2026', '14:30', '-120 000,00', '830 000,00', 'Taksi'];
const MAOSH = ['05.11.2026', '10:00', '2 000 000,00', '2 830 000,00', 'Maosh'];
const NOVEMBER: Period = { from: '2026-11-01', to: '2026-11-30' };

/** The table the stubbed reader returns (`lines`: each row's number in the file; default 1, 2, 3 …). */
function statement(rows: string[][], lines?: number[]) {
  h.sheet = { name: 'kochirma', rows, lines: lines ?? rows.map((_, i) => i + 1), truncated: false };
}

// The card's rows of the period, and history on another account: the new rows' categories come from it.
const nonRow = () => tx({ type: 'expense', accountId: CARD, amountMinor: 5_000_000, occurredAt: '2026-11-01T04:00:00Z', note: 'Non', categoryId: 11 });
const history = () => [
  tx({ type: 'expense', accountId: 1, amountMinor: 1_000_000, occurredAt: '2026-11-10T10:00:00Z', note: 'Taksi', categoryId: 12 }),
  tx({ type: 'income', accountId: 1, amountMinor: 1_000_000, occurredAt: '2026-11-10T11:00:00Z', note: 'Maosh', categoryId: 20 }),
];

function Harness({
  server,
  period = NOVEMBER,
  onLand = () => undefined,
  accountList = accounts,
  onDraft,
}: {
  server: DraftState;
  period?: Period;
  onLand?: (keys: readonly RowKey[]) => void;
  /** The household's accounts (default: the testkit's). */
  accountList?: readonly Account[];
  onDraft?: (draft: DraftState) => void;
}) {
  const [draft, dispatch] = useReducer(draftReducer, server);
  const [open, setOpen] = useState(true);
  const seq = useRef(0);
  const account = useMemo(() => (id: number | null | undefined) => accountList.find((a) => a.id === id), [accountList]);
  const rows = useMemo(() => deriveRows(draft, new Map(), { myMemberId: ME, now: () => NOW, account }), [draft, account]);
  useEffect(() => onDraft?.(draft), [draft, onDraft]);
  if (!open) return null;
  return (
    <StatementDialog
      t={t}
      userId={USER}
      hid={HID}
      timezone={TZ}
      myMemberId={ME}
      lookups={{ ...queryContext, accounts: accountList, categories, members, account }}
      accountItems={accountList.filter((a) => !a.archived).map((a) => ({ value: a.id, label: a.name }))}
      categoryItems={(kind) => categories.filter((c) => c.kind === kind && !c.archived).map((c) => ({ value: c.id, label: c.name }))}
      accountName={(id) => account(id)?.name ?? ''}
      rows={rows}
      draft={draft}
      rulesCtx={{ ...rulesContext(), account }}
      period={period}
      loading={false}
      locked={false}
      draftOps={draft.entries.size}
      maxOps={500}
      initialAccount={CARD}
      onApply={(proposal: Proposal) => {
        const id = ++seq.current;
        dispatch({ type: 'apply', proposal: { ...proposal, id } });
        return id;
      }}
      onUndo={(id) => {
        if (topUndoId(draft) !== id) return false;
        dispatch({ type: 'undo', id });
        return true;
      }}
      onLand={onLand}
      onPin={() => undefined}
      onPeriod={() => undefined}
      onReconcile={() => undefined}
      onClose={() => setOpen(false)}
    />
  );
}

type User = ReturnType<typeof userEvent.setup>;

/** Step 1 → step 2: the stubbed file is read for the preselected card account. */
async function readFile(user: User) {
  await user.upload(screen.getByLabelText(t('expert.stmt.file')), new File(['synthetic'], 'kochirma.csv', { type: 'text/csv' }));
  await screen.findByRole('button', { name: t('expert.stmt.toReview') });
}

/** Steps 1 and 2 with nothing to fix: straight to the review. */
async function toReview(user: User) {
  await readFile(user);
  await user.click(screen.getByRole('button', { name: t('expert.stmt.toReview') }));
}

/** An amount as the screen's text is read (its hard spaces made plain). */
const shown = (delta: bigint) => signedMoney(delta, 'UZS').replace(/\s/g, ' ');
const category = (view: 'matched' | 'fresh' | 'onlyApp' | 'differs', count: number) => screen.queryByRole('radio', { name: t(`expert.stmt.cat.${view}`, { count }) });
const expectCounts = (counts: Record<'matched' | 'fresh' | 'onlyApp' | 'differs', number>) => {
  for (const [view, count] of Object.entries(counts) as ['matched' | 'fresh' | 'onlyApp' | 'differs', number][]) expect(category(view, count)).toBeInTheDocument();
};

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
  writeStatement(USER, HID, null);
  h.create.mockReset();
  h.create.mockImplementation(h.created);
  statement([HEADER, NON, TAKSI, MAOSH]);
  h.chat = null;
  h.opening.mockReset();
  h.opening.mockImplementation(() => Promise.resolve({ items: [] }));
  h.openingRow = null;
  h.rowsBefore = true;
});
afterEach(() => {
  vi.useRealTimers();
});

describe('bank statement dialog', () => {
  it('reads, checks, compares, adds the missing rows (with undo) and writes the checkpoints', async () => {
    const user = userEvent.setup();
    const onLand = vi.fn();
    // Non matches exactly; Kafe is in the app only.
    const server = loaded([nonRow(), tx({ type: 'expense', accountId: CARD, amountMinor: 3_000_000, occurredAt: '2026-11-04T08:00:00Z', note: 'Kafe', categoryId: 10 }), ...history()]);
    render(<Harness server={server} onLand={onLand} />);

    // Step 1: the card account is preselected; the file is read. Step 2: the header row named every column.
    await readFile(user);
    expect(screen.getByText(t('expert.stmt.counts', { live: 3, failing: 0, excluded: 0, notData: 0 }))).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: t('expert.stmt.toReview') }));

    // Step 3: the chain holds; one row matches, two are new, one is in the app only.
    expect(screen.getByText(t('expert.stmt.chain.ok', { count: 2 }))).toBeInTheDocument();
    expectCounts({ matched: 1, fresh: 2, onlyApp: 1, differs: 0 });
    expect(category('fresh', 2)).toHaveAttribute('aria-checked', 'true');
    expect(screen.getByText(t('expert.stmt.cmp.covered', { from: '01.11.2026', to: '05.11.2026' }))).toBeInTheDocument();
    // Both new rows took their category from history.
    expect(screen.getAllByText(t('expert.stmt.from.history'))).toHaveLength(2);

    // Into the draft: one command, logged with its count; the rows land in the grid, the comparison follows.
    await user.click(screen.getByRole('button', { name: t('expert.stmt.result.add', { count: 2 }) }));
    const log = screen.getByRole('list', { name: t('expert.stmt.log.title') });
    expect(within(log).getByText(t('expert.stmt.log.added', { count: 2 }))).toBeInTheDocument();
    expect(onLand).toHaveBeenCalledTimes(1);
    expect(onLand.mock.calls[0]![0]).toHaveLength(2);
    expectCounts({ matched: 3, fresh: 0, onlyApp: 1, differs: 0 });
    // Nothing left to add: a sentence where the button was.
    expect(screen.getByText(t('expert.stmt.result.noneToAdd'))).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: t('expert.stmt.result.add', { count: 0 }) })).toBeNull();

    // Undo takes exactly that command back; the log keeps it, crossed out.
    await user.click(within(log).getByRole('button', { name: t('expert.undo') }));
    expectCounts({ matched: 1, fresh: 2, onlyApp: 1, differs: 0 });
    expect(within(log).getByText(t('expert.stmt.log.undone'))).toBeInTheDocument();
    expect(within(log).queryByRole('button', { name: t('expert.undo') })).toBeNull();

    // Checkpoints: before the first row and after the last, written only after the confirmation.
    await user.click(screen.getByRole('button', { name: t('expert.stmt.cp.write', { count: 2 }) }));
    expect(h.create).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: t('expert.stmt.cp.yes') }));
    await waitFor(() => expect(screen.getByText(t('expert.stmt.cp.summary', { done: 2, failed: 0 }))).toBeInTheDocument());
    const note = t('expert.stmt.cp.note', { file: 'kochirma.csv' });
    expect(h.create.mock.calls.map(([body]) => body)).toEqual([
      { at: '2026-11-01T04:00:00.000Z', balanceMinor: 100_000_000, note },
      { at: '2026-11-05T05:00:01.000Z', balanceMinor: 283_000_000, note },
    ]);
    expect(screen.getByText(t('expert.stmt.cp.allWritten'))).toBeInTheDocument();

    // Closing keeps the statement in memory (the tools list offers to continue).
    await user.click(screen.getAllByRole('button', { name: t('expert.dismiss') }).at(-1)!);
    const kept = readStatement(USER, HID);
    expect(kept?.rows).toBe(3);
    expect(kept?.doc.name).toBe('kochirma.csv');
    expect(kept?.doc.step).toBe('review');
  });

  it('names every row by its number in the file, a blank row above the header counted', async () => {
    const user = userEvent.setup();
    // In the file: a title on row 1, row 2 blank, the header on row 3, data on 4–6, row 7 blank, a total on 8.
    statement(
      [['Karta koʻchirmasi'], HEADER, NON, ['03.11.2026', '14:30', 'xato', '830 000,00', 'Taksi'], MAOSH, ['Jami', '', '', '', '']],
      [1, 3, 4, 5, 6, 8],
    );
    render(<Harness server={loaded([nonRow(), ...history()])} />);
    await readFile(user);
    expect(screen.getByText(t('expert.stmt.counts', { live: 2, failing: 1, excluded: 0, notData: 1 }))).toBeInTheDocument();

    // The header picker.
    expect(screen.getByRole('option', { name: t('expert.stmt.headerRow', { n: 1, text: 'Karta koʻchirmasi' }) })).toBeInTheDocument();
    expect(screen.getByRole<HTMLOptionElement>('option', { name: t('expert.stmt.headerRow', { n: 3, text: HEADER.join(' · ') }) }).selected).toBe(true);
    // Each column's select is named by its header; what it is read as is the select's value.
    expect(screen.getByRole('combobox', { name: t('expert.stmt.columnNamed', { n: 3, name: 'Summa' }) })).toHaveDisplayValue(t('expert.stmt.field.amount'));
    // The preview, the row with an error, the rows that are not data.
    expect(screen.getAllByRole('rowheader').map((c) => c.textContent)).toEqual(['4', '5', '6', '8']);
    expect(screen.getByText(t('expert.stmt.rowNo', { n: 5 }))).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: t('expert.stmt.show') }));
    expect(screen.getByText(t('expert.stmt.rowNo', { n: 8 }))).toBeInTheDocument();

    // Retyped, the row takes part; the review's lists name the rows the same way.
    const amount = screen.getByLabelText(`${t('expert.stmt.rowNo', { n: 5 })} · ${t('expert.stmt.field.amount')}`);
    await user.clear(amount);
    await user.type(amount, '-120 000,00{Enter}');
    expect(screen.getByText(t('expert.stmt.counts', { live: 3, failing: 0, excluded: 0, notData: 1 }))).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: t('expert.stmt.toReview') }));
    expectCounts({ matched: 1, fresh: 2, onlyApp: 0, differs: 0 });
    expect(screen.getByText(t('expert.stmt.rowNo', { n: 5 }))).toBeInTheDocument();
    expect(screen.getByText(t('expert.stmt.rowNo', { n: 6 }))).toBeInTheDocument();
    await user.click(category('matched', 1)!);
    expect(screen.getByText(t('expert.stmt.rowNo', { n: 4 }))).toBeInTheDocument();
  });

  it('reads a card history as it comes: operation phrases, a date-time column, no balance', async () => {
    const user = userEvent.setup();
    // Newest first, unsigned amounts; the date and time in one cell headed «Vaqt».
    statement([
      ['Operatsiya turi', 'Summa', 'Xizmat', 'Vaqt'],
      ['Покупка/Платеж (P2P отправка)', '120000', 'Taksi', '03.11.2026 14:30:00'],
      ['Зачисление перевода (P2P зачисление)', '2000000', '', '02.11.2026 10:00:12'],
      ['Покупка/Платеж (P2P отправка)', '50000', 'Non', '01.11.2026 09:00:41'],
    ]);
    render(<Harness server={loaded([nonRow(), ...history()])} />);
    await readFile(user);

    // Nothing to fix: the columns were read from the header and the cells below it.
    expect(screen.getByText(t('expert.stmt.counts', { live: 3, failing: 0, excluded: 0, notData: 0 }))).toBeInTheDocument();
    expect(screen.getByRole('combobox', { name: t('expert.stmt.columnNamed', { n: 4, name: 'Vaqt' }) })).toHaveDisplayValue(t('expert.stmt.field.date'));
    expect(screen.getByRole('combobox', { name: t('expert.stmt.columnNamed', { n: 3, name: 'Xizmat' }) })).toHaveDisplayValue(t('expert.stmt.field.note'));
    expect(screen.getByText(t('expert.stmt.order.desc'))).toBeInTheDocument();
    // The words of the type column, with the directions guessed.
    const words = screen.getByRole('region', { name: t('expert.stmt.words.title') });
    const buy = within(words).getByRole('radiogroup', { name: t('expert.stmt.words.choice', { word: 'Покупка/Платеж (P2P отправка)' }) });
    expect(within(buy).getByRole('radio', { name: t('expert.stmt.field.out') })).toHaveAttribute('aria-checked', 'true');
    expect(within(words).getByText(t('expert.stmt.words.rows', { count: 2 }))).toBeInTheDocument();
    expect(within(words).getAllByText(t('expert.stmt.words.guess'))).toHaveLength(2);

    await user.click(screen.getByRole('button', { name: t('expert.stmt.toReview') }));
    expect(screen.getByText(t('expert.stmt.chain.none'))).toBeInTheDocument();
    expectCounts({ matched: 1, fresh: 2, onlyApp: 0, differs: 0 });
  });

  it('waits for the direction of a word it cannot read; one choice settles every row of it', async () => {
    const user = userEvent.setup();
    statement([
      ['Operatsiya turi', 'Summa', 'Xizmat', 'Vaqt'],
      ['Перевод', '120000', 'Taksi', '03.11.2026 14:30:00'],
      ['Покупка/Платеж (P2P отправка)', '50000', 'Non', '01.11.2026 09:00:41'],
      ['Перевод', '30000', '', '01.11.2026 08:15:00'],
    ]);
    render(<Harness server={loaded([nonRow(), ...history()])} />);
    await readFile(user);

    // Blocked by the word, not by rows to fix one by one: they are counted, not listed.
    expect(screen.getByText(t('expert.stmt.counts', { live: 1, failing: 2, excluded: 0, notData: 0 }))).toBeInTheDocument();
    expect(screen.getByText(t('expert.stmt.needWords'))).toBeInTheDocument();
    expect(screen.getByRole('button', { name: t('expert.stmt.toReview') })).toBeDisabled();
    expect(screen.getByText(t('expert.stmt.words.rowsWaiting', { count: 2 }))).toBeInTheDocument();
    expect(screen.queryByText(t('expert.stmt.rowNo', { n: 2 }))).toBeNull();
    expect(screen.queryByText(t('expert.stmt.rowNo', { n: 4 }))).toBeNull();
    const transfer = screen.getByRole('radiogroup', { name: t('expert.stmt.words.choice', { word: 'Перевод' }) });
    expect(within(transfer).getAllByRole('radio').map((r) => r.getAttribute('aria-checked'))).toEqual(['false', 'false']);
    expect(screen.getByText(t('expert.stmt.words.waiting'))).toBeInTheDocument();

    await user.click(within(transfer).getByRole('radio', { name: t('expert.stmt.field.out') }));
    expect(screen.getByText(t('expert.stmt.counts', { live: 3, failing: 0, excluded: 0, notData: 0 }))).toBeInTheDocument();
    expect(screen.queryByText(t('expert.stmt.needWords'))).toBeNull();
    expect(screen.queryByText(t('expert.stmt.words.waiting'))).toBeNull();
    expect(within(transfer).getByRole('radio', { name: t('expert.stmt.field.out') })).toHaveAttribute('aria-checked', 'true');
    expect(screen.getByRole('button', { name: t('expert.stmt.toReview') })).toBeEnabled();
  });

  it('leaves a row with no effect on the balance out («Chiqarib tashlash»), and the chain holds', async () => {
    const user = userEvent.setup();
    // A declined payment: the bank lists it, the balance does not move. Row 3 of the file is blank.
    statement([HEADER, NON, ['02.11.2026', '11:00', '-30 000,00', '950 000,00', 'Rad etilgan'], TAKSI, MAOSH], [1, 2, 4, 5, 6]);
    render(<Harness server={loaded([nonRow(), ...history()])} />);
    await toReview(user);

    expect(screen.getByText(t('expert.stmt.chain.breaks', { count: 1, held: 2 }))).toBeInTheDocument();
    // The break names the row as the file numbers it.
    const brk = screen.getByText(t('expert.stmt.break.no_effect')).closest('li')!;
    expect(within(brk).getByText(t('expert.stmt.rowNo', { n: 4 }))).toBeInTheDocument();
    // The checkpoints are still offered, the break said next to them.
    expect(screen.getByText(t('expert.stmt.cp.breaks', { count: 1 }))).toBeInTheDocument();
    expect(screen.getByRole('button', { name: t('expert.stmt.cp.write', { count: 2 }) })).toBeInTheDocument();
    expectCounts({ matched: 1, fresh: 3, onlyApp: 0, differs: 0 });

    await user.click(screen.getByRole('button', { name: t('expert.stmt.break.exclude') }));
    expect(screen.getByText(t('expert.stmt.chain.ok', { count: 2 }))).toBeInTheDocument();
    expect(screen.queryByText(t('expert.stmt.break.no_effect'))).toBeNull();
    expectCounts({ matched: 1, fresh: 2, onlyApp: 0, differs: 0 });
    expect(screen.queryByText(t('expert.stmt.cp.breaks', { count: 1 }))).toBeNull();
    expect(screen.getByRole('button', { name: t('expert.stmt.cp.write', { count: 2 }) })).toBeInTheDocument();
  });

  it('turns a row read the wrong way round («Yoʻnalishni almashtirish»), and the chain holds', async () => {
    const user = userEvent.setup();
    statement([HEADER, NON, ['03.11.2026', '14:30', '120 000,00', '830 000,00', 'Taksi'], MAOSH]);
    render(<Harness server={loaded([nonRow(), ...history()])} />);
    await toReview(user);

    expect(screen.getByText(t('expert.stmt.chain.breaks', { count: 1, held: 1 }))).toBeInTheDocument();
    expect(screen.getByText(t('expert.stmt.break.reversed'))).toBeInTheDocument();
    // Read as money in, the taxi has no history as income.
    expect(screen.getAllByText(t('expert.stmt.from.history'))).toHaveLength(1);

    await user.click(screen.getByRole('button', { name: t('expert.stmt.break.flip') }));
    expect(screen.getByText(t('expert.stmt.chain.ok', { count: 2 }))).toBeInTheDocument();
    expect(screen.queryByText(t('expert.stmt.break.reversed'))).toBeNull();
    expect(screen.getAllByText(t('expert.stmt.from.history'))).toHaveLength(2);
  });

  it('puts a row in place of an operation the statement lacks («Qator qoʻshish»)', async () => {
    const user = userEvent.setup();
    // 30 000 is gone between the bread and the taxi. Row 3 of the file is blank.
    statement([HEADER, NON, ['03.11.2026', '14:30', '-120 000,00', '800 000,00', 'Taksi'], ['05.11.2026', '10:00', '2 000 000,00', '2 800 000,00', 'Maosh']], [1, 2, 4, 5]);
    const probe: { draft?: DraftState } = {};
    const keep = (d: DraftState) => {
      probe.draft = d;
    };
    render(<Harness server={loaded([nonRow(), ...history()])} onDraft={keep} />);
    await toReview(user);
    const amount = shown(-3_000_000n);
    expect(screen.getByText(t('expert.stmt.break.gap', { diff: amount }))).toBeInTheDocument();
    expect(screen.getByText(t('expert.stmt.break.fillWhy'))).toBeInTheDocument();
    expect(screen.getByText(t('expert.stmt.cp.breaks', { count: 1 }))).toBeInTheDocument();
    // One break: its own button says it all.
    expect(screen.queryByRole('button', { name: t('expert.stmt.break.fillAll', { count: 1 }) })).toBeNull();
    expectCounts({ matched: 1, fresh: 2, onlyApp: 0, differs: 0 });

    await user.click(screen.getByRole('button', { name: t('expert.stmt.break.fill') }));
    expect(screen.getByText(t('expert.stmt.chain.ok', { count: 2 }))).toBeInTheDocument();
    expect(screen.getByText(t('expert.stmt.break.filled', { diff: amount }))).toBeInTheDocument();
    expect(screen.queryByText(t('expert.stmt.cp.breaks', { count: 1 }))).toBeNull();
    expectCounts({ matched: 1, fresh: 3, onlyApp: 0, differs: 0 });
    // Among the new rows it is named by the row it stands before, and waits for a category.
    const line = screen.getByText(t('expert.stmt.fill.rowNo', { n: 4 })).closest('li')!;
    expect(within(line).getByText(t('expert.stmt.fill.note'))).toBeInTheDocument();
    expect(screen.getByText(t('expert.stmt.result.missingCategory', { count: 1 }))).toBeInTheDocument();

    // Taken back, and asked for again.
    await user.click(screen.getByRole('button', { name: t('expert.stmt.break.unfill') }));
    expectCounts({ matched: 1, fresh: 2, onlyApp: 0, differs: 0 });
    await user.click(screen.getByRole('button', { name: t('expert.stmt.break.fill') }));

    await user.click(within(screen.getByText(t('expert.stmt.fill.rowNo', { n: 4 })).closest('li')!).getByRole('combobox'));
    await user.click(screen.getByRole('option', { name: 'Transport' }));
    // Our note is nothing to make a rule of; the bank's rows keep the offer.
    expect(within(screen.getByText(t('expert.stmt.fill.rowNo', { n: 4 })).closest('li')!).queryByRole('button', { name: t('expert.rules.fromRow') })).toBeNull();
    await user.click(screen.getByRole('button', { name: t('expert.stmt.result.add', { count: 3 }) }));
    const added = [...probe.draft!.entries.values()].flatMap((e) => (e.kind === 'new' ? [e.values] : [])).find((v) => v.note === t('expert.stmt.fill.note'));
    // Right before the taxi; the bank stated no balance there, so none is claimed.
    expect(added).toMatchObject({ type: 'expense', amountMinor: 3_000_000, occurredAt: '2026-11-03T09:29:59.000Z' });
    expect(added?.statedBalanceMinor ?? null).toBeNull();
    // In the draft it is an operation the app has.
    expect(screen.getByText(t('expert.stmt.break.app', { diff: amount }))).toBeInTheDocument();
    expectCounts({ matched: 4, fresh: 0, onlyApp: 0, differs: 0 });
  });

  it('puts rows in place of every break at once, but not of two that undo each other', async () => {
    const user = userEvent.setup();
    // 7 000 is held at row 3 and let go at row 5; 30 000 is missing at row 6, −40 000 at row 7.
    const rows = [
      ['01.11.2026', '10:00', '-1 000,00', '99 000,00', 'A'],
      ['02.11.2026', '10:00', '-1 000,00', '91 000,00', 'B'],
      ['02.11.2026', '12:00', '-1 000,00', '90 000,00', 'C'],
      ['03.11.2026', '10:00', '-1 000,00', '96 000,00', 'D'],
      ['04.11.2026', '10:00', '-1 000,00', '65 000,00', 'E'],
      ['05.11.2026', '10:00', '-1 000,00', '104 000,00', 'F'],
      ...Array.from({ length: 15 }, (_, i) => ['06.11.2026', `${String(i + 5).padStart(2, '0')}:00`, '-1 000,00', `${103 - i} 000,00`, 'G']),
    ];
    statement([HEADER, ...rows]);
    render(<Harness server={loaded([])} />);
    await toReview(user);
    expect(screen.getByText(t('expert.stmt.break.returns', { diff: shown(-700_000n), n: 5 }))).toBeInTheDocument();
    expect(screen.getByText(t('expert.stmt.break.returns', { diff: shown(700_000n), n: 3 }))).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: t('expert.stmt.break.fill') })).toHaveLength(2);

    await user.click(screen.getByRole('button', { name: t('expert.stmt.break.fillAll', { count: 2 }) }));
    expect(category('fresh', rows.length + 2)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: t('expert.stmt.break.fill') })).toBeNull();
    await user.click(screen.getByRole('button', { name: t('expert.stmt.break.unfillAll', { count: 2 }) }));
    expect(category('fresh', rows.length)).toBeInTheDocument();
  });

  it('undoes a loose match («Mos emas»): both sides move, and the match comes back', async () => {
    const user = userEvent.setup();
    // The taxi was booked a day after the bank's day.
    const taxi = tx({ type: 'expense', accountId: CARD, amountMinor: 12_000_000, occurredAt: '2026-11-04T09:00:00Z', note: 'Taksi', categoryId: 12 });
    render(<Harness server={loaded([nonRow(), taxi, ...history()])} />);
    await toReview(user);
    expectCounts({ matched: 2, fresh: 1, onlyApp: 0, differs: 0 });

    await user.click(category('matched', 2)!);
    expect(screen.getByText(t('expert.stmt.match.days', { count: 1 }))).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: t('expert.stmt.match.undo') }));
    expectCounts({ matched: 1, fresh: 2, onlyApp: 1, differs: 0 });
    expect(screen.getByText(t('expert.stmt.match.rejected', { count: 1 }))).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: t('expert.stmt.match.restore') }));
    expectCounts({ matched: 2, fresh: 1, onlyApp: 0, differs: 0 });
  });

  it('decides an amount pair: accepted, applied (the pair becomes a match), undone, then rejected', async () => {
    const user = userEvent.setup();
    // Same day and direction, another amount.
    const taxi = tx({ type: 'expense', accountId: CARD, amountMinor: 12_500_000, occurredAt: '2026-11-03T09:30:00Z', note: 'Taksi', categoryId: 12 });
    render(<Harness server={loaded([nonRow(), taxi, ...history()])} />);
    await toReview(user);
    expectCounts({ matched: 1, fresh: 1, onlyApp: 0, differs: 1 });
    await user.click(category('differs', 1)!);

    // Accepted: the choice is shown pressed, the other one goes, the way back is there.
    await user.click(screen.getByRole('button', { name: t('expert.stmt.diff.accept'), pressed: false }));
    expect(screen.getByRole('button', { name: t('expert.stmt.diff.accept'), pressed: true })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: t('expert.stmt.diff.reject') })).toBeNull();
    expect(screen.getByText(t('expert.stmt.diff.accepted'))).toBeInTheDocument();

    // Applied: one command; the pair is a match now and its decision is gone with it.
    await user.click(screen.getByRole('button', { name: t('expert.stmt.result.amounts', { count: 1 }) }));
    const log = screen.getByRole('list', { name: t('expert.stmt.log.title') });
    expect(within(log).getByText(t('expert.stmt.log.amounts', { count: 1 }))).toBeInTheDocument();
    expectCounts({ matched: 2, fresh: 1, onlyApp: 0, differs: 0 });
    expect(screen.queryByRole('button', { name: t('expert.stmt.result.amounts', { count: 1 }) })).toBeNull();

    // Undone: the amount and the decision come back together.
    await user.click(within(log).getByRole('button', { name: t('expert.undo') }));
    expectCounts({ matched: 1, fresh: 1, onlyApp: 0, differs: 1 });
    await user.click(category('differs', 1)!);
    expect(screen.getByRole('button', { name: t('expert.stmt.diff.accept'), pressed: true })).toBeInTheDocument();

    // Taken back and rejected: the statement row is new, the app's row is in the app only.
    await user.click(screen.getByRole('button', { name: t('expert.stmt.diff.undo') }));
    await user.click(screen.getByRole('button', { name: t('expert.stmt.diff.reject'), pressed: false }));
    expect(screen.getByRole('button', { name: t('expert.stmt.diff.reject'), pressed: true })).toBeInTheDocument();
    expect(screen.getByText(t('expert.stmt.diff.rejected'))).toBeInTheDocument();
    expectCounts({ matched: 1, fresh: 2, onlyApp: 1, differs: 1 });
    expect(screen.queryByRole('button', { name: t('expert.stmt.result.amounts', { count: 1 }) })).toBeNull();
  });

  describe('the opening balance', () => {
    const openedOn = (occurredAt: string, patch: Partial<Transaction> = {}) => tx({ type: 'opening', accountId: CARD, amountMinor: 70_000_000, occurredAt, ...patch });
    const section = () => screen.queryByRole('region', { name: t('expert.opening.title') });

    it('is not mentioned while it stands before the statement’s first row', async () => {
      const user = userEvent.setup();
      h.openingRow = openedOn('2026-10-20T04:00:00Z');
      h.rowsBefore = false;
      render(<Harness server={loaded([nonRow(), ...history()])} />);
      await toReview(user);
      expect(section()).toBeNull();
    });

    it('waits for its own change in the draft; a refusal is named and the move stays offered', async () => {
      const user = userEvent.setup();
      h.openingRow = openedOn('2026-11-04T04:00:00Z');
      h.rowsBefore = false;
      const server = loaded([nonRow(), h.openingRow, ...history()]);
      const edited = draftReducer(server, { type: 'apply', proposal: { ...buildStatementEdits(server, [{ key: serverKey(h.openingRow.id), amountMinor: 1 }], rulesContext()).proposal!, id: 90 } });
      const { unmount } = render(<Harness server={edited} />);
      await toReview(user);
      expect(within(section()!).getByText(t('expert.stmt.op.inDraft'))).toBeInTheDocument();
      expect(within(section()!).getByRole('button', { name: t('expert.stmt.op.move') })).toBeDisabled();
      unmount();
      writeStatement(USER, HID, null);

      render(<Harness server={server} />);
      await toReview(user);
      h.opening.mockRejectedValueOnce(new ApiError(409, 'transaction_changed', 'x'));
      await user.click(within(section()!).getByRole('button', { name: t('expert.stmt.op.move') }));
      await user.click(within(section()!).getByRole('button', { name: t('expert.opening.apply') }));
      expect(await within(section()!).findByText(t('expert.opening.changed'))).toBeInTheDocument();
      expect(within(section()!).getByRole('button', { name: t('expert.stmt.op.move') })).toBeEnabled();
      expect(h.opening).toHaveBeenCalledTimes(1);
    });

    it('is created where there is none, and taken away where the bank had nothing', async () => {
      const user = userEvent.setup();
      h.rowsBefore = false;
      const { unmount } = render(<Harness server={loaded([nonRow(), ...history()])} />);
      await toReview(user);
      await user.click(within(section()!).getByRole('button', { name: t('expert.opening.add') }));
      await user.click(within(section()!).getByRole('button', { name: t('expert.opening.apply') }));
      expect(await within(section()!).findByText(t('expert.opening.done'))).toBeInTheDocument();
      // Until the row is read again, the same thing is not offered twice.
      expect(within(section()!).queryByRole('button', { name: t('expert.opening.add') })).toBeNull();
      expect(h.opening).toHaveBeenLastCalledWith({
        op: 'create',
        transaction: { type: 'opening', accountId: CARD, amountMinor: 100_000_000, occurredAt: '2026-10-31T19:00:00.000Z', clientId: expect.any(String) as string },
      });
      unmount();
      writeStatement(USER, HID, null);

      h.openingRow = openedOn('2026-11-04T04:00:00Z');
      statement([HEADER, ['01.11.2026', '09:00', '950 000,00', '950 000,00', 'Maosh']]);
      render(<Harness server={loaded(history())} />);
      await toReview(user);
      await user.click(within(section()!).getByRole('button', { name: t('expert.stmt.op.remove') }));
      await user.click(within(section()!).getByRole('button', { name: t('expert.opening.apply') }));
      expect(await within(section()!).findByText(t('expert.stmt.op.removed'))).toBeInTheDocument();
      expect(h.opening).toHaveBeenLastCalledWith({ op: 'delete', id: h.openingRow.id, expectedUpdatedAt: h.openingRow.updatedAt });
    });

    it('is left to the reconciliation where the account, or the draft, has rows before the statement', async () => {
      const user = userEvent.setup();
      h.openingRow = openedOn('2026-11-04T04:00:00Z');
      const { unmount } = render(<Harness server={loaded([nonRow(), ...history()])} />);
      await toReview(user);
      expect(within(section()!).getByText(t('expert.stmt.op.earlier', { date: '01.11.2026' }))).toBeInTheDocument();
      expect(within(section()!).queryByRole('button', { name: t('expert.stmt.op.move') })).toBeNull();
      unmount();
      writeStatement(USER, HID, null);

      // The server has none; a row of the period waits in the draft's rows.
      h.rowsBefore = false;
      const older = tx({ type: 'expense', accountId: CARD, amountMinor: 100, occurredAt: '2026-10-31T10:00:00Z', categoryId: 11 });
      render(<Harness server={loaded([nonRow(), older, ...history()])} period={{ from: '2026-10-31', to: '2026-11-30' }} />);
      await toReview(user);
      expect(within(section()!).getByText(t('expert.stmt.op.earlier', { date: '01.11.2026' }))).toBeInTheDocument();
    });
  });

  it('names each checkpoint the server refused: one already there, then the account’s limit stops the rest', async () => {
    const user = userEvent.setup();
    statement([
      HEADER,
      ['30.10.2026', '10:00', '-50 000,00', '950 000,00', 'Non'],
      ['01.11.2026', '09:00', '-30 000,00', '920 000,00', 'Kafe'],
      ['03.11.2026', '14:30', '-120 000,00', '800 000,00', 'Taksi'],
    ]);
    h.create.mockRejectedValueOnce(new ApiError(409, 'checkpoint_exists', 'x')).mockRejectedValueOnce(new ApiError(409, 'limit_reached', 'x'));
    render(<Harness server={loaded([])} period={{ from: '2026-10-01', to: '2026-11-30' }} />);
    await toReview(user);

    // The opening, the 1st of November and the closing.
    await user.click(screen.getByRole('checkbox', { name: t('expert.stmt.cp.months') }));
    await user.click(screen.getByRole('button', { name: t('expert.stmt.cp.write', { count: 3 }) }));
    await user.click(screen.getByRole('button', { name: t('expert.stmt.cp.yes') }));
    await waitFor(() => expect(screen.getByText(t('expert.stmt.cp.summary', { done: 1, failed: 2 }))).toBeInTheDocument());

    // The limit stops the writing: the closing is not even sent.
    expect(h.create).toHaveBeenCalledTimes(2);
    expect(screen.getByText(t('expert.stmt.cp.already'))).toBeInTheDocument();
    expect(screen.getByText(t('expert.stmt.cp.limit', { max: 500 }))).toBeInTheDocument();
    expect(screen.getByText(t('expert.stmt.cp.failed'))).toBeInTheDocument();
    // The one already there is settled; the two refused may be tried again.
    expect(screen.getByRole('button', { name: t('expert.stmt.cp.write', { count: 2 }) })).toBeInTheDocument();
  });

  it('makes card moves transfers: picked for one row, then for its note; the receiving member is told before', async () => {
    const user = userEvent.setup();
    // Jasur's card: a transfer into it asks him to confirm.
    const humo = makeAccount({ id: 6, name: 'Humo', type: 'card', ownerMemberId: 2, sortOrder: 6 });
    const P2P = 'P2P Humo';
    statement([
      HEADER,
      NON,
      ['02.11.2026', '10:00', '-100 000,00', '850 000,00', P2P],
      ['03.11.2026', '14:30', '-120 000,00', '730 000,00', 'Taksi'],
      ['04.11.2026', '11:00', '-200 000,00', '530 000,00', P2P],
      ['05.11.2026', '12:00', '-30 000,00', '500 000,00', P2P],
    ]);
    const probe: { draft?: DraftState } = {};
    const keep = (d: DraftState) => {
      probe.draft = d;
    };
    render(<Harness server={loaded([nonRow(), ...history()])} accountList={[...accounts, humo]} onDraft={keep} />);
    await toReview(user);
    expectCounts({ matched: 1, fresh: 4, onlyApp: 0, differs: 0 });

    // The card moves have no history: three rows wait, and the choice is explained.
    expect(screen.getByText(t('expert.stmt.fresh.transferHint'))).toBeInTheDocument();
    expect(screen.getByText(t('expert.stmt.result.missingCategory', { count: 3 }))).toBeInTheDocument();
    const add = () => screen.getByRole('button', { name: t('expert.stmt.result.add', { count: 4 }) });
    expect(add()).toBeDisabled();

    // Row 3, the first card move: the accounts come first, under their heading, in the workbench's order.
    const picker = (n: number) => screen.getByRole('combobox', { name: (name) => name.startsWith(`${t('expert.stmt.fresh.target')}: ${t('expert.stmt.rowNo', { n })},`) });
    const rowOf = (n: number) => picker(n).closest('li')!;
    const toHumo = t('expert.stmt.fresh.transferOut', { account: 'Humo' });
    await user.click(picker(3));
    const accountsGroup = screen.getByRole('group', { name: t('expert.stmt.fresh.groupTransfer') });
    expect(within(accountsGroup).getAllByRole('option').map((o) => o.textContent)).toEqual([t('expert.stmt.fresh.transferOut', { account: 'Naqd' }), toHumo]);
    expect(screen.getByRole('group', { name: t('expert.import.def.expenseCategory') })).toBeInTheDocument();
    await user.click(within(accountsGroup).getByRole('option', { name: toHumo }));
    expect(picker(3)).toHaveValue(toHumo);
    expect(within(rowOf(3)).getByTitle(t('tx.type.transfer'))).toBeInTheDocument();
    expect(screen.getByText(t('expert.stmt.result.missingCategory', { count: 2 }))).toBeInTheDocument();

    // Every row of the note; one of them back to a category (a row's own pick wins).
    await user.click(within(rowOf(3)).getByRole('button', { name: t('expert.stmt.fresh.sameNote', { count: 3 }) }));
    expect(screen.getAllByText(t('expert.stmt.from.note'))).toHaveLength(3);
    expect(picker(6)).toHaveValue(toHumo);
    const asks = (count: number) => t('expert.confirm.notice', { count, names: t('expert.confirm.member', { name: 'Jasur', count }) });
    expect(screen.getByText(asks(3))).toBeInTheDocument();
    await user.click(picker(6));
    await user.click(screen.getByRole('option', { name: 'Transport' }));
    expect(within(rowOf(6)).getByTitle(t('tx.type.expense'))).toBeInTheDocument();
    expect(within(rowOf(6)).getByText(t('expert.stmt.from.row'))).toBeInTheDocument();
    expect(screen.getByText(asks(2))).toBeInTheDocument();
    expect(screen.queryByText(asks(3))).toBeNull();

    // Into the draft: transfers from the card to Humo — no category, no received amount — and the rest as expenses.
    expect(add()).toBeEnabled();
    await user.click(add());
    const added = [...probe.draft!.entries.values()].flatMap((e) => (e.kind === 'new' ? [e.values] : []));
    expect(added).toEqual([
      { type: 'transfer', amountMinor: 10_000_000, accountId: CARD, toAccountId: 6, occurredAt: '2026-11-02T05:00:00.000Z', memberId: ME, note: P2P, statedBalanceMinor: 85_000_000, statedBalanceSource: 'bank' },
      { type: 'expense', amountMinor: 12_000_000, accountId: CARD, categoryId: 12, occurredAt: '2026-11-03T09:30:00.000Z', memberId: ME, note: 'Taksi', statedBalanceMinor: 73_000_000, statedBalanceSource: 'bank' },
      { type: 'transfer', amountMinor: 20_000_000, accountId: CARD, toAccountId: 6, occurredAt: '2026-11-04T06:00:00.000Z', memberId: ME, note: P2P, statedBalanceMinor: 53_000_000, statedBalanceSource: 'bank' },
      { type: 'expense', amountMinor: 3_000_000, accountId: CARD, categoryId: 12, occurredAt: '2026-11-05T07:00:00.000Z', memberId: ME, note: P2P, statedBalanceMinor: 50_000_000, statedBalanceSource: 'bank' },
    ]);
    // In the draft they count as there: nothing is new any more, nobody is asked again from here.
    expectCounts({ matched: 5, fresh: 0, onlyApp: 0, differs: 0 });
    expect(screen.queryByText(asks(2))).toBeNull();
  });

  it('by note: one pick settles every row of a note; a row opened under it keeps its own', async () => {
    const user = userEvent.setup();
    statement([
      HEADER,
      ['02.11.2026', '10:00', '-100 000,00', '900 000,00', 'Bozor 12'],
      ['03.11.2026', '14:30', '-120 000,00', '780 000,00', 'Taksi'],
      ['04.11.2026', '11:00', '-200 000,00', '580 000,00', 'Bozor 7'],
      ['05.11.2026', '12:00', '-30 000,00', '550 000,00', 'Bozor 7'],
      ['06.11.2026', '12:00', '-10 000,00', '540 000,00', ''],
    ]);
    const probe: { draft?: DraftState } = {};
    const keep = (d: DraftState) => {
      probe.draft = d;
    };
    render(<Harness server={loaded(history())} onDraft={keep} />);
    await toReview(user);
    // A handful of rows opens row by row; by note is one press away.
    expect(screen.getByRole('radio', { name: t('expert.stmt.fresh.view.rows', { count: 5 }) })).toBeChecked();
    await user.click(screen.getByRole('radio', { name: t('expert.stmt.fresh.view.notes', { count: 3 }) }));
    const list = screen.getByRole('list', { name: t('expert.stmt.fresh.view.notes', { count: 3 }) });
    const rowsText = (count: number) => t('expert.stmt.fresh.groupRows', { count });
    const groupPicker = (name: string, count: number) => within(list).getByRole('combobox', { name: `${t('expert.stmt.fresh.target')}: ${name}, ${rowsText(count)}` });
    expect(within(list).getAllByRole('listitem')).toHaveLength(3);
    expect(groupPicker('Taksi', 1)).toHaveValue('Transport');
    expect(within(list).getByText(t('expert.stmt.fresh.noNoteHint'))).toBeInTheDocument();
    expect(screen.getByText(t('expert.stmt.fresh.progress', { settled: 1, count: 5, waiting: 2 }))).toBeInTheDocument();
    expect(screen.getByText(t('expert.stmt.result.missingCategory', { count: 4 }))).toBeInTheDocument();

    // One pick for the three market rows.
    await user.click(groupPicker('Bozor 7', 3));
    await user.click(screen.getByRole('option', { name: 'Oziq-ovqat' }));
    expect(screen.getByText(t('expert.stmt.fresh.progress', { settled: 4, count: 5, waiting: 1 }))).toBeInTheDocument();
    expect(screen.getByText(t('expert.stmt.result.missingCategory', { count: 1 }))).toBeInTheDocument();

    // Opened: a row of its own; the group's next pick does not take it back, «Hammasi bir xil» does.
    const market = groupPicker('Bozor 7', 3).closest('li')!;
    await user.click(within(market).getByRole('button', { name: `${rowsText(3)}: Bozor 7` }));
    const rowPicker = (n: number) => within(list).getByRole('combobox', { name: (name) => name.startsWith(`${t('expert.stmt.fresh.target')}: ${t('expert.stmt.rowNo', { n })},`) });
    await user.click(rowPicker(4));
    await user.click(screen.getByRole('option', { name: 'Transport' }));
    expect(within(market).getByText(t('expert.stmt.fresh.own', { count: 1 }))).toBeInTheDocument();
    expect(groupPicker('Bozor 7', 3)).toHaveValue('Oziq-ovqat');
    await user.click(groupPicker('Bozor 7', 3));
    await user.click(screen.getByRole('option', { name: t('expert.stmt.fresh.transferOut', { account: 'Naqd' }) }));
    expect(rowPicker(2)).toHaveValue(t('expert.stmt.fresh.transferOut', { account: 'Naqd' }));
    expect(rowPicker(4)).toHaveValue('Transport');
    await user.click(within(market).getByRole('button', { name: t('expert.stmt.fresh.ownDrop') }));
    expect(rowPicker(4)).toHaveValue(t('expert.stmt.fresh.transferOut', { account: 'Naqd' }));

    // The group's checkbox leaves all its rows out, and the one row back in makes it mixed.
    const include = within(market).getByRole<HTMLInputElement>('checkbox', { name: `${t('expert.stmt.fresh.include')}: Bozor 7, ${rowsText(3)}` });
    await user.click(include);
    expect(include).not.toBeChecked();
    expect(groupPicker('Bozor 7', 3)).toBeDisabled();
    await user.click(within(market).getAllByRole('checkbox')[2]!);
    expect(include.indeterminate).toBe(true);
    await user.click(include);
    expect(include).toBeChecked();

    // The rows without a note are picked one by one.
    const nameless = within(list).getByText(t('expert.stmt.fresh.noNote')).closest('li')!;
    await user.click(within(nameless).getByRole('button', { name: `${rowsText(1)}: ${t('expert.stmt.fresh.noNote')}` }));
    await user.click(rowPicker(6));
    await user.click(screen.getByRole('option', { name: 'Transport' }));
    expect(screen.getByText(t('expert.stmt.fresh.progressDone', { count: 5 }))).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: t('expert.stmt.result.add', { count: 5 }) }));
    const added = [...probe.draft!.entries.values()].flatMap((e) => (e.kind === 'new' ? [e.values] : []));
    expect(added.map((v) => [v.type, v.note ?? '', v.categoryId ?? v.toAccountId])).toEqual([
      ['transfer', 'Bozor 12', 1],
      ['expense', 'Taksi', 12],
      ['transfer', 'Bozor 7', 1],
      ['transfer', 'Bozor 7', 1],
      ['expense', '', 12],
    ]);
  });

  it('a long statement opens by note, and the view picked is kept with the statement', async () => {
    const user = userEvent.setup();
    statement([HEADER, ...Array.from({ length: 42 }, (_, i) => [`${String(1 + (i % 14)).padStart(2, '0')}.11.2026`, '10:00', '-1 000,00', '', i % 3 ? 'Taksi' : 'Bozor'])]);
    const view = render(<Harness server={loaded(history())} />);
    await toReview(user);
    expect(screen.getByRole('radio', { name: t('expert.stmt.fresh.view.notes', { count: 2 }) })).toBeChecked();
    // Fewer rows than it opened with (only the market ones are left): still by note.
    await user.click(screen.getByRole('button', { name: t('expert.stmt.fresh.none') }));
    await user.click(screen.getByRole('checkbox', { name: (name) => name.startsWith(`${t('expert.stmt.fresh.include')}: Taksi,`) }));
    await user.click(screen.getByRole('button', { name: t('expert.stmt.result.add', { count: 28 }) }));
    expect(screen.getByRole('radio', { name: t('expert.stmt.fresh.view.notes', { count: 1 }) })).toBeChecked();
    await user.click(screen.getByRole('button', { name: t('expert.undo') }));
    await user.click(screen.getByRole('radio', { name: t('expert.stmt.fresh.view.rows', { count: 42 }) }));
    expect(screen.getByRole('list', { name: t('expert.stmt.fresh.view.rows', { count: 42 }) })).toBeInTheDocument();
    view.unmount();
    render(<Harness server={loaded(history())} />);
    expect(screen.getByRole('radio', { name: t('expert.stmt.fresh.view.rows', { count: 42 }) })).toBeChecked();
  });

  it('a row the bank booked late: new rows carry the bank’s balance only where the ledger can be held to it', async () => {
    const user = userEvent.setup();
    statement([
      HEADER,
      ['02.11.2026', '10:00', '-100 000,00', '900 000,00', 'Taksi'],
      ['03.11.2026', '14:30', '-120 000,00', '780 000,00', 'Taksi'],
      ['03.11.2026', '09:00', '-80 000,00', '700 000,00', 'Taksi'], // happened before the one above
      ['04.11.2026', '11:00', '-200 000,00', '500 000,00', 'Taksi'],
    ]);
    const probe: { draft?: DraftState } = {};
    const keep = (d: DraftState) => {
      probe.draft = d;
    };
    render(<Harness server={loaded(history())} onDraft={keep} />);
    await toReview(user);
    await user.click(screen.getByRole('button', { name: t('expert.stmt.result.add', { count: 4 }) }));
    const added = [...probe.draft!.entries.values()].flatMap((e) => (e.kind === 'new' ? [e.values] : []));
    expect(added.map((v) => [v.amountMinor, 'statedBalanceMinor' in v ? v.statedBalanceMinor : null])).toEqual([
      [10_000_000, 90_000_000],
      [12_000_000, null],
      [8_000_000, null],
      [20_000_000, 50_000_000],
    ]);
  });

  describe('a bank bot’s chat: a sheet per card', () => {
    const CHAT_COLUMNS = ['sana', 'vaqt', 'summa', 'valyuta', 'qoldiq', 'izoh'];
    const chatSheet = (card: string, shops: string[], messages: { unread: string[]; other: number; signless?: number; repeated?: number }): TableSheet => {
      const rows = [CHAT_COLUMNS, ...shops.map((shop, i) => [`2026-11-0${i + 1}`, '09:00', '-10000.00', 'UZS', `${90_000 - i * 10_000}.00`, shop])];
      return { name: `*${card}`, rows, lines: rows.map((_, i) => i + 1), truncated: false, chat: { card, signless: 0, repeated: 0, ...messages } };
    };
    const HUMO = 6;
    const withCards = (card: string | null) => [
      ...accounts.map((a) => (a.id === CARD ? { ...a, cardLast4: card } : a)),
      makeAccount({ id: HUMO, name: 'Humo', type: 'card', cardLast4: '5678', sortOrder: 6 }),
    ];
    const sheetPicker = () => screen.getByRole('combobox', { name: t('expert.stmt.sheet') });
    const otherCard = (card: string, account: string, accountCard: string) => t('expert.stmt.chat.otherCard', { card, account, accountCard });

    beforeEach(() => {
      h.chat = [chatSheet('5678', ['A', 'B', 'C'], { unread: [], other: 4 }), chatSheet('1234', ['D', 'E'], { unread: [], other: 4 })];
    });

    it('opens the account’s own card, warns about another one, and follows the account', async () => {
      const user = userEvent.setup();
      render(<Harness server={loaded([])} accountList={withCards('1234')} />);
      await readFile(user);
      // The smaller sheet, as it is this card's.
      expect(sheetPicker()).toHaveValue('1');
      expect(screen.getByText(t('expert.stmt.counts', { live: 2, failing: 0, excluded: 0, notData: 0 }))).toBeInTheDocument();
      expect(screen.getByText(t('expert.stmt.chat.other', { count: 4 }))).toBeInTheDocument();
      expect(screen.queryByText(t('expert.stmt.chat.unread', { count: 0 }))).toBeNull();
      expect(screen.queryByText(otherCard('1234', 'Karta', '1234'))).toBeNull();

      await user.selectOptions(sheetPicker(), '0');
      expect(screen.getByText(otherCard('5678', 'Karta', '1234'))).toBeInTheDocument();

      // The same chat for the other account: its card opens by itself.
      await user.selectOptions(sheetPicker(), '1');
      await user.click(screen.getByRole('button', { name: t('expert.stmt.back') }));
      const account = screen.getByRole('combobox', { name: t('expert.stmt.account') });
      await user.click(account);
      await user.click(screen.getByRole('option', { name: 'Humo' }));
      await user.click(screen.getByRole('button', { name: t('expert.tools.stmt.continue') }));
      expect(sheetPicker()).toHaveValue('0');
      expect(readStatement(USER, HID)?.doc).toMatchObject({ accountId: HUMO, sheet: 0, step: 'columns' });
      expect(screen.queryByText(otherCard('5678', 'Humo', '5678'))).toBeNull();
      expect(screen.getByText(t('expert.stmt.counts', { live: 3, failing: 0, excluded: 0, notData: 0 }))).toBeInTheDocument();
    });

    it('tells what it read as money in and what it took once, for this card only', async () => {
      const user = userEvent.setup();
      h.chat = [chatSheet('5678', ['A', 'B', 'C'], { unread: [], other: 0, signless: 7, repeated: 3 }), chatSheet('1234', ['D', 'E'], { unread: [], other: 0 })];
      render(<Harness server={loaded([])} accountList={withCards('5678')} />);
      await readFile(user);
      expect(screen.getByText(t('expert.stmt.chat.signless', { count: 7 }))).toBeInTheDocument();
      expect(screen.getByText(t('expert.stmt.chat.repeated', { count: 3 }))).toBeInTheDocument();
      await user.selectOptions(sheetPicker(), '1');
      for (const count of [0, 3, 7]) {
        expect(screen.queryByText(t('expert.stmt.chat.signless', { count }))).toBeNull();
        expect(screen.queryByText(t('expert.stmt.chat.repeated', { count }))).toBeNull();
      }
    });

    it('an account without a card number gets the busiest card and is asked to check; unread messages are told', async () => {
      const user = userEvent.setup();
      const unread = ['2026-11-04 10:00 · Oplata 45 000.00 UZS', '2026-11-05 10:00 · Oplata 5 000.00 UZS'];
      h.chat = [chatSheet('5678', ['A', 'B', 'C'], { unread, other: 0 }), chatSheet('1234', ['D', 'E'], { unread, other: 0 })];
      render(<Harness server={loaded([])} accountList={withCards(null)} />);
      await readFile(user);
      expect(sheetPicker()).toHaveValue('0');
      expect(screen.getByText(t('expert.stmt.chat.card', { card: '5678', account: 'Karta' }))).toBeInTheDocument();
      expect(screen.getByText(t('expert.stmt.chat.unread', { count: 2 }))).toBeInTheDocument();
      expect(screen.queryByText(t('expert.stmt.chat.other', { count: 0 }))).toBeNull();
      expect(screen.queryByText(unread[0]!)).toBeNull();
      await user.click(screen.getByRole('button', { name: t('expert.stmt.show') }));
      expect(within(screen.getByRole('list', { name: t('expert.stmt.chat.unread', { count: 2 }) })).getAllByRole('listitem').map((li) => li.textContent)).toEqual(unread);
    });

    it('finds the moves between the household’s own cards and marks them as transfers when told to', async () => {
      const user = userEvent.setup();
      const sheet = (card: string, rows: string[][]): TableSheet => {
        const table = [CHAT_COLUMNS, ...rows.map(([day, time, amount]) => [day!, time!, amount!, 'UZS', '', 'PAY'])];
        return { name: `*${card}`, rows: table, lines: table.map((_, i) => i + 1), truncated: false, chat: { card, unread: [], other: 0, signless: 0, repeated: 0 } };
      };
      // One name on all: two moves to the other card (the app has the second one's other side), one from a
      // card nobody claims, two purchases.
      h.chat = [
        sheet('1234', [
          ['2026-11-01', '09:00', '-50000.00'],
          ['2026-11-02', '09:00', '-60000.00'],
          ['2026-11-03', '09:00', '70000.00'],
          ['2026-11-04', '09:00', '-1000.00'],
          ['2026-11-05', '09:00', '-2000.00'],
        ]),
        sheet('5678', [
          ['2026-11-01', '09:01', '50000.00'],
          ['2026-11-02', '09:01', '60000.00'],
        ]),
        sheet('9999', [['2026-11-03', '08:59', '-70000.00']]),
      ];
      const there = tx({ type: 'income', accountId: HUMO, amountMinor: 6_000_000, categoryId: 20, occurredAt: '2026-11-02T04:01:00Z' });
      const probe: { draft?: DraftState } = {};
      const keep = (d: DraftState) => {
        probe.draft = d;
      };
      render(<Harness server={loaded([there])} accountList={withCards('1234')} onDraft={keep} />);
      await toReview(user);
      const bar = within(screen.getByRole('region', { name: t('expert.stmt.moves.title') }));
      expect(bar.getByText(t('expert.stmt.moves.found', { count: 1 }))).toBeInTheDocument();
      expect(bar.getByRole('listitem')).toHaveTextContent(`Humo${t('expert.stmt.fresh.groupRows', { count: 1 })}${shown(-5_000_000n)}`);
      expect(bar.getByText(t('expert.stmt.moves.written', { count: 1 }))).toBeInTheDocument();
      expect(bar.getByText(t('expert.stmt.moves.unclaimed', { card: '9999', count: 1 }))).toBeInTheDocument();
      expect(bar.queryByText(t('expert.stmt.moves.next'))).toBeNull();
      const line = (n: number) => within(screen.getByText(t('expert.stmt.rowNo', { n })).closest('li')!);
      expect(line(2).getByText(t('expert.stmt.moves.other', { account: 'Humo', time: '01.11.2026 09:01' }))).toBeInTheDocument();
      expect(line(3).getByText(t('expert.stmt.moves.otherWritten', { account: 'Humo', time: '02.11.2026 09:01' }))).toBeInTheDocument();
      expect(line(4).queryByText(/Ikkinchi tomoni/)).toBeNull();
      expect(line(2).getByRole('combobox')).toHaveValue('');

      await user.click(bar.getByRole('button', { name: t('expert.stmt.moves.mark', { count: 1 }) }));
      const transfer = t('expert.stmt.fresh.transferOut', { account: 'Humo' });
      expect(line(2).getByRole('combobox')).toHaveValue(transfer);
      expect(bar.getByText(t('expert.stmt.moves.marked', { count: 1 }))).toBeInTheDocument();
      expect(bar.getByText(t('expert.stmt.moves.next'))).toBeInTheDocument();
      // Its note is on ordinary spending too: neither a rule nor the other rows are to follow it.
      expect(line(2).queryByRole('button', { name: t('expert.rules.fromRow') })).toBeNull();
      expect(line(2).queryByRole('button', { name: t('expert.stmt.fresh.sameNote', { count: 4 }) })).toBeNull();

      // A purchase picked for its whole note takes the three rows left, not the move.
      await user.click(line(5).getByRole('combobox'));
      await user.click(screen.getByRole('option', { name: 'Transport' }));
      await user.click(line(5).getByRole('button', { name: t('expert.stmt.fresh.sameNote', { count: 3 }) }));
      expect(line(2).getByRole('combobox')).toHaveValue(transfer);
      for (const n of [3, 5, 6]) expect(line(n).getByRole('combobox')).toHaveValue('Transport');

      // Note by note: the move is not to be levelled with the rest, a row picked by hand is.
      await user.click(line(6).getByRole('combobox'));
      await user.click(screen.getByRole('option', { name: 'Oziq-ovqat' }));
      const view = (name: string) => user.click(screen.getByRole('radio', { name }));
      await view(t('expert.stmt.fresh.view.notes', { count: 2 }));
      expect(screen.getByText(t('expert.stmt.fresh.own', { count: 2 }))).toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: t('expert.stmt.fresh.ownDrop') }));
      expect(screen.getByText(t('expert.stmt.fresh.own', { count: 1 }))).toBeInTheDocument();
      expect(screen.queryByRole('button', { name: t('expert.stmt.fresh.ownDrop') })).toBeNull();
      await view(t('expert.stmt.fresh.view.rows', { count: 5 }));
      expect(line(2).getByRole('combobox')).toHaveValue(transfer);
      expect(line(6).getByRole('combobox')).toHaveValue('Transport');

      // Taken back: the row follows its note again, and is offered again.
      await user.click(bar.getByRole('button', { name: t('expert.stmt.moves.unmark', { count: 1 }) }));
      expect(line(2).getByRole('combobox')).toHaveValue('Transport');
      await user.click(bar.getByRole('button', { name: t('expert.stmt.moves.mark', { count: 1 }) }));

      await user.click(line(4).getByRole('combobox'));
      await user.click(screen.getByRole('option', { name: 'Maosh' }));
      await user.click(screen.getByRole('button', { name: t('expert.stmt.result.add', { count: 5 }) }));
      const added = [...probe.draft!.entries.values()].flatMap((e) => (e.kind === 'new' ? [e.values] : []));
      expect(added.filter((v) => v.type === 'transfer')).toMatchObject([{ accountId: CARD, toAccountId: HUMO, amountMinor: 5_000_000, occurredAt: '2026-11-01T04:00:00.000Z' }]);
      expect(added).toHaveLength(5);
    });
  });
});
