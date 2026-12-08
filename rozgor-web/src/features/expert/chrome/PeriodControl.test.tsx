import { describe, expect, it, vi } from 'vitest';
import { useState } from 'react';
import { fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { translateExpert, type ExpertKey } from '../i18n';
import type { Period } from '../model/period';
import { uzExpert as E } from '../strings';
import { PeriodControl } from './PeriodControl';

/**
 * The period on the toolbar and its picker, with `today` passed in (no clock): 8 December 2026, a
 * Tuesday. The screen owns the period; here every choice is only recorded.
 */
const TODAY = '2026-12-08';
const t = (key: ExpertKey, params?: Record<string, string | number>) => translateExpert('uz', key, params);
const p = (from: string, to: string): Period => ({ from, to });
const DECEMBER = p('2026-12-01', '2026-12-31');
const MARCH_2025 = p('2025-03-01', '2025-03-31');

function setup(period: Period, today = TODAY) {
  const user = userEvent.setup();
  const onChange = vi.fn();
  function Host() {
    const [open, setOpen] = useState(false);
    return (
      <>
        <PeriodControl t={t} period={period} today={today} onChange={onChange} open={open} onOpenChange={setOpen} compact={false} alt="Alt" />
        <button type="button">grid</button>
      </>
    );
  }
  render(<Host />);
  const toggle = () => screen.getByRole('button', { name: new RegExp(`^${E['expert.period.label']}:`) });
  const openPicker = async () => {
    await user.click(toggle());
    return screen.getByRole('dialog', { name: E['expert.period.label'] });
  };
  return { user, onChange, toggle, openPicker };
}

const named = (picker: HTMLElement, name: string | RegExp) => within(picker).getByRole('button', { name });
const preset = (picker: HTMLElement, id: keyof typeof E) => named(picker, new RegExp(`^${E[id]}`));

describe('the toolbar', () => {
  it('names the period, its preset and its length; next stops at the unit that holds today', async () => {
    const { user, onChange, toggle } = setup(DECEMBER);
    expect(toggle()).toHaveAccessibleName('Davr: Shu oy, Dekabr 2026, 31 kun');
    const next = screen.getByRole('button', { name: /^Keyingi davr/ });
    expect(next).toHaveAttribute('aria-disabled', 'true');
    await user.click(next);
    expect(onChange).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: /^Oldingi davr/ }));
    expect(onChange).toHaveBeenLastCalledWith(p('2026-11-01', '2026-11-30'), null);
  });

  it('a past unit steps forward; its name has no preset', async () => {
    const { user, onChange, toggle } = setup(MARCH_2025);
    expect(toggle()).toHaveAccessibleName('Davr: Mart 2025, 31 kun');
    await user.click(screen.getByRole('button', { name: /^Keyingi davr/ }));
    expect(onChange).toHaveBeenLastCalledWith(p('2025-04-01', '2025-04-30'), null);
  });
});

