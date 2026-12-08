import { describe, expect, it } from 'vitest';
import { formatDayInput, parseDateInput, parseTimeInput } from './parse';
import { pageRows, scrollLeftFor, scrollTopFor, visibleRange } from './virtual';

describe('visibleRange', () => {
  const view = { scrollTop: 0, height: 436, header: 36, row: 34 };

  it('renders the rows under the header plus overscan, never past the ends', () => {
    // 400 px of body: rows 0..11 (row 11 is partly visible).
    expect(visibleRange(view, 1000, 0)).toEqual({ start: 0, end: 12 });
    expect(visibleRange(view, 1000, 5)).toEqual({ start: 0, end: 17 });
    expect(visibleRange(view, 5, 5)).toEqual({ start: 0, end: 5 });
    expect(visibleRange(view, 0)).toEqual({ start: 0, end: 0 });
  });

  it('is exact deep into a long list', () => {
    const deep = { ...view, scrollTop: 34 * 15_000 + 10 };
    // The body shows [510 010, 510 410): row 15 000 is cut at the top, row 15 012 ([510 408, 510 442)) at the bottom.
    expect(visibleRange(deep, 20_000, 0)).toEqual({ start: 15_000, end: 15_013 });
    expect(visibleRange({ ...view, scrollTop: 34 * 19_999 }, 20_000, 3)).toEqual({ start: 19_996, end: 20_000 });
  });
});

describe('scrolling a row or a column into view', () => {
  const view = { scrollTop: 340, height: 436, header: 36, row: 34 };

  it('scrolls the least: up to the row top, down to its bottom, else stays', () => {
    expect(scrollTopFor(5, view)).toBe(170);
    expect(scrollTopFor(10, view)).toBe(340);
    // Body shows [340, 740): row 21 ends at 748 → scroll by 8.
    expect(scrollTopFor(21, view)).toBe(748 - 400);
    expect(scrollTopFor(15, view)).toBe(340);
  });

  it('pages by whole rows less one', () => {
    expect(pageRows(view)).toBe(10);
    expect(pageRows({ height: 40, header: 36, row: 34 })).toBe(1);
  });

  it('keeps a column clear of the frozen ones', () => {
    // Frozen 168 px; the viewport is 1000 px wide.
    expect(scrollLeftFor(400, 150, 168, 300, 1000, false)).toBe(232);
    expect(scrollLeftFor(1200, 150, 168, 0, 1000, false)).toBe(350);
    expect(scrollLeftFor(500, 150, 168, 0, 1000, false)).toBe(0);
    expect(scrollLeftFor(36, 28, 168, 500, 1000, true)).toBe(500);
    // Wider than what is left: its start wins.
    expect(scrollLeftFor(1200, 1000, 168, 0, 1000, false)).toBe(1032);
  });
});

describe('typed dates and times', () => {
  it('reads day-first dates, a bare day in the row month, and ISO', () => {
    expect(parseDateInput('14.11.2026', '2026-10-01')).toBe('2026-11-14');
    expect(parseDateInput(' 3/2/26 ', '2026-10-01')).toBe('2026-02-03');
    expect(parseDateInput('3-2', '2025-10-01')).toBe('2025-02-03');
    expect(parseDateInput('7', '2026-10-21')).toBe('2026-10-07');
    expect(parseDateInput('2026-1-5', '2026-10-21')).toBe('2026-01-05');
  });

  it('refuses what is not a real date', () => {
    for (const text of ['', '31.02.2026', '32', '0.1.2026', '1.13', 'ertaga', '14.11.226']) {
      expect(parseDateInput(text, '2026-10-01')).toBeNull();
    }
  });

  it('reads times with or without a separator', () => {
    expect(['9:30', '09.30', '930', '0930', '9', '23 59'].map(parseTimeInput)).toEqual(['09:30', '09:30', '09:30', '09:30', '09:00', '23:59']);
    for (const text of ['24:00', '9:60', '12345', 'ab', '']) expect(parseTimeInput(text)).toBeNull();
  });

  it('shows a day as dd.mm.yyyy', () => {
    expect(formatDayInput('2026-01-05')).toBe('05.01.2026');
  });
});
