/**
 * View preferences of this device: density, scale, columns, panel sizes, sort, grouping and the
 * period preset last chosen by name. Only how the workbench looks and which relative period it opens
 * on (an id such as "thisMonth", never dates) — never transactions, filters or the draft. Read
 * defensively (another version of the app may have written it).
 */
import { STORAGE_KEYS, storageGet, storageSet } from '../../../lib/storage';
import { DEFAULT_SORT, GROUP_BYS, MAX_SORT_LEVELS, type GroupBy, type SortColumn, type SortKey } from './arrange';
import { COLUMN, COLUMN_IDS, DEFAULT_COLUMN_PREFS, clampWidth, type ColumnId, type ColumnPrefs, type Tier } from './columns';
import { DENSITIES, PANEL, RAIL, SCALES, type Density, type Scale } from './layout';
import { isPresetId, type PresetId } from './period';

export type PanelTab = 'selection' | 'changes' | 'summary' | 'tools';
export const PANEL_TABS: readonly PanelTab[] = ['selection', 'changes', 'summary', 'tools'];
const TIERS: readonly Tier[] = ['compact', 'standard', 'wide'];

export interface ViewPrefs {
  density: Density;
  /** null: the default for the screen width. */
  scale: Scale | null;
  columns: ColumnPrefs;
  /** Explicit open/closed per tier; missing: the tier's default. */
  railOpen: Partial<Record<Tier, boolean>>;
  railWidth: number;
  panelOpen: Partial<Record<Tier, boolean>>;
  /** Unscaled px per tier; missing: the tier's default. */
  panelWidth: Partial<Record<Tier, number>>;
  panelTab: PanelTab;
  /** Wide screens: a second section below the first. */
  panelSplit: boolean;
  panelTab2: PanelTab;
  sort: SortKey[];
  groupBy: GroupBy;
  /** Opens on this preset, resolved against the day it opens; null: the default one. */
  periodPreset: PresetId | null;
}

export const DEFAULT_PREFS: ViewPrefs = {
  density: 'medium',
  scale: null,
  columns: DEFAULT_COLUMN_PREFS,
  railOpen: {},
  railWidth: RAIL.width,
  panelOpen: {},
  panelWidth: {},
  panelTab: 'selection',
  panelSplit: true,
  panelTab2: 'changes',
  sort: [...DEFAULT_SORT],
  groupBy: 'none',
  periodPreset: null,
};

export const isRailOpen = (p: ViewPrefs, tier: Tier) => p.railOpen[tier] ?? tier !== 'compact';
export const isPanelOpen = (p: ViewPrefs, tier: Tier) => p.panelOpen[tier] ?? tier !== 'compact';
export const panelWidthOf = (p: ViewPrefs, tier: Tier) => p.panelWidth[tier] ?? (tier === 'wide' ? PANEL.wideWidth : PANEL.width);

type Json = Record<string, unknown>;
const isObject = (v: unknown): v is Json => typeof v === 'object' && v !== null && !Array.isArray(v);
const oneOf = <T>(list: readonly T[], v: unknown, fallback: T): T => (list.includes(v as T) ? (v as T) : fallback);
const clamp = (v: unknown, min: number, max: number, fallback: number) =>
  typeof v === 'number' && Number.isFinite(v) ? Math.round(Math.min(max, Math.max(min, v))) : fallback;

function tierMap<T>(v: unknown, read: (x: unknown) => T | undefined): Partial<Record<Tier, T>> {
  const out: Partial<Record<Tier, T>> = {};
  if (!isObject(v)) return out;
  for (const tier of TIERS) {
    const value = read(v[tier]);
    if (value !== undefined) out[tier] = value;
  }
  return out;
}

const bool = (x: unknown) => (typeof x === 'boolean' ? x : undefined);

function parseColumns(v: unknown): ColumnPrefs {
  if (!isObject(v)) return DEFAULT_COLUMN_PREFS;
  const order = Array.isArray(v.order) ? v.order.filter((id): id is ColumnId => COLUMN_IDS.includes(id as ColumnId)) : [];
  const visible: ColumnPrefs['visible'] = {};
  const widths: ColumnPrefs['widths'] = {};
  if (isObject(v.visible)) for (const id of COLUMN_IDS) if (typeof v.visible[id] === 'boolean' && !COLUMN[id].frozen) visible[id] = v.visible[id];
  if (isObject(v.widths)) for (const id of COLUMN_IDS) {
    const w = v.widths[id];
    if (typeof w === 'number' && Number.isFinite(w) && !COLUMN[id].fixed) widths[id] = clampWidth(id, w);
  }
  return { order, visible, widths };
}

function parseSort(v: unknown): SortKey[] {
  if (!Array.isArray(v)) return [...DEFAULT_SORT];
  const sortable = COLUMN_IDS.filter((id) => COLUMN[id].sortable) as SortColumn[];
  const keys = v
    .filter(isObject)
    .filter((s) => sortable.includes(s.col as SortColumn) && (s.dir === 'asc' || s.dir === 'desc'))
    .map((s) => ({ col: s.col as SortColumn, dir: s.dir as SortKey['dir'] }))
    .slice(0, MAX_SORT_LEVELS);
  return keys.length > 0 ? keys : [...DEFAULT_SORT];
}

export function parsePrefs(raw: string | null): ViewPrefs {
  let v: unknown;
  try {
    v = raw ? JSON.parse(raw) : null;
  } catch {
    v = null;
  }
  if (!isObject(v)) return DEFAULT_PREFS;
  return {
    density: oneOf(DENSITIES, v.density, DEFAULT_PREFS.density),
    scale: v.scale === null ? null : oneOf<Scale | null>(SCALES, v.scale, null),
    columns: parseColumns(v.columns),
    railOpen: tierMap(v.railOpen, bool),
    railWidth: clamp(v.railWidth, RAIL.min, RAIL.max, RAIL.width),
    panelOpen: tierMap(v.panelOpen, bool),
    panelWidth: tierMap(v.panelWidth, (x) => (typeof x === 'number' && Number.isFinite(x) ? clamp(x, PANEL.min, PANEL.max, PANEL.width) : undefined)),
    panelTab: oneOf(PANEL_TABS, v.panelTab, DEFAULT_PREFS.panelTab),
    panelSplit: typeof v.panelSplit === 'boolean' ? v.panelSplit : DEFAULT_PREFS.panelSplit,
    panelTab2: oneOf(PANEL_TABS, v.panelTab2, DEFAULT_PREFS.panelTab2),
    sort: parseSort(v.sort),
    groupBy: oneOf(GROUP_BYS, v.groupBy, DEFAULT_PREFS.groupBy),
    periodPreset: isPresetId(v.periodPreset) ? v.periodPreset : null,
  };
}

export function loadPrefs(): ViewPrefs {
  return parsePrefs(storageGet('local', STORAGE_KEYS.expertView));
}

export function savePrefs(prefs: ViewPrefs): void {
  storageSet('local', STORAGE_KEYS.expertView, JSON.stringify(prefs));
}
