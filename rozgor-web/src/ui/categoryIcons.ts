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
