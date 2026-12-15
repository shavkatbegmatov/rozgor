import { describe, expect, it } from 'vitest';
import { DEFAULT_COLUMN_PREFS, RECONCILE_DROP, fitColumns, layoutColumns, moveColumn, nudgeColumn } from './columns';
import { RAIL, allowedScales, px, defaultScale, effectiveScale, headerHeight, rowHeight, tierOf } from './layout';
import { DEFAULT_PREFS, isPanelOpen, isRailOpen, panelWidthOf, parsePrefs } from './prefs';

describe('scale and tiers', () => {
  it('defaults to a larger scale on 4K-class screens only', () => {
    expect(defaultScale(1920)).toBe(100);
    expect(defaultScale(2560)).toBe(100);
    expect(defaultScale(3200)).toBe(130);
    expect(defaultScale(3840)).toBe(150);
  });

  it('never offers a scale that leaves less than 1100 effective pixels', () => {
    expect(allowedScales(1280)).toEqual([90, 100, 115]);
    expect(allowedScales(1100)).toEqual([90, 100]);
    expect(effectiveScale(150, 1280)).toBe(115);
    expect(effectiveScale(null, 3840)).toBe(150);
    expect(effectiveScale(90, 3840)).toBe(90);
  });

  it('lays out by the effective width', () => {
    expect(tierOf(1280, 100)).toBe('compact');
    expect(tierOf(1920, 100)).toBe('standard');
    expect(tierOf(1920, 130)).toBe('compact');
    expect(tierOf(2560, 100)).toBe('wide');
    expect(tierOf(3840, 150)).toBe('wide');
  });

  it('fits the default columns beside the default rail and panel: no sideways scroll at 1280, 1920 and 2560', () => {
    const scrollbar = 16;
    for (const [viewport, tier] of [
      [1280, 'compact'],
      [1920, 'standard'],
      [2560, 'wide'],
    ] as const) {
      const columns = layoutColumns(DEFAULT_COLUMN_PREFS, tier).reduce((sum, c) => sum + c.width, 0);
      // Compact: the rail is a strip and the panel a drawer over the grid.
      const beside = tier === 'compact' ? RAIL.folded : DEFAULT_PREFS.railWidth + panelWidthOf(DEFAULT_PREFS, tier);
      expect(columns).toBeLessThanOrEqual(viewport - beside - scrollbar);
    }
  });

  it('gives whole-pixel row heights', () => {
    expect([rowHeight('compact', 100), rowHeight('medium', 100), rowHeight('comfortable', 100)]).toEqual([28, 34, 42]);
    expect(rowHeight('medium', 115)).toBe(39);
    expect(rowHeight('compact', 150)).toBe(42);
    expect(headerHeight(130)).toBe(47);
  });
});

describe('columns', () => {
  it('shows the secondary columns by default only on wide screens', () => {
    const standard = layoutColumns(DEFAULT_COLUMN_PREFS, 'standard').map((c) => c.def.id);
    const wide = layoutColumns(DEFAULT_COLUMN_PREFS, 'wide').map((c) => c.def.id);
    expect(standard).toEqual(['select', 'status', 'date', 'time', 'type', 'category', 'amount', 'balance', 'mark', 'account', 'toAccount', 'member', 'note', 'links']);
    expect(wide.slice(-4)).toEqual(['source', 'createdBy', 'createdAt', 'updatedAt']);
    expect(wide).not.toContain('toAmount');
  });

  it('keeps the frozen columns first and in place', () => {
    let prefs = moveColumn(DEFAULT_COLUMN_PREFS, 'note', 'time');
    prefs = moveColumn(prefs, 'date', null);
    prefs = { ...prefs, visible: { date: false, member: false, toAmount: true }, widths: { note: 9999, amount: 10 } };
    const laid = layoutColumns(prefs, 'standard');
    expect(laid.map((c) => c.def.id).slice(0, 6)).toEqual(['select', 'status', 'date', 'note', 'time', 'type']);
    expect(laid.map((c) => c.def.id)).toContain('toAmount');
    expect(laid.map((c) => c.def.id)).not.toContain('member');
    expect(laid.find((c) => c.def.id === 'note')?.width).toBe(640);
    expect(laid.find((c) => c.def.id === 'amount')?.width).toBe(100);
    expect(laid.map((c) => c.index)).toEqual(laid.map((_, i) => i));
  });

  it('nudges a column one step', () => {
    const prefs = nudgeColumn(DEFAULT_COLUMN_PREFS, 'type', -1);
    expect(layoutColumns(prefs, 'standard').map((c) => c.def.id).slice(3, 5)).toEqual(['type', 'time']);
    expect(nudgeColumn(prefs, 'type', -1)).toBe(prefs);
  });
});

