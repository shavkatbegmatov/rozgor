import {
  Baby,
  Banknote,
  BookOpen,
  Briefcase,
  Bus,
  Car,
  Coins,
  CreditCard,
  Dumbbell,
  Ellipsis,
  Fuel,
  Gamepad2,
  Gift,
  GraduationCap,
  HandCoins,
  HandHeart,
  HeartPulse,
  House,
  Landmark,
  Lock,
  PartyPopper,
  PawPrint,
  Plane,
  Shirt,
  ShoppingBasket,
  Smartphone,
  Sparkles,
  Tag,
  UtensilsCrossed,
  Wallet,
  Wifi,
  Wrench,
  Zap,
  type LucideIcon,
} from 'lucide-react';

/**
 * The contract's IconKey set (docs/openapi.yaml, IconKey) mapped to lucide icons with explicit
 * imports, so only these icons end up in the bundle. The same list feeds the icon picker.
 */
export const CATEGORY_ICONS = {
  basket: ShoppingBasket,
  restaurant: UtensilsCrossed,
  bus: Bus,
  car: Car,
  fuel: Fuel,
  bolt: Zap,
  wifi: Wifi,
  phone: Smartphone,
  home: House,
  tools: Wrench,
  shirt: Shirt,
  beauty: Sparkles,
  health: HeartPulse,
  sport: Dumbbell,
  baby: Baby,
  education: GraduationCap,
  book: BookOpen,
  party: PartyPopper,
  gift: Gift,
  charity: HandHeart,
  fun: Gamepad2,
  plane: Plane,
  paw: PawPrint,
  credit: CreditCard,
  bank: Landmark,
  salary: Banknote,
  business: Briefcase,
  pension: HandCoins,
  coins: Coins,
  wallet: Wallet,
  tag: Tag,
  more: Ellipsis,
  // The system category "Sirli xarajat" only; not offered in the icon picker.
  lock: Lock,
} satisfies Record<string, LucideIcon>;

export type KnownIconKey = keyof typeof CATEGORY_ICONS;

/** The icon picker's keys (every known key but `lock`, which marks secret expenses). */
export const ICON_KEYS = (Object.keys(CATEGORY_ICONS) as KnownIconKey[]).filter((k) => k !== 'lock');

export function isKnownIcon(key: string): key is KnownIconKey {
  return Object.prototype.hasOwnProperty.call(CATEGORY_ICONS, key);
}

/** Unknown keys (a newer server, a typo) fall back to `tag`, as the contract says. */
export function categoryIcon(key: string | null | undefined): LucideIcon {
  return key && isKnownIcon(key) ? CATEGORY_ICONS[key] : CATEGORY_ICONS.tag;
}

export type IconPaletteKey = 'amber' | 'blue' | 'terra' | 'rose' | 'plum' | 'accent' | 'muted';

const ICON_PALETTE: Record<KnownIconKey, IconPaletteKey> = {
  basket: 'amber',
  restaurant: 'amber',
  bus: 'blue',
  car: 'blue',
  fuel: 'blue',
  plane: 'blue',
  bolt: 'terra',
  wifi: 'terra',
  phone: 'terra',
  home: 'terra',
  tools: 'terra',
  health: 'rose',
  baby: 'rose',
  sport: 'rose',
  beauty: 'rose',
  paw: 'rose',
  education: 'plum',
  book: 'plum',
  party: 'plum',
  gift: 'plum',
  charity: 'plum',
  fun: 'plum',
  shirt: 'plum',
  credit: 'blue',
  bank: 'blue',
  salary: 'accent',
  business: 'accent',
  pension: 'accent',
  coins: 'accent',
  wallet: 'accent',
  tag: 'muted',
  more: 'muted',
  lock: 'muted',
};

export const ICON_PALETTE_CLASS: Record<IconPaletteKey, string> = {
  amber: 'bg-[var(--cat-amber-bg)] text-[var(--cat-amber-fg)]',
  blue: 'bg-[var(--cat-blue-bg)] text-[var(--cat-blue-fg)]',
  terra: 'bg-[var(--cat-terra-bg)] text-[var(--cat-terra-fg)]',
  rose: 'bg-[var(--cat-rose-bg)] text-[var(--cat-rose-fg)]',
  plum: 'bg-[var(--cat-plum-bg)] text-[var(--cat-plum-fg)]',
  accent: 'bg-accent-soft text-accent',
  muted: 'bg-surface-muted text-ink-muted',
};

const ICON_PALETTE_STROKE: Record<IconPaletteKey, string> = {
  amber: 'var(--cat-amber-fg)',
  blue: 'var(--cat-blue-fg)',
  terra: 'var(--cat-terra-fg)',
  rose: 'var(--cat-rose-fg)',
  plum: 'var(--cat-plum-fg)',
  accent: 'var(--accent)',
  muted: 'var(--ink-muted)',
};

export function categoryToneClass(key: string | null | undefined): string {
  const palette: IconPaletteKey = key && isKnownIcon(key) ? ICON_PALETTE[key] : 'muted';
  return ICON_PALETTE_CLASS[palette];
}

export function categoryStrokeColor(key: string | null | undefined): string {
  const palette: IconPaletteKey = key && isKnownIcon(key) ? ICON_PALETTE[key] : 'muted';
  return ICON_PALETTE_STROKE[palette];
}
