import { describe, expect, it } from 'vitest';
import type { BreakdownRow, Goal } from '../../api/types';
import { monthKey, monthOf } from '../../lib/dates';
import { saveMethod } from '../../lib/download';
import type { TelegramWebApp } from '../../shell/telegram-types';
import { makeAccount, makeCategory } from '../../test/fixtures';
import { analyticsView, calendarMonths, categoryShares, floorPercent, monthRange, monthTotals, monthlySeries, plainShares, unusualBasis, unusualBlocks } from './analyticsModel';
import { barWidth, budgetState, clampBudgetMonth, safeToSpendBudgets } from './budgetModel';
import { exportRange, presetDays } from './exportModel';
import { buildGoalCreate, buildGoalPatch, goalStatus, sortGoals, type GoalFormState } from './goalModel';

const budget = (over: Partial<Parameters<typeof budgetState>[0]> = {}) => ({ remainingMinor: 100, percent: 50, alertPercent: 80, ...over });

describe('budget state', () => {
  it('under the alert level, at it, exactly full, over', () => {
    expect(budgetState(budget({ percent: 79 }))).toBe('ok');
    expect(budgetState(budget({ percent: 80 }))).toBe('alert');
    expect(budgetState(budget({ percent: 99 }))).toBe('alert');
    expect(budgetState(budget({ percent: 100, remainingMinor: 0 }))).toBe('full');
    // Floored percent 100 with one tiyin over is still "over": the remaining amount decides.
    expect(budgetState(budget({ percent: 100, remainingMinor: -1 }))).toBe('over');
    expect(budgetState(budget({ percent: 250, remainingMinor: -5_000 }))).toBe('over');
  });

  it('bars fill at most 100%', () => {
    expect(barWidth(0)).toBe(0);
    expect(barWidth(62)).toBe(62);
    expect(barWidth(125)).toBe(100);
    expect(barWidth(-3)).toBe(0);
  });

  it('only current overall limits carry the safe-to-spend figure', () => {
    const base = { id: 1, currency: 'UZS', amountMinor: 1, alertPercent: 80, archived: false, spentMinor: 0, remainingMinor: 1, percent: 0 };
    const list = [
      { ...base, id: 1, categoryId: null, safeToSpendTodayMinor: 500 },
      { ...base, id: 2, categoryId: 5, safeToSpendTodayMinor: null },
      { ...base, id: 3, categoryId: null, safeToSpendTodayMinor: null },
      { ...base, id: 4, categoryId: null, safeToSpendTodayMinor: 0, archived: true },
    ];
    expect(safeToSpendBudgets(list).map((b) => b.id)).toEqual([1]);
  });
});

describe('budget month switcher bounds', () => {
  it('current month comes from the household zone, not the device', () => {
    // 30 Nov 20:30 UTC is already 1 December in Tashkent (UTC+5), still November in New York.
    const instant = new Date('2026-11-30T20:30:00Z');
    expect(monthKey(monthOf(instant, 'Asia/Tashkent'))).toBe('2026-12');
    expect(monthKey(monthOf(instant, 'America/New_York'))).toBe('2026-11');
    const tashkent = monthOf(instant, 'Asia/Tashkent');
    expect(monthKey(clampBudgetMonth({ year: 2026, month: 12 }, tashkent))).toBe('2026-12');
    expect(monthKey(clampBudgetMonth({ year: 2026, month: 12 }, monthOf(instant, 'America/New_York')))).toBe('2026-11');
  });

  it('never past the current month, at most eleven months back, a bad value → current', () => {
    const now = { year: 2026, month: 3 };
    expect(monthKey(clampBudgetMonth({ year: 2027, month: 1 }, now))).toBe('2026-03');
    expect(monthKey(clampBudgetMonth({ year: 2025, month: 4 }, now))).toBe('2025-04');
    expect(monthKey(clampBudgetMonth({ year: 2025, month: 3 }, now))).toBe('2025-04');
    expect(monthKey(clampBudgetMonth(null, now))).toBe('2026-03');
  });
});

