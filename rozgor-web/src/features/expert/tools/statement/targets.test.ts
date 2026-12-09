import { describe, expect, it } from 'vitest';
import { makeAccount } from '../../../../test/fixtures';
import type { ChoiceItem } from '../../ui/choices';
import { categoryTarget as cat, choiceOf, isTransferPartner, sameTarget, targetChoices, transferPartners, transferTarget as move } from './targets';

const card = makeAccount({ id: 2, name: 'Karta', type: 'card', sortOrder: 2 });
const accounts = [
  makeAccount({ id: 9, name: 'Naqd · Jasur', ownerMemberId: 2, sortOrder: 5 }),
  card,
  makeAccount({ id: 1, name: 'Naqd', sortOrder: 1 }),
  makeAccount({ id: 3, name: 'Dollar', currency: 'USD', sortOrder: 0 }),
  makeAccount({ id: 4, name: 'Eski karta', archived: true, sortOrder: 0 }),
  makeAccount({ id: 7, name: 'Humo', type: 'card', sortOrder: 1 }),
];

describe('which accounts a row may be a transfer with', () => {
  it('active, not the statement’s own, in its currency; in the workbench’s order', () => {
    expect(transferPartners(accounts, card).map((a) => a.id)).toEqual([1, 7, 9]);
    expect(isTransferPartner(accounts.find((a) => a.id === 3), card)).toBe(false);
    expect(isTransferPartner(accounts.find((a) => a.id === 4), card)).toBe(false);
    expect(isTransferPartner(card, card)).toBe(false);
    expect(isTransferPartner(undefined, card)).toBe(false);
    // From the dollar account's side only the other dollar accounts would do: here none.
    expect(transferPartners(accounts, accounts.find((a) => a.id === 3)!)).toEqual([]);
  });
});

describe('the picker’s choices', () => {
  const categories: ChoiceItem[] = [
    { value: 10, label: 'Oziq-ovqat' },
    { value: 11, label: 'Non', depth: 1, hint: 'Oziq-ovqat' },
    { value: 1, label: 'Kommunal' },
  ];
  const groups = { transfer: 'Hisoblar orasida', category: 'Xarajat toifasi' };

  it('transfers first, then categories: each item’s value is its place, the target stands beside it', () => {
    const choices = targetChoices(
      [
        { accountId: 1, label: 'Oʻtkazma → Naqd' },
        { accountId: 7, label: 'Oʻtkazma → Humo' },
      ],
      categories,
      groups,
    );
    expect(choices.items).toEqual([
      { value: 0, label: 'Oʻtkazma → Naqd', group: 'Hisoblar orasida' },
      { value: 1, label: 'Oʻtkazma → Humo', group: 'Hisoblar orasida' },
      { value: 2, label: 'Oziq-ovqat', group: 'Xarajat toifasi' },
      { value: 3, label: 'Non', depth: 1, hint: 'Oziq-ovqat', group: 'Xarajat toifasi' },
      { value: 4, label: 'Kommunal', group: 'Xarajat toifasi' },
    ]);
    expect(choices.targets).toEqual([move(1), move(7), cat(10), cat(11), cat(1)]);
    // Account 1 and category 1 share an id, not a place.
    expect(choiceOf(choices, move(1))).toBe(0);
    expect(choiceOf(choices, cat(1))).toBe(4);
    expect(choiceOf(choices, cat(11))).toBe(3);
    expect(choiceOf(choices, move(3))).toBeNull();
    expect(choiceOf(choices, null)).toBeNull();
  });

  it('without a transfer to offer: the plain category list, no headings', () => {
    const choices = targetChoices([], categories, groups);
    expect(choices.items).toEqual([
      { value: 0, label: 'Oziq-ovqat' },
      { value: 1, label: 'Non', depth: 1, hint: 'Oziq-ovqat' },
      { value: 2, label: 'Kommunal' },
    ]);
    expect(choices.targets).toEqual([cat(10), cat(11), cat(1)]);
  });

  it('compares targets by kind and id', () => {
    expect(sameTarget(move(1), move(1))).toBe(true);
    expect(sameTarget(move(1), cat(1))).toBe(false);
    expect(sameTarget(cat(1), move(1))).toBe(false);
    expect(sameTarget(cat(2), cat(2))).toBe(true);
    expect(sameTarget(null, undefined)).toBe(true);
    expect(sameTarget(cat(2), null)).toBe(false);
  });
});
