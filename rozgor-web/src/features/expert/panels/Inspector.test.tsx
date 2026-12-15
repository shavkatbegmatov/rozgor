import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import type { Transaction } from '../../../api/types';
import type { Lookups } from '../../transactions/lookups';
import { translateExpert, type ExpertT } from '../i18n';
import { buildAdd, buildSet, type GridRow } from '../model/draft';
import { rowMarks, type MarkContext, type RowMarks } from '../model/marks';
import { ME, TZ, accounts, apply, categories, gridRows, loaded, members, queryContext, rulesContext, tx } from '../model/testkit';
import type { NewValues } from '../model/types';
import type { FormatContext } from '../table/format';
import { Inspector } from './Inspector';

/** The inspector shows the received amount only where it is a value of its own: between currencies. */
const t: ExpertT = (key, params) => translateExpert('uz', key, params);
const fmt: FormatContext = { ...queryContext, t, timezone: TZ };
const lookups: Lookups = {
  accounts,
  categories,
  members,
  debts: [],
  account: queryContext.account,
  category: queryContext.category,
  member: queryContext.member,
  debt: () => undefined,
  counterparty: () => undefined,
  debtsPending: false,
  isPending: false,
  error: null,
};
const noop = () => undefined;

function show(row: GridRow, marks: RowMarks = { kind: 'none' }, checkpointAt: (accountId: number, checkpointId: number) => string | null = () => null) {
  return render(
    <Inspector
      t={t}
      row={row}
      error={null}
      fmt={fmt}
      lookups={lookups}
      myMemberId={ME}
      today="2026-11-20"
      locked={false}
      choicesFor={() => []}
      onSet={() => null}
      onToggleDelete={noop}
      onRevert={noop}
      onKeepTheirs={noop}
      onReapply={noop}
      onJump={noop}
      onSetType={noop}
      onSplit={null}
      marks={marks}
      checkpointAt={checkpointAt}
      projectedBalance={null}
      onVerifyBalance={null}
    />,
  );
}

const saved = (partial: Partial<Transaction>) => gridRows(loaded([tx({ type: 'transfer', accountId: 1, ...partial })]))[0]!;
const fresh = (values: Partial<NewValues>) => {
  const state = loaded([]);
  const row = gridRows(apply(state, buildAdd(state, { type: 'transfer', amountMinor: 500_000, accountId: 1, occurredAt: '2026-11-14T10:00:00Z', memberId: ME, note: '', ...values }, 'c1')))[0]!;
  expect(row.isNew).toBe(true);
  return row;
};
const received = () => screen.queryByText(t('expert.col.toAmount'));

describe('inspector: the received amount', () => {
  it('a saved transfer between two accounts of one currency has no received-amount row', () => {
    show(saved({ toAccountId: 2, toAmountMinor: 100_000, toCurrency: 'UZS' }));
    expect(screen.getByText(t('expert.col.toAccount'))).toBeInTheDocument();
    expect(received()).toBeNull();
  });

  it('a saved transfer into another currency shows it', () => {
    show(saved({ toAccountId: 3, toAmountMinor: 800, toCurrency: 'USD' }));
    expect(received()).toBeInTheDocument();
  });

  it('a new transfer between two accounts of one currency has none', () => {
    show(fresh({ toAccountId: 2 }));
    expect(screen.getByText(t('expert.col.toAccount'))).toBeInTheDocument();
    expect(received()).toBeNull();
  });

  it('a new transfer into another currency shows it', () => {
    show(fresh({ toAccountId: 3, toAmountMinor: 800 }));
    expect(received()).toBeInTheDocument();
  });

  it('a new transfer with no receiving account yet has none', () => {
    show(fresh({}));
    expect(received()).toBeNull();
  });
});

describe('inspector: reconciliation marks', () => {
  // Account 1's reconciled checkpoint at the end of 15.11 (Asia/Tashkent); 501 is it.
  const CP = '2026-11-15T19:00:00Z';
  const ctx: MarkContext = { checkpoints: new Map([[1, [{ id: 501, at: Date.parse(CP), reconciled: true }]]]), reconciledUntil: () => Date.parse(CP) };
  const marked = tx({ type: 'expense', amountMinor: 25_000, accountId: 1, occurredAt: '2026-11-14T10:00:00Z', reconciled: [{ accountId: 1, checkpointId: 501, state: 'ok', amountMinor: -25_000, occurredAt: '2026-11-14T10:00:00Z' }] });
  const at = (_: number, id: number) => (id === 501 ? CP : null);

  it('a mark that holds: what was confirmed, and by which checkpoint', () => {
    const row = gridRows(loaded([marked]))[0]!;
    show(row, rowMarks(row, ctx), at);
    expect(screen.getByText(t('expert.inspect.marks'))).toBeInTheDocument();
    expect(screen.getByText(/tekshirilgan$/)).toBeInTheDocument();
    expect(screen.getByText(t('expert.inspect.mark.at', { date: t('expert.cp.endOfDay', { date: '15-noyabr' }) }))).toBeInTheDocument();
  });

  it('a draft change of its amount warns that the mark goes', () => {
    const state = loaded([marked]);
    const row = gridRows(apply(state, buildSet(state, [`t${marked.id}`], 'amount', 30_000, rulesContext())))[0]!;
    show(row, rowMarks(row, ctx), at);
    expect(screen.getByText(t('expert.inspect.mark.lose'))).toBeInTheDocument();
  });

  it('a row that only left its interval reads as guidance, not as an alarm', () => {
    const moved = { ...marked, reconciled: [{ ...marked.reconciled[0]!, state: 'moved' as const }] };
    const row = gridRows(loaded([moved]))[0]!;
    show(row, rowMarks(row, ctx), at);
    const text = screen.getByText(t('expert.mark.movedOnly'));
    expect(text).toHaveClass('text-ink-muted');
  });
});
