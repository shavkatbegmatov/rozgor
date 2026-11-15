import type { Category, CategoryKind } from '../../api/types';

/**
 * Default category when something recorded elsewhere (a shared pot, a gift) is also written into a
 * household's own ledger: a celebration or a gift by system key, else the first of that kind.
 */
const PREFERRED: Record<CategoryKind, readonly string[]> = {
  expense: ['celebrations', 'gifts', 'other'],
  income: ['gift_income', 'other_income'],
};

export function pickCategory(categories: readonly Category[], kind: CategoryKind, preferred: readonly string[] = PREFERRED[kind]): number | null {
  const active = categories.filter((c) => c.kind === kind && !c.archived);
  for (const key of preferred) {
    const hit = active.find((c) => c.systemKey === key);
    if (hit) return hit.id;
  }
  return active[0]?.id ?? null;
}
