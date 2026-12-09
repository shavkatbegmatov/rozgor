import { describe, expect, it, vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Combobox, type ChoiceItem } from './Combobox';
import { choiceRuns, resolveTyped } from './choices';

/**
 * Typed text never turns into a guessed value: it commits only when it names exactly one option
 * (or the user moved to one with the arrows). The case behind this rule: text typed after a stale
 * pick ("Humo kartaUzcard") matched nothing, the field kept showing it while still holding the old
 * account, and a bulk Apply used that account.
 */
const ITEMS: ChoiceItem[] = [
  { value: 1, label: 'Humo karta' },
  { value: 2, label: 'Uzcard' },
  { value: 3, label: 'Uzcard biznes' },
  { value: 4, label: 'Naqd pul' },
];

function setup(props: { value?: number | null; variant?: 'field' | 'cell'; seed?: string } = {}) {
  const user = userEvent.setup();
  const onPick = vi.fn();
  const onCancel = vi.fn();
  const onTab = vi.fn();
  render(
    <>
      <Combobox
        label="Hisob"
        items={ITEMS}
        value={props.value ?? null}
        variant={props.variant}
        seed={props.seed}
        onPick={onPick}
        onCancel={onCancel}
        onTab={onTab}
        noMatches="Mos keladigani yoʻq"
        pickOne="Bittasini tanlang"
      />
      <button type="button">keyingi</button>
    </>,
  );
  return { user, onPick, onCancel, onTab, input: screen.getByRole<HTMLInputElement>('combobox', { name: 'Hisob' }) };
}

describe('resolveTyped', () => {
  it('the only match, or the only exact label among several; otherwise nothing', () => {
    expect(resolveTyped(ITEMS, 'naq')?.value).toBe(4);
    expect(resolveTyped(ITEMS, '  UZCARD ')?.value).toBe(2);
    expect(resolveTyped(ITEMS, 'uzc')).toBeNull();
    expect(resolveTyped(ITEMS, 'Humo kartaUzcard')).toBeNull();
    expect(resolveTyped(ITEMS, '')).toBeNull();
  });
});

describe('Combobox: typed text', () => {
  it('text after a stale value that matches nothing: Enter picks nothing, leaving shows the value as it was', async () => {
    const { user, input, onPick } = setup({ value: 1 });
    await user.click(input);
    await user.type(input, 'Uzcard', { initialSelectionStart: input.value.length, initialSelectionEnd: input.value.length });
    expect(input).toHaveValue('Humo kartaUzcard');
    await user.keyboard('{Enter}');
    expect(onPick).not.toHaveBeenCalled();
    expect(screen.getByText('Mos keladigani yoʻq')).toBeInTheDocument();

    await user.tab();
    expect(onPick).not.toHaveBeenCalled();
    expect(input).toHaveValue('Humo karta');
  });

  it('several matches: Enter shows the hint and picks nothing; arrows then Enter pick the highlighted one', async () => {
    const { user, input, onPick } = setup();
    await user.click(input);
    await user.type(input, 'uzc{Enter}');
    expect(onPick).not.toHaveBeenCalled();
    expect(screen.getByRole('status')).toHaveTextContent('Bittasini tanlang');
    expect(input).toHaveAttribute('aria-describedby', expect.stringContaining('hint'));

    await user.keyboard('{ArrowDown}{Enter}');
    expect(onPick).toHaveBeenCalledExactlyOnceWith(3, undefined);
  });

  it('leaving with several matches drops the text', async () => {
    const { user, input, onPick } = setup({ value: 4 });
    await user.clear(input);
    await user.type(input, 'uzc');
    await user.tab();
    expect(onPick).not.toHaveBeenCalled();
    expect(input).toHaveValue('Naqd pul');
  });

  it('one exact label among several matches commits on Enter', async () => {
    const { user, input, onPick } = setup();
    await user.click(input);
    await user.type(input, 'uzcard{Enter}');
    expect(onPick).toHaveBeenCalledExactlyOnceWith(2, undefined);
  });

  it('a single match commits when focus leaves (marked as picked on the way out)', async () => {
    const { user, input, onPick } = setup({ value: 1 });
    await user.clear(input);
    await user.type(input, 'naq');
    await user.tab();
    expect(onPick).toHaveBeenCalledExactlyOnceWith(4, 'blur');
  });

  it('Escape drops the text', async () => {
    const { user, input, onPick } = setup({ value: 2 });
    await user.clear(input);
    await user.type(input, 'naq{Escape}');
    expect(onPick).not.toHaveBeenCalled();
    expect(input).toHaveValue('Uzcard');
  });
});

