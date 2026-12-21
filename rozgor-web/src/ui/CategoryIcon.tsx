import { createElement } from 'react';
import { categoryIcon, categoryToneClass, ICON_PALETTE_CLASS } from './categoryIcons';

/** Renders the lucide icon for an API IconKey (fallback `tag`). Decorative: labels come from text. */
export function CategoryIcon({ icon, size = 20, className }: { icon: string | null | undefined; size?: number; className?: string }) {
  return createElement(categoryIcon(icon), { size, className, 'aria-hidden': true });
}

/** Round tinted badge around a category icon, used in lists and the category grid. */
export function IconBadge({
  icon,
  size = 40,
  tone = 'accent',
}: {
  icon: string | null | undefined;
  size?: number;
  tone?: 'accent' | 'muted' | 'auto';
}) {
  const toneClass =
    tone === 'accent'
      ? ICON_PALETTE_CLASS.accent
      : tone === 'muted'
        ? ICON_PALETTE_CLASS.muted
        : categoryToneClass(icon);
  return (
    <span
      className={`inline-flex shrink-0 items-center justify-center rounded-full ${toneClass}`}
      style={{ width: size, height: size }}
    >
      <CategoryIcon icon={icon} size={Math.round(size * 0.5)} />
    </span>
  );
}
