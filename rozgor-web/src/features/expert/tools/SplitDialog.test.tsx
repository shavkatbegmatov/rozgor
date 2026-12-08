import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { translateExpert, type ExpertT } from '../i18n';
import { TZ, gridRows, loaded, rulesContext, tx } from '../model/testkit';
import { initialText } from '../table/fieldText';
import { SplitDialog } from './SplitDialog';
import { shareOf, withShare } from './splitMerge';

/** Amounts are the truth; a percent is only a view of them and a way to type one. */
const t: ExpertT = (key, params) => translateExpert('uz', key, params);
const ctx = rulesContext();
const rowTx = tx({ type: 'expense', memberId: 1 });

function setup(amountMinor: number) {
  const user = userEvent.setup();
  const row = gridRows(loaded([{ ...rowTx, amountMinor }]))[0]!;
  const onApply = vi.fn<(parts: { amountMinor: number }[]) => void>();
  render(<SplitDialog t={t} row={row} categories={[{ value: 10, label: 'Oziq-ovqat' }]} members={[{ value: 1, label: 'Dilnoza' }]} ctx={ctx} onApply={onApply} onClose={() => undefined} />);
  const part = (n: number, what: 'amount' | 'percent') =>
    screen.getByRole('textbox', { name: `${t('expert.split.part', { n })}: ${t(what === 'amount' ? 'expert.col.amount' : 'expert.split.percent')}` });
  const view = (mode: 'byAmount' | 'byPercent') => user.click(screen.getByRole('radio', { name: t(`expert.split.${mode}`) }));
  return { user, part, view, onApply };
}

describe('split: amounts are the truth', () => {
  it('amounts → percent view → amounts: every amount stays exactly as typed', async () => {
    const { user, part, view, onApply } = setup(100_000);
    await user.clear(part(1, 'amount'));
    await user.type(part(1, 'amount'), '333,33');
    await user.clear(part(2, 'amount'));
    await user.type(part(2, 'amount'), '666,67');

    await view('byPercent');
    expect(part(1, 'percent')).toHaveValue('33,33');
    expect(part(2, 'percent')).toHaveValue('66,67');
    await view('byAmount');
    expect(part(1, 'amount')).toHaveValue('333,33');
    expect(part(2, 'amount')).toHaveValue('666,67');

    await user.click(screen.getByRole('button', { name: t('expert.split.ok') }));
    expect(onApply.mock.calls[0]![0].map((p) => p.amountMinor)).toEqual([33_333, 66_667]);
  });

  it('leaving an amount field writes it as the grid does; the value stays; text that is not an amount stays as typed', async () => {
    const { user, part, onApply } = setup(1_000_000);
    // What the grid's amount editor shows for the same value (grouping, the fraction only when non-zero).
    const asGrid = (minor: number) => initialText({ ...rowTx, amountMinor: minor }, 'amount', TZ);
    await user.clear(part(1, 'amount'));
    await user.type(part(1, 'amount'), '1500,5');
    expect(part(1, 'amount')).toHaveValue('1500,5');
    await user.tab();
    expect(part(1, 'amount')).toHaveValue(asGrid(150_050));
    expect(asGrid(150_050)).toMatch(/^1\s500,50$/);

    await user.clear(part(2, 'amount'));
    await user.type(part(2, 'amount'), 'oʻn');
    await user.tab();
    expect(part(2, 'amount')).toHaveValue('oʻn');
    expect(part(2, 'amount')).toHaveAttribute('aria-invalid', 'true');

    await user.clear(part(2, 'amount'));
    await user.type(part(2, 'amount'), '8499.5');
    await user.tab();
    expect(part(2, 'amount')).toHaveValue(asGrid(849_950));
    // Tidied again (already tidy): unchanged.
    await user.click(part(1, 'amount'));
    await user.tab();
    expect(part(1, 'amount')).toHaveValue(asGrid(150_050));

    await user.click(screen.getByRole('button', { name: t('expert.split.ok') }));
    expect(onApply.mock.calls[0]![0].map((p) => p.amountMinor)).toEqual([150_050, 849_950]);
  });

  it('typing a percent sets that part and gives the rest to the last part; nothing else moves', async () => {
    const { user, part, view } = setup(100_000);
    await user.click(screen.getByRole('button', { name: t('expert.split.addPart') }));
    // Three parts: 500 + 500 + nothing left → set the first to 20 %.
    await view('byPercent');
    await user.clear(part(1, 'percent'));
    await user.type(part(1, 'percent'), '20');
    await view('byAmount');
    expect(part(1, 'amount')).toHaveValue('200');
    expect(part(2, 'amount')).toHaveValue('500');
    expect(part(3, 'amount')).toHaveValue('300');
  });
});

describe('split helpers', () => {
  it('shareOf rounds half up; withShare moves only the typed part and the last', () => {
    expect(shareOf(33_333, 100_000)).toBe(3333n);
    expect(shareOf(66_667, 100_000)).toBe(6667n);
    expect(withShare([50_000, 30_000, 20_000], 0, 2500n, 100_000)).toEqual([25_000, 30_000, 45_000]);
    // The last part's own percent changes only it (the sum then shows what is off).
    expect(withShare([50_000, 30_000, 20_000], 2, 1000n, 100_000)).toEqual([50_000, 30_000, 10_000]);
    // More than the total: the last part is left at zero, never negative.
    expect(withShare([50_000, 30_000, 20_000], 0, 9000n, 100_000)).toEqual([90_000, 30_000, 0]);
  });
});