const goal = (over: Partial<Goal> = {}): Goal => ({
  id: 1,
  title: 'Mashina',
  icon: 'car',
  targetMinor: 800_000,
  currency: 'USD',
  accountId: 10,
  memberId: null,
  targetOn: null,
  savedMinor: 200_000,
  percent: 25,
  monthlyNeededMinor: null,
  achieved: false,
  archived: false,
  createdAt: '2026-01-01T00:00:00Z',
  ...over,
});

describe('goal progress', () => {
  it('a dated goal ahead: the server`s monthly figure and what is missing', () => {
    expect(goalStatus(goal({ targetOn: '2027-11-15', monthlyNeededMinor: 50_000 }), '2026-11-15')).toEqual({ kind: 'onTrack', monthly: 50_000n, missing: 600_000n, dueOn: '2027-11-15' });
    // Due today still counts as ahead.
    expect(goalStatus(goal({ targetOn: '2026-11-15', monthlyNeededMinor: 600_000 }), '2026-11-15').kind).toBe('onTrack');
  });

  it('a past date: overdue with what is still missing', () => {
    expect(goalStatus(goal({ targetOn: '2026-10-01', monthlyNeededMinor: 600_000 }), '2026-11-15')).toEqual({ kind: 'overdue', missing: 600_000n, dueOn: '2026-10-01' });
  });

  it('no date; achieved (also when saved is above target)', () => {
    expect(goalStatus(goal(), '2026-11-15')).toEqual({ kind: 'noDate', missing: 600_000n });
    expect(goalStatus(goal({ savedMinor: 900_000, percent: 100, achieved: true, targetOn: '2020-01-01' }), '2026-11-15')).toEqual({ kind: 'achieved' });
  });

  it('sorts unfinished dated goals first, then undated, then achieved', () => {
    const list = [goal({ id: 1, achieved: true }), goal({ id: 2 }), goal({ id: 3, targetOn: '2027-05-01' }), goal({ id: 4, targetOn: '2026-12-01' })];
    expect(sortGoals(list).map((g) => g.id)).toEqual([4, 3, 2, 1]);
  });
});

const form = (over: Partial<GoalFormState> = {}): GoalFormState => ({
  title: 'Toʻy',
  icon: 'party',
  target: '60 000 000',
  targetOn: '2027-09-01',
  memberId: 7,
  accountMode: 'new',
  accountId: null,
  newName: 'Toʻy uchun',
  newType: 'deposit',
  newCurrency: 'UZS',
  ...over,
});

describe('goal form bodies', () => {
  const accounts = [makeAccount({ id: 10, currency: 'USD' }), makeAccount({ id: 11, currency: 'UZS' })];

  it('a new savings account: newAccount, owned by whoever the goal is for, in its currency', () => {
    expect(buildGoalCreate(form(), accounts, 'UZS').body).toEqual({
      title: 'Toʻy',
      icon: 'party',
      targetMinor: 6_000_000_000,
      newAccount: { name: 'Toʻy uchun', type: 'deposit', currency: 'UZS', ownerMemberId: 7 },
      memberId: 7,
      targetOn: '2027-09-01',
    });
  });

  it('an existing account: accountId, the target typed in that account`s currency', () => {
    const { body } = buildGoalCreate(form({ accountMode: 'existing', accountId: 10, target: '8 000,50', targetOn: '', memberId: null }), accounts, 'UZS');
    expect(body).toEqual({ title: 'Toʻy', icon: 'party', targetMinor: 800_050, accountId: 10, memberId: null });
  });

  it('missing pieces are errors, not requests', () => {
    expect(buildGoalCreate(form({ title: ' ', target: '', newName: '' }), accounts, 'UZS')).toMatchObject({ body: null, errors: { title: 'required', target: 'empty', newName: 'required' } });
    expect(buildGoalCreate(form({ accountMode: 'existing' }), accounts, 'UZS').errors.account).toBe('required');
  });

  it('a patch has only what changed; clearing the date sends null', () => {
    const original = goal({ targetOn: '2027-01-01', memberId: 7 });
    const state = form({ title: 'Mashina', icon: 'car', target: '8 000', targetOn: '', memberId: 7, accountMode: 'existing', accountId: 10 });
    expect(buildGoalPatch(original, state, accounts).body).toEqual({ targetOn: null });
    expect(buildGoalPatch(original, { ...state, targetOn: '2027-01-01' }, accounts).body).toEqual({});
  });
});

