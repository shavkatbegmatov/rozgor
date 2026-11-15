import {
  Building2,
  Droplet,
  Ellipsis,
  Flame,
  House,
  Landmark,
  Smartphone,
  Thermometer,
  Trash2,
  Trees,
  Tv,
  Waves,
  Wifi,
  Zap,
  type LucideIcon,
} from 'lucide-react';
import type { Category, PropertyKind, UtilityKind, UtilityUnit } from '../../api/types';
import type { UtilKey } from './i18n';

/**
 * Per-kind defaults for a new service (contract: UtilityKind): the unit (a meter for electricity,
 * gas, water and heating; none for the rest), a default name, an icon and which default expense
 * category it is paid from.
 */
export interface KindDefaults {
  unit: UtilityUnit;
  nameKey: UtilKey;
  icon: LucideIcon;
  /** systemKey of the default category, by preference (`telecom` on the server, `internet` in older data). */
  category: readonly string[];
  /** How many empty tariff rows a new service starts with (tiered prices are common for these). */
  tiers: number;
}

const UTILITIES = ['utilities'] as const;
const TELECOM = ['telecom', 'internet'] as const;

export const KINDS: Record<UtilityKind, KindDefaults> = {
  electricity: { unit: 'kwh', nameKey: 'util.kind.electricity', icon: Zap, category: UTILITIES, tiers: 2 },
  gas: { unit: 'm3', nameKey: 'util.kind.gas', icon: Flame, category: UTILITIES, tiers: 2 },
  cold_water: { unit: 'm3', nameKey: 'util.kind.cold_water', icon: Droplet, category: UTILITIES, tiers: 1 },
  hot_water: { unit: 'm3', nameKey: 'util.kind.hot_water', icon: Waves, category: UTILITIES, tiers: 1 },
  heating: { unit: 'gcal', nameKey: 'util.kind.heating', icon: Thermometer, category: UTILITIES, tiers: 1 },
  waste: { unit: 'none', nameKey: 'util.kind.waste', icon: Trash2, category: UTILITIES, tiers: 0 },
  internet: { unit: 'none', nameKey: 'util.kind.internet', icon: Wifi, category: TELECOM, tiers: 0 },
  phone: { unit: 'none', nameKey: 'util.kind.phone', icon: Smartphone, category: TELECOM, tiers: 0 },
  tv: { unit: 'none', nameKey: 'util.kind.tv', icon: Tv, category: TELECOM, tiers: 0 },
  maintenance: { unit: 'none', nameKey: 'util.kind.maintenance', icon: Building2, category: UTILITIES, tiers: 0 },
  tax: { unit: 'none', nameKey: 'util.kind.tax', icon: Landmark, category: UTILITIES, tiers: 0 },
  other: { unit: 'none', nameKey: 'util.kind.other', icon: Ellipsis, category: UTILITIES, tiers: 0 },
};

export const UTILITY_KINDS = Object.keys(KINDS) as UtilityKind[];
export const UNITS: readonly UtilityUnit[] = ['kwh', 'm3', 'gcal', 'none'];

export const PROPERTY_KINDS: readonly PropertyKind[] = ['apartment', 'house', 'dacha', 'other'];
export const PROPERTY_ICONS: Record<PropertyKind, LucideIcon> = { apartment: Building2, house: House, dacha: Trees, other: Ellipsis };

/** The active expense category a kind is paid from by default; null when the household has none. */
export function defaultCategoryId(kind: UtilityKind, categories: readonly Category[]): number | null {
  for (const key of KINDS[kind].category) {
    const found = categories.find((c) => c.systemKey === key && c.kind === 'expense' && !c.archived);
    if (found) return found.id;
  }
  return null;
}

export const kindIcon = (kind: UtilityKind): LucideIcon => KINDS[kind]?.icon ?? Ellipsis;