describe('the picker', () => {
  it('opens on the chosen preset; arrows move, Enter picks it by name and focus returns to the button', async () => {
    const { user, onChange, toggle, openPicker } = setup(DECEMBER);
    const picker = await openPicker();
    // The header: what is shown and its length.
    expect(within(picker).getByText('Dekabr 2026').parentElement).toHaveTextContent(/^Dekabr 202631 kun$/);
    expect(preset(picker, 'expert.period.thisMonth')).toHaveFocus();
    expect(preset(picker, 'expert.period.thisMonth')).toHaveAttribute('aria-pressed', 'true');

    await user.keyboard('{ArrowDown}');
    expect(preset(picker, 'expert.period.quarter')).toHaveFocus();
    await user.keyboard('{ArrowRight}');
    expect(preset(picker, 'expert.period.lastQuarter')).toHaveFocus();
    await user.keyboard('{Enter}');
    expect(onChange).toHaveBeenLastCalledWith(p('2026-07-01', '2026-09-30'), 'lastQuarter');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(toggle()).toHaveFocus();
  });

  it('shows each preset’s dates', async () => {
    const { openPicker } = setup(DECEMBER);
    const picker = await openPicker();
    expect(preset(picker, 'expert.period.thisWeek')).toHaveTextContent('7–13-dekabr');
    expect(preset(picker, 'expert.period.lastWeek')).toHaveTextContent('30-noyabr – 6-dekabr');
    expect(preset(picker, 'expert.period.quarter')).toHaveTextContent('Oktabr – dekabr');
    expect(preset(picker, 'expert.period.lastYear')).toHaveTextContent('2025-yil');
    expect(preset(picker, 'expert.period.days7')).toHaveTextContent('2–8-dekabr');
  });

  it('March and the second quarter of last year: two clicks each', async () => {
    const { user, onChange, openPicker } = setup(DECEMBER);
    await user.click(named(await openPicker(), 'Mart 2025'));
    expect(onChange).toHaveBeenLastCalledWith(MARCH_2025, null);
    await user.click(named(await openPicker(), '2-chorak 2025'));
    expect(onChange).toHaveBeenLastCalledWith(p('2025-04-01', '2025-06-30'), null);
    await user.click(named(await openPicker(), 'Butun yil 2025'));
    expect(onChange).toHaveBeenLastCalledWith(p('2025-01-01', '2025-12-31'), null);
  });

  it('marks the unit that holds today and the chosen one; the future cannot be chosen; earlier years one click back', async () => {
    const { user, onChange, openPicker } = setup(p('2026-03-01', '2026-03-31'), '2026-03-15');
    const picker = await openPicker();
    const march = named(picker, 'Mart 2026');
    expect(march).toHaveAttribute('aria-current', 'date');
    expect(march).toHaveAttribute('aria-pressed', 'true');
    // It is also this month, so the focus starts on that preset.
    expect(preset(picker, 'expert.period.thisMonth')).toHaveFocus();
    expect(named(picker, '1-chorak 2026')).toHaveAttribute('aria-current', 'date');
    expect(named(picker, 'Fevral 2026')).toHaveAttribute('aria-pressed', 'false');

    const april = named(picker, 'Aprel 2026');
    expect(april).toHaveAttribute('aria-disabled', 'true');
    await user.click(april);
    await user.click(named(picker, '2-chorak 2026'));
    expect(onChange).not.toHaveBeenCalled();
    // Still focusable (the focus is not lost), but the arrows step over the future.
    expect(named(picker, '2-chorak 2026')).toHaveFocus();
    await user.keyboard('{ArrowUp}{ArrowRight}{ArrowRight}{ArrowRight}');
    expect(march).toHaveFocus();
    await user.keyboard('{ArrowDown}');
    expect(march).toHaveFocus();

    expect(named(picker, 'Keyingi yil')).toHaveAttribute('aria-disabled', 'true');
    await user.click(named(picker, 'Oldingi yil'));
    expect(within(picker).getByText('2024 – 2025')).toBeInTheDocument();
    await user.click(named(picker, 'Iyul 2024'));
    expect(onChange).toHaveBeenLastCalledWith(p('2024-07-01', '2024-07-31'), null);
  });

  it('a past month: focus starts on it in the calendar; arrows walk the months, PageUp goes a year back', async () => {
    const { user, onChange, openPicker } = setup(MARCH_2025);
    const picker = await openPicker();
    expect(named(picker, 'Mart 2025')).toHaveFocus();
    await user.keyboard('{ArrowLeft}');
    expect(named(picker, 'Fevral 2025')).toHaveFocus();
    await user.keyboard('{ArrowDown}');
    expect(named(picker, 'May 2025')).toHaveFocus();
    // From the first year's last quarter, down into the next year's first.
    await user.keyboard('{ArrowDown}{ArrowDown}{ArrowDown}');
    expect(named(picker, 'Fevral 2026')).toHaveFocus();
    // The cells stay, the years move: the same month a year back, then another.
    await user.keyboard('{PageUp}');
    expect(named(picker, 'Fevral 2025')).toHaveFocus();
    expect(within(picker).getByText('2024 – 2025')).toBeInTheDocument();
    await user.keyboard('{PageUp}{PageDown}');
    expect(named(picker, 'Fevral 2025')).toHaveFocus();
    await user.keyboard('{Enter}');
    expect(onChange).toHaveBeenLastCalledWith(p('2025-02-01', '2025-02-28'), null);
  });

  it('zoom: the day, week, quarter or year around the period in one click', async () => {
    const { user, onChange, openPicker } = setup(MARCH_2025);
    let picker = await openPicker();
    const grains = within(within(picker).getByRole('group', { name: E['expert.period.grain'] })).getAllByRole('button');
    expect(grains.map((b) => [b.textContent, b.getAttribute('aria-pressed')])).toEqual([
      ['Kun', 'false'],
      ['Hafta', 'false'],
      ['Oy', 'true'],
      ['Chorak', 'false'],
      ['Yil', 'false'],
    ]);
    // In: the unit of the first day (1 March 2025, a Saturday); out: the unit that holds the month.
    await user.click(grains[1]!);
    expect(onChange).toHaveBeenLastCalledWith(p('2025-02-24', '2025-03-02'), null);
    picker = await openPicker();
    await user.click(within(picker).getByRole('button', { name: 'Chorak' }));
    expect(onChange).toHaveBeenLastCalledWith(p('2025-01-01', '2025-03-31'), null);
  });

  it('zoom with today in the period: the unit that holds today', async () => {
    const { user, onChange, openPicker } = setup(p('2026-10-01', '2026-11-30'), '2026-11-18');
    const picker = await openPicker();
    expect(within(picker).getByRole('button', { name: 'Hafta' })).toHaveAttribute('title', '2026-yil 16–22-noyabr');
    await user.click(within(picker).getByRole('button', { name: 'Kun' }));
    expect(onChange).toHaveBeenLastCalledWith(p('2026-11-18', '2026-11-18'), null);
  });

  it('a custom range: checked, then shown', async () => {
    const { user, onChange, openPicker } = setup(DECEMBER);
    const picker = await openPicker();
    const [from, to] = [within(picker).getByLabelText(E['expert.period.from']), within(picker).getByLabelText(E['expert.period.to'])];
    const apply = within(picker).getByRole('button', { name: E['expert.period.apply'] });
    fireEvent.change(from, { target: { value: '2026-12-10' } });
    fireEvent.change(to, { target: { value: '2026-12-05' } });
    await user.click(apply);
    expect(within(picker).getByRole('alert')).toHaveTextContent(E['expert.period.err.order']);
    fireEvent.change(from, { target: { value: '2025-01-01' } });
    expect(within(picker).queryByRole('alert')).toBeNull();
    await user.click(apply);
    expect(within(picker).getByRole('alert')).toHaveTextContent('Davr koʻpi bilan 400 kun.');
    fireEvent.change(from, { target: { value: '2026-11-20' } });
    expect(within(picker).getByText('16 kun')).toBeInTheDocument();
    await user.click(apply);
    expect(onChange).toHaveBeenLastCalledWith(p('2026-11-20', '2026-12-05'), null);
  });

  it('Escape closes it and gives the focus back; focus moving elsewhere closes it too', async () => {
    const { user, toggle, openPicker } = setup(DECEMBER);
    await openPicker();
    await user.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(toggle()).toHaveFocus();

    await openPicker();
    // Shift+Tab from the picker's first stop (the grain switch) leaves it for the page behind.
    await user.click(screen.getByRole('button', { name: 'Kun' }));
    await openPicker();
    screen.getByRole('button', { name: 'Kun' }).focus();
    await user.tab({ shift: true });
    expect(screen.getByRole('button', { name: 'grid' })).toHaveFocus();
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});