// ── Analytics ──────────────────────────────────────────────────────────────

describe('analytics: window and month', () => {
  const now = { year: 2026, month: 11 };
  const view = (range: string | null, month: string | null) => {
    const v = analyticsView(now, range, month ? { year: Number(month.slice(0, 4)), month: Number(month.slice(5)) } : null);
    return { range: v.range, month: monthKey(v.month), tooOld: v.tooOld ? monthKey(v.tooOld) : null };
  };
  it('keeps the chosen window when the month fits it', () => {
    expect(view(null, null)).toEqual({ range: 6, month: '2026-11', tooOld: null });
    expect(view(null, '2026-06')).toEqual({ range: 6, month: '2026-06', tooOld: null });
    expect(view('12', '2026-06')).toEqual({ range: 12, month: '2026-06', tooOld: null });
  });
  it('widens to 12 or 24 months for an older month instead of dropping it', () => {
    expect(view(null, '2026-05')).toEqual({ range: 12, month: '2026-05', tooOld: null });
    expect(view(null, '2025-12')).toEqual({ range: 12, month: '2025-12', tooOld: null });
    expect(view(null, '2025-11')).toEqual({ range: 24, month: '2025-11', tooOld: null });
    expect(view('12', '2024-12')).toEqual({ range: 24, month: '2024-12', tooOld: null });
  });
  it('older than 24 months: the current month, and says which month could not be shown; the future is now', () => {
    expect(view(null, '2024-11')).toEqual({ range: 6, month: '2026-11', tooOld: '2024-11' });
    expect(view('12', '2027-01')).toEqual({ range: 12, month: '2026-11', tooOld: null });
  });
});

describe('analytics: monthly series', () => {
  const months = monthRange({ year: 2026, month: 2 }, 6);

  it('the range ends with the current month and crosses the year', () => {
    expect(months.map(monthKey)).toEqual(['2025-09', '2025-10', '2025-11', '2025-12', '2026-01', '2026-02']);
    expect(monthRange({ year: 2026, month: 11 }, 12).map(monthKey)[0]).toBe('2025-12');
  });

  it('per currency, missing months as zero, out-of-range rows ignored, heights relative to the largest value', () => {
    const rows = [
      { month: '2025-10', currency: 'UZS', expenseMinor: 400_000, incomeMinor: 800_000 },
      { month: '2026-02', currency: 'UZS', expenseMinor: 200_000, incomeMinor: 0 },
      { month: '2026-01', currency: 'USD', expenseMinor: 5_000, incomeMinor: 0 },
      { month: '2025-01', currency: 'UZS', expenseMinor: 9_999_999, incomeMinor: 0 },
    ];
    const series = monthlySeries(rows, months);
    expect(series.map((s) => s.currency)).toEqual(['UZS', 'USD']);
    const uzs = series[0]!;
    expect(uzs.points.map((p) => p.expense)).toEqual([0n, 400_000n, 0n, 0n, 0n, 200_000n]);
    expect(uzs.points[1]).toMatchObject({ expenseHeight: 50, incomeHeight: 100 });
    expect(uzs.points[5]).toMatchObject({ expenseHeight: 25, incomeHeight: 0 });
    expect(uzs.totalExpense).toBe(600_000n);
    expect(uzs.totalIncome).toBe(800_000n);
    // USD is never mixed into soʻm: its own series, its own scale.
    expect(series[1]!.points[4]).toMatchObject({ expense: 5_000n, expenseHeight: 100 });
    expect(monthTotals(series, '2026-01')).toEqual([{ currency: 'USD', expense: 5_000n, income: 0n }]);
  });

  it('a tiny value still shows a sliver', () => {
    const [s] = monthlySeries([{ month: '2026-02', currency: 'UZS', expenseMinor: 1, incomeMinor: 1_000_000 }], months);
    expect(s!.points[5]!.expenseHeight).toBe(2);
  });
});

const row = (key: string, expenseMinor: number, incomeMinor = 0, currency = 'UZS', count = 1): BreakdownRow => ({ key, currency, expenseMinor, incomeMinor, count });