describe('preferences', () => {
  it('fall back to defaults on anything unexpected', () => {
    expect(parsePrefs(null)).toEqual(DEFAULT_PREFS);
    expect(parsePrefs('not json')).toEqual(DEFAULT_PREFS);
    expect(parsePrefs('[1,2]')).toEqual(DEFAULT_PREFS);
    const p = parsePrefs(
      JSON.stringify({
        density: 'huge',
        scale: 125,
        railWidth: 9999,
        railOpen: { compact: true, wide: 'yes' },
        panelWidth: { wide: 500, standard: 'x' },
        panelTab: 'changes',
        sort: [{ col: 'amount', dir: 'asc' }, { col: 'select', dir: 'asc' }, { col: 'note', dir: 'up' }],
        groupBy: 'day',
        columns: { order: ['note', 'bogus'], visible: { date: false, source: true }, widths: { select: 80, note: 50 } },
      }),
    );
    expect(p).toMatchObject({
      density: 'medium',
      scale: null,
      railWidth: 420,
      railOpen: { compact: true },
      panelWidth: { wide: 500 },
      panelTab: 'changes',
      sort: [{ col: 'amount', dir: 'asc' }],
      groupBy: 'day',
      columns: { order: ['note'], visible: { source: true }, widths: { note: 140 } },
    });
  });

  it('keep a known period preset (an id, never dates) and drop anything else', () => {
    const preset = (value: unknown) => parsePrefs(JSON.stringify({ periodPreset: value })).periodPreset;
    expect(DEFAULT_PREFS.periodPreset).toBeNull();
    expect(preset('thisMonth')).toBe('thisMonth');
    expect(preset('quarter')).toBe('quarter');
    expect(preset('last12')).toBe('last12');
    for (const bad of ['nextMonth', 'THISMONTH', '', 7, null, { from: '2026-12-01', to: '2026-12-31' }, ['thisMonth']]) expect(preset(bad)).toBeNull();
    // Written before the field existed: the default.
    expect(parsePrefs(JSON.stringify({ density: 'compact' })).periodPreset).toBeNull();
  });

  it('shows the marks in a reconciliation even where they are turned off', () => {
    const ids = (prefs: typeof DEFAULT_COLUMN_PREFS, tier: 'compact' | 'standard', rec: boolean) => layoutColumns(prefs, tier, rec).map((c) => c.def.id);
    expect(ids(DEFAULT_COLUMN_PREFS, 'compact', false)).not.toContain('mark');
    expect(ids(DEFAULT_COLUMN_PREFS, 'compact', true).slice(6, 9)).toEqual(['amount', 'balance', 'mark']);
    const off = { ...DEFAULT_COLUMN_PREFS, visible: { mark: false } };
    expect(ids(off, 'standard', false)).not.toContain('mark');
    expect(ids(off, 'standard', true).slice(6, 9)).toEqual(['amount', 'balance', 'mark']);
    // Turned on and moved elsewhere, it stays where the user put it.
    const moved = moveColumn(DEFAULT_COLUMN_PREFS, 'mark', 'note');
    expect(ids(moved, 'standard', true).filter((id) => id === 'mark')).toHaveLength(1);
  });

  it('fold the rail and the panel on compact screens by default', () => {
    expect(isRailOpen(DEFAULT_PREFS, 'compact')).toBe(false);
    expect(isRailOpen(DEFAULT_PREFS, 'standard')).toBe(true);
    expect(isPanelOpen(DEFAULT_PREFS, 'compact')).toBe(false);
    expect(isRailOpen({ ...DEFAULT_PREFS, railOpen: { compact: true } }, 'compact')).toBe(true);
    expect(panelWidthOf(DEFAULT_PREFS, 'wide')).toBeGreaterThan(panelWidthOf(DEFAULT_PREFS, 'standard'));
  });
});

describe('a reconciliation on a compact screen', () => {
  it('drops the less needed columns until the essential ones fit 1280 px (folded rail, scrollbar)', () => {
    const laid = layoutColumns(DEFAULT_COLUMN_PREFS, 'compact', true);
    const available = 1280 - RAIL.folded - 17 - 2;
    const fitted = fitColumns(laid, available, 100, RECONCILE_DROP);
    const ids = fitted.map((c) => c.def.id);
    for (const id of ['date', 'type', 'category', 'amount', 'balance', 'mark', 'account', 'toAccount', 'note'] as const) expect(ids).toContain(id);
    expect(fitted.reduce((sum, c) => sum + px(c.width, 100), 0)).toBeLessThanOrEqual(available);
    expect(fitted.map((c) => c.index)).toEqual(fitted.map((_, i) => i));
    // With room to spare nothing is left out.
    expect(fitColumns(laid, 5000, 100, RECONCILE_DROP)).toBe(laid);
  });
});