describe('Combobox: cell editor', () => {
  it('Enter on an untouched list keeps the value: the highlighted first option is not taken', async () => {
    const { user, onPick, onCancel } = setup({ variant: 'cell' });
    await user.keyboard('{Enter}');
    expect(onPick).not.toHaveBeenCalled();
    expect(onCancel).toHaveBeenCalledOnce();
  });

  it('Tab with text that names several options stays in the editor with the hint', async () => {
    const { user, onPick, onTab, onCancel } = setup({ variant: 'cell', seed: 'u' });
    await user.keyboard('zc{Tab}');
    expect(onPick).not.toHaveBeenCalled();
    expect(onTab).not.toHaveBeenCalled();
    expect(onCancel).not.toHaveBeenCalled();
    expect(screen.getByRole('status')).toHaveTextContent('Bittasini tanlang');
  });

  it('Tab with text that names one option picks it and moves on', async () => {
    const { user, onPick, onTab } = setup({ variant: 'cell', seed: 'n' });
    await user.keyboard('aq{Tab}');
    expect(onPick).toHaveBeenCalledExactlyOnceWith(4, undefined);
    expect(onTab).toHaveBeenCalledExactlyOnceWith(1);
  });

  it('leaving with text that matches nothing closes without a change', async () => {
    const { user, onPick, onCancel } = setup({ variant: 'cell', value: 1, seed: 'x' });
    await user.keyboard('yz');
    await user.click(screen.getByRole('button', { name: 'keyingi' }));
    expect(onPick).not.toHaveBeenCalled();
    expect(onCancel).toHaveBeenCalledOnce();
  });
});

describe('Combobox: groups', () => {
  const GROUPED: ChoiceItem[] = [
    { value: 0, label: 'Oʻtkazma → Naqd', group: 'Hisoblar orasida' },
    { value: 1, label: 'Oʻtkazma → Uzcard', group: 'Hisoblar orasida' },
    { value: 2, label: 'Oziq-ovqat', group: 'Xarajat toifasi' },
    { value: 3, label: 'Non', depth: 1, hint: 'Oziq-ovqat', group: 'Xarajat toifasi' },
  ];

  function grouped() {
    const user = userEvent.setup();
    const onPick = vi.fn();
    render(<Combobox label="Nima" items={GROUPED} value={null} onPick={onPick} noMatches="Mos keladigani yoʻq" pickOne="Bittasini tanlang" />);
    return { user, onPick, input: screen.getByRole<HTMLInputElement>('combobox', { name: 'Nima' }) };
  }

  it('cuts the list into runs of one group; a group met again is a new run', () => {
    const runs = choiceRuns([...GROUPED, { value: 4, label: 'Oʻtkazma → Humo', group: 'Hisoblar orasida' }, { value: 5, label: 'Boshqa' }]);
    expect(runs.map((r) => [r.group, r.start, r.items.map((i) => i.value)])).toEqual([
      ['Hisoblar orasida', 0, [0, 1]],
      ['Xarajat toifasi', 2, [2, 3]],
      ['Hisoblar orasida', 4, [4]],
      [undefined, 5, [5]],
    ]);
  });

  it('lists the items under their headings; the keys move over items only', async () => {
    const { user, onPick, input } = grouped();
    await user.click(input);
    const transfers = screen.getByRole('group', { name: 'Hisoblar orasida' });
    expect(within(transfers).getAllByRole('option').map((o) => o.textContent)).toEqual(['Oʻtkazma → Naqd', 'Oʻtkazma → Uzcard']);
    expect(within(screen.getByRole('group', { name: 'Xarajat toifasi' })).getAllByRole('option')).toHaveLength(2);
    // A heading is not an option.
    expect(screen.getAllByRole('option')).toHaveLength(4);

    // From the first item, two steps down: past the heading, onto the first category.
    await user.keyboard('{ArrowDown}{ArrowDown}');
    expect(input).toHaveAttribute('aria-activedescendant', screen.getByRole('option', { name: 'Oziq-ovqat' }).id);
    await user.keyboard('{Enter}');
    expect(onPick).toHaveBeenCalledExactlyOnceWith(2, undefined);
  });

  it('typed text filters across the groups and the headings go; the rules for typed text hold', async () => {
    const { user, onPick, input } = grouped();
    await user.click(input);
    await user.type(input, 'tkazma');
    expect(screen.queryByRole('group')).toBeNull();
    expect(screen.getAllByRole('option').map((o) => o.textContent)).toEqual(['Oʻtkazma → Naqd', 'Oʻtkazma → Uzcard']);
    // Two match: nothing is guessed.
    await user.keyboard('{Enter}');
    expect(onPick).not.toHaveBeenCalled();
    expect(screen.getByRole('status')).toHaveTextContent('Bittasini tanlang');

    await user.clear(input);
    await user.type(input, 'naq{Enter}');
    expect(onPick).toHaveBeenCalledExactlyOnceWith(0, undefined);
  });
});