describe('analytics: breakdowns', () => {
  it('floors percentages like the server', () => {
    expect(floorPercent(2n, 3n)).toBe(66);
    expect(floorPercent(1n, 3n)).toBe(33);
    expect(floorPercent(1n, 1000n)).toBe(0);
    expect(floorPercent(5n, 0n)).toBe(0);
  });

  it('by category: subcategories rolled into their parent, expense and income apart, per currency', () => {
    const categories = [makeCategory({ id: 1, kind: 'expense' }), makeCategory({ id: 2, kind: 'expense', parentId: 1 }), makeCategory({ id: 3, kind: 'expense' }), makeCategory({ id: 9, kind: 'income' })];
    const blocks = categoryShares([row('2', 300, 0, 'UZS', 2), row('1', 100), row('3', 200, 0, 'UZS', 4), row('9', 0, 5_000), row('3', 7, 0, 'USD')], categories);
    expect(blocks.map((b) => `${b.kind}:${b.currency}`)).toEqual(['expense:UZS', 'expense:USD', 'income:UZS']);
    expect(blocks[0]!.rows).toEqual([
      { key: '1', amount: 400n, count: 3, percent: 66, width: 100 },
      { key: '3', amount: 200n, count: 4, percent: 33, width: 50 },
    ]);
    expect(blocks[0]!.total).toBe(600n);
    expect(blocks[2]!.rows[0]).toMatchObject({ key: '9', amount: 5_000n, percent: 100 });
  });

  it('by member and by account type keep the server keys (including "none")', () => {
    const blocks = plainShares([row('card', 700), row('cash', 300), row('none', 1)]);
    expect(blocks[0]!.rows.map((r) => [r.key, r.percent, r.width])).toEqual([
      ['card', 69, 100],
      ['cash', 29, 42],
      ['none', 0, 1],
    ]);
  });
});

describe('analytics: odatdagidan koʻp', () => {
  const item = (categoryId: number, amountMinor: number, usualMinor: number, currency = 'UZS') => ({
    categoryId,
    currency,
    amountMinor,
    usualMinor,
    percent: Math.floor(((amountMinor - usualMinor) * 100) / usualMinor),
  });

  it('one block per currency in the order they come, rows by the largest excess, amounts as BigInt', () => {
    const blocks = unusualBlocks([item(7, 130_000, 100_000, 'UZS'), item(3, 900_000, 300_000, 'UZS'), item(5, 2_000, 1_000, 'USD'), item(4, 130_000, 100_000, 'UZS')]);
    expect(blocks.map((b) => b.currency)).toEqual(['UZS', 'USD']);
    // Excess 600 000, then two of 30 000 — the smaller category id first.
    expect(blocks[0]!.rows).toEqual([
      { categoryId: 3, amount: 900_000n, usual: 300_000n, percent: 200 },
      { categoryId: 4, amount: 130_000n, usual: 100_000n, percent: 30 },
      { categoryId: 7, amount: 130_000n, usual: 100_000n, percent: 30 },
    ]);
    expect(blocks[1]!.rows).toEqual([{ categoryId: 5, amount: 2_000n, usual: 1_000n, percent: 100 }]);
  });

  it('nothing unusual: no blocks', () => {
    expect(unusualBlocks([])).toEqual([]);
  });

  it('the note: days 1–N in the current month, the three whole months before a past one', () => {
    expect(unusualBasis({ baselineMonths: ['2026-08', '2026-09', '2026-10'], throughDay: 15 })).toEqual({ kind: 'days', throughDay: 15 });
    expect(unusualBasis({ baselineMonths: ['2025-11', '2025-12', '2026-01'], throughDay: null })).toEqual({
      kind: 'months',
      from: { year: 2025, month: 11 },
      to: { year: 2026, month: 1 },
    });
    // An unreadable list gives no note rather than a wrong one.
    expect(unusualBasis({ baselineMonths: [], throughDay: null })).toBeNull();
  });
});

