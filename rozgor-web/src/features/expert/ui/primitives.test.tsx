import { describe, expect, it } from 'vitest';
import { useState } from 'react';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Choice } from './primitives';

/** The segmented choice is one radio group: one Tab stop, the arrows (and Home / End) move and choose. */
function Harness({ initial = 'b' }: { initial?: string }) {
  const [value, setValue] = useState(initial);
  return (
    <>
      <button type="button">before</button>
      <Choice
        label="Natijalar"
        value={value}
        options={[
          { value: 'a', label: 'Yangi' },
          { value: 'b', label: 'Mos' },
          { value: 'c', label: 'Faqat ilovada' },
        ]}
        onChange={setValue}
      />
      <button type="button">after</button>
    </>
  );
}

const radio = (name: string) => screen.getByRole('radio', { name });

describe('Choice', () => {
  it('is one Tab stop on the chosen option; the arrows move the choice with the focus, wrapping', async () => {
    const user = userEvent.setup();
    render(<Harness />);
    await user.click(screen.getByRole('button', { name: 'before' }));
    await user.tab();
    expect(radio('Mos')).toHaveFocus();
    await user.tab();
    expect(screen.getByRole('button', { name: 'after' })).toHaveFocus();

    await user.click(radio('Mos'));
    await user.keyboard('{ArrowRight}');
    expect(radio('Faqat ilovada')).toHaveFocus();
    expect(radio('Faqat ilovada')).toHaveAttribute('aria-checked', 'true');
    await user.keyboard('{ArrowDown}');
    expect(radio('Yangi')).toHaveFocus();
    expect(radio('Yangi')).toHaveAttribute('aria-checked', 'true');
    await user.keyboard('{ArrowLeft}');
    expect(radio('Faqat ilovada')).toHaveAttribute('aria-checked', 'true');
    await user.keyboard('{Home}');
    expect(radio('Yangi')).toHaveAttribute('aria-checked', 'true');
    await user.keyboard('{End}');
    expect(radio('Faqat ilovada')).toHaveFocus();
    expect(radio('Mos')).toHaveAttribute('aria-checked', 'false');
  });

  it('starts the Tab stop on the first option when nothing is chosen', async () => {
    const user = userEvent.setup();
    render(<Harness initial="" />);
    await user.click(screen.getByRole('button', { name: 'before' }));
    await user.tab();
    expect(radio('Yangi')).toHaveFocus();
  });
});
