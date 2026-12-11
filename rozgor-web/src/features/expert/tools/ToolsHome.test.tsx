import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { translateExpert, type ExpertT } from '../i18n';
import { ToolsHome, type StatementTool } from './ToolsHome';

/** "Bank koʻchirmasi" in the tools list: a kept statement is forgotten at once, or after a question when decisions were taken on it. */
const t: ExpertT = (key, params) => translateExpert('uz', key, params);
const ready = { reason: null };

function renderTools(kept: StatementTool['kept']) {
  const onForget = vi.fn();
  render(
    <ToolsHome
      t={t}
      locked={false}
      mod="Ctrl"
      onNewRow={() => undefined}
      onPaste={() => undefined}
      onDuplicates={() => undefined}
      onRecurring={() => undefined}
      split={ready}
      onSplit={() => undefined}
      merge={ready}
      onMerge={() => undefined}
      accounts={[]}
      initialAccount={null}
      onReconcile={() => undefined}
      statement={{ kept, onOpen: () => undefined, onForget }}
    />,
  );
  return onForget;
}

const forgetButton = () => screen.getByRole('button', { name: t('expert.tools.stmt.forget') });

describe('the kept statement in the tools list', () => {
  it('is forgotten at once when nothing was decided on it', async () => {
    const user = userEvent.setup();
    const onForget = renderTools({ file: 'kochirma.csv', rows: 3, account: 'Karta', touched: false });
    expect(screen.getByText(t('expert.tools.stmt.kept', { file: 'kochirma.csv', count: 3, account: 'Karta' }))).toBeInTheDocument();
    await user.click(forgetButton());
    expect(onForget).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('asks first when decisions were taken on it, and a cancel keeps it', async () => {
    const user = userEvent.setup();
    const onForget = renderTools({ file: 'kochirma.csv', rows: 3, account: 'Karta', touched: true });
    await user.click(forgetButton());
    expect(onForget).not.toHaveBeenCalled();
    expect(screen.getByRole('alert')).toHaveTextContent(t('expert.tools.stmt.forgetAsk'));

    await user.click(screen.getByRole('button', { name: t('common.cancel') }));
    expect(screen.queryByRole('alert')).toBeNull();
    expect(onForget).not.toHaveBeenCalled();

    await user.click(forgetButton());
    await user.click(forgetButton()); // the one in the question
    expect(onForget).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('offers to open a statement when none is kept', () => {
    renderTools(null);
    expect(screen.getByRole('button', { name: t('expert.tools.stmt.open') })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: t('expert.tools.stmt.forget') })).toBeNull();
  });
});