describe('analytics: calendar', () => {
  it('Monday-first weeks with padding; February 2026 starts on a Sunday', () => {
    const [cal] = calendarMonths([row('2026-02-01', 100), row('2026-02-28', 400)], { year: 2026, month: 2 });
    expect(cal!.weeks).toHaveLength(5);
    expect(cal!.weeks[0]!.slice(0, 6)).toEqual([null, null, null, null, null, null]);
    expect(cal!.weeks[0]![6]).toMatchObject({ day: '2026-02-01', date: 1, level: 1, height: 25 });
    expect(cal!.weeks[4]![5]).toMatchObject({ day: '2026-02-28', level: 4, height: 100 });
    expect(cal!.weeks[4]![6]).toBeNull();
  });

  it('a leap February has 29 days; a month starting on Monday needs no padding', () => {
    const [leap] = calendarMonths([row('2028-02-29', 5)], { year: 2028, month: 2 });
    expect(leap!.weeks.flat().filter(Boolean)).toHaveLength(29);
    // June 2026 starts on a Monday.
    const [june] = calendarMonths([row('2026-06-01', 5)], { year: 2026, month: 6 });
    expect(june!.weeks[0]![0]).toMatchObject({ day: '2026-06-01' });
  });

  it('ignores days of neighbouring months (local dates around the edges) and ranks the heaviest days', () => {
    const [cal] = calendarMonths([row('2026-10-31', 999), row('2026-11-01', 50), row('2026-11-30', 300), row('2026-11-15', 300), row('2026-12-01', 999), row('2026-11-07', 10)], { year: 2026, month: 11 });
    const days = cal!.weeks.flat().filter((d) => d !== null);
    expect(days).toHaveLength(30);
    expect(cal!.max).toBe(300n);
    expect(cal!.top.map((d) => d.day)).toEqual(['2026-11-15', '2026-11-30', '2026-11-01']);
    expect(days.find((d) => d.day === '2026-11-07')).toMatchObject({ level: 1 });
    expect(days.find((d) => d.day === '2026-11-02')).toMatchObject({ level: 0, expense: 0n, height: 0 });
  });

  it('income-only currencies get no calendar', () => {
    expect(calendarMonths([row('2026-11-05', 0, 500)], { year: 2026, month: 11 })).toEqual([]);
  });
});

describe('export range', () => {
  const tz = 'Asia/Tashkent';
  it('inclusive days → [from, to) at local midnight', () => {
    expect(exportRange('2026-11-01', '2026-11-15', '2026-11-15', tz)).toEqual({ from: '2026-10-31T19:00:00.000Z', to: '2026-11-15T19:00:00.000Z' });
  });

  it('rejects reversed, future and over-400-day ranges', () => {
    expect(exportRange('2026-11-10', '2026-11-01', '2026-11-15', tz)).toEqual({ error: 'range' });
    expect(exportRange('2026-11-01', '2026-11-16', '2026-11-15', tz)).toEqual({ error: 'future' });
    expect(exportRange('2025-10-10', '2026-11-14', '2026-11-15', tz)).toEqual({ error: 'too_long' });
    expect('from' in exportRange('2025-10-11', '2026-11-14', '2026-11-15', tz)).toBe(true);
  });

  it('presets', () => {
    const now = new Date('2026-11-15T07:00:00Z');
    expect(presetDays('thisMonth', '2026-11-15', tz, now)).toEqual({ from: '2026-11-01', to: '2026-11-15' });
    expect(presetDays('lastMonth', '2026-11-15', tz, now)).toEqual({ from: '2026-10-01', to: '2026-10-31' });
    expect(presetDays('last12', '2026-11-15', tz, now)).toEqual({ from: '2025-12-01', to: '2026-11-15' });
  });
});

describe('how a file can be saved', () => {
  const file = new File(['x'], 'a.csv', { type: 'text/csv' });
  const tg = (platform: string) => ({ kind: 'telegram' as const, webApp: { platform } as TelegramWebApp });
  const share = { canShareFiles: () => true };
  const noShare = { canShareFiles: () => false };

  it('browser and desktop / web Telegram: a normal download', () => {
    expect(saveMethod({ kind: 'browser', webApp: null }, file, noShare)).toBe('anchor');
    for (const p of ['tdesktop', 'macos', 'weba', 'webk']) expect(saveMethod(tg(p), file, noShare), p).toBe('anchor');
  });

  it('Telegram on phones: the share sheet when it takes files, otherwise nothing', () => {
    expect(saveMethod(tg('ios'), file, share)).toBe('share');
    expect(saveMethod(tg('android'), file, noShare)).toBe('none');
    expect(saveMethod({ kind: 'telegram', webApp: null }, file, noShare)).toBe('none');
  });
});
