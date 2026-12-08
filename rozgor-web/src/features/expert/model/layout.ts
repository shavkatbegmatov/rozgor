/**
 * Screen-size maths of the workbench.
 *
 * Scale: the workbench sizes everything in rem, and while it is open the root font size is
 * 16 px × scale. Row and header heights are integer CSS pixels computed here (the virtual grid's
 * maths uses the same numbers the rows are drawn with), column and panel widths are kept unscaled
 * and multiplied when drawn.
 *
 * Tier: what fits, judged by the effective width (viewport ÷ scale) — 2560 px at 150 % lays out like
 * 1707 px at 100 %:
 *   compact  < 1600  filter rail folded to a strip, right panel as a drawer over the grid
 *   standard < 2400  all three regions side by side
 *   wide     ≥ 2400  wider panels, two panel sections at once, more columns
 * Below 1100 CSS px of viewport the workbench does not open (a calm notice instead).
 */
import type { Tier } from './columns';
import { MIN_VIEWPORT } from '../viewport';

export { MIN_VIEWPORT };

export type Density = 'compact' | 'medium' | 'comfortable';
export const DENSITIES: readonly Density[] = ['compact', 'medium', 'comfortable'];
const ROW_BASE: Record<Density, number> = { compact: 28, medium: 34, comfortable: 42 };

export const SCALES = [90, 100, 115, 130, 150] as const;
export type Scale = (typeof SCALES)[number];

/** Narrowest effective width a scale may leave (larger scales are not offered on that screen). */
const MIN_EFFECTIVE = 1100;

export function defaultScale(viewportWidth: number): Scale {
  if (viewportWidth >= 3600) return 150;
  if (viewportWidth >= 3200) return 130;
  return 100;
}

/** Scales that keep at least 1100 effective px on this viewport (90 % always). */
export function allowedScales(viewportWidth: number): Scale[] {
  return SCALES.filter((s) => s === 90 || (viewportWidth * 100) / s >= MIN_EFFECTIVE);
}

/** The chosen scale if it fits, else the largest one that does. */
export function effectiveScale(chosen: Scale | null, viewportWidth: number): Scale {
  const allowed = allowedScales(viewportWidth);
  const wanted = chosen ?? defaultScale(viewportWidth);
  return [...allowed].reverse().find((s) => s <= wanted) ?? 90;
}

export function tierOf(viewportWidth: number, scale: Scale): Tier {
  const effective = (viewportWidth * 100) / scale;
  if (effective >= 2400) return 'wide';
  if (effective >= 1600) return 'standard';
  return 'compact';
}

/** Row height in CSS px (an integer: the virtual grid places rows at i × height). */
export function rowHeight(density: Density, scale: Scale): number {
  return Math.round((ROW_BASE[density] * scale) / 100);
}

/** Header row height: a little taller than a medium row, whatever the density. */
export function headerHeight(scale: Scale): number {
  return Math.round((36 * scale) / 100);
}

/** Unscaled px → drawn px. */
export function px(unscaled: number, scale: Scale): number {
  return Math.round((unscaled * scale) / 100);
}

export const RAIL = { width: 256, min: 208, max: 420, folded: 44 } as const;
export const PANEL = { width: 360, wideWidth: 440, min: 300, max: 720 } as const;
