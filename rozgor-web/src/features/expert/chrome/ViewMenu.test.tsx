import '../../../i18n/more';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { uz } from '../../../i18n/uz';
import { STORAGE_KEYS } from '../../../lib/storage';
import { ShellContext, browserShell, type Shell } from '../../../shell/ShellContext';
import { setThemePref } from '../../../theme/theme';
import { ThemeSection } from '../../settings/ThemeSection';
import { translateExpert, type ExpertKey } from '../i18n';
import { uzExpert } from '../strings';
import { ViewMenu } from './ViewMenu';

/**
 * Expert mode's "Koʻrinish" menu offers the app's colour theme too: the same choice as Settings
 * (src/theme), not a view preference of the workbench. Both are shown side by side here.
 */
const t = (key: ExpertKey, params?: Record<string, string | number>) => translateExpert('uz', key, params);
const root = document.documentElement;

function renderBoth(shell: Shell = browserShell) {
  const user = userEvent.setup();
  render(
    <ShellContext.Provider value={shell}>
      <ViewMenu t={t} density="medium" onDensity={() => {}} scale={null} onScale={() => {}} viewport={1920} groupBy="none" onGroupBy={() => {}} />
      <ThemeSection />
    </ShellContext.Provider>,
  );
  return user;
}

/** Opens the menu; its theme control is a segmented radio group. */
async function menuTheme(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('button', { name: uzExpert['expert.view.label'] }));
  const menu = screen.getByRole('dialog', { name: uzExpert['expert.view.label'] });
  return { menu, group: within(menu).queryByRole('radiogroup', { name: uz['settings.theme'] }) };
}
const settingsGroup = () => screen.getAllByRole('radiogroup', { name: uz['settings.theme'] }).find((g) => !g.closest('[role="dialog"]'))!;

beforeEach(() => {
  localStorage.clear();
});
afterEach(() => {
  setThemePref('system');
  localStorage.clear();
});

describe('expert mode: the theme in the view menu', () => {
  it('a choice there applies to the app and Settings shows it; one made in Settings shows there', async () => {
    const user = renderBoth();
    const { group } = await menuTheme(user);
    expect(within(group!).getAllByRole('radio').map((r) => r.textContent)).toEqual([
      uz['settings.theme.system'],
      uz['settings.theme.light'],
      uz['settings.theme.dark'],
    ]);
    expect(within(group!).getByRole('radio', { name: uz['settings.theme.system'] })).toBeChecked();

    await user.click(within(group!).getByRole('radio', { name: uz['settings.theme.dark'] }));
    expect(root).toHaveAttribute('data-theme', 'dark');
    expect(localStorage.getItem(STORAGE_KEYS.theme)).toBe('dark');
    expect(within(group!).getByRole('radio', { name: uz['settings.theme.dark'] })).toBeChecked();
    expect(within(settingsGroup()).getByRole('radio', { name: uz['settings.theme.dark'] })).toBeChecked();

    await user.click(within(settingsGroup()).getByRole('radio', { name: uz['settings.theme.light'] }));
    expect(root).toHaveAttribute('data-theme', 'light');
    const reopened = await menuTheme(user);
    expect(within(reopened.group!).getByRole('radio', { name: uz['settings.theme.light'] })).toBeChecked();
  });

  it('the workbench’s own view preferences stay where they were', async () => {
    const user = renderBoth();
    const { menu, group } = await menuTheme(user);
    await user.click(within(group!).getByRole('radio', { name: uz['settings.theme.dark'] }));
    expect(localStorage.getItem(STORAGE_KEYS.expertView)).toBeNull();
    expect(within(menu).getByRole('radio', { name: uzExpert['expert.density.medium'] })).toBeChecked();
  });

  it('not in the Telegram Mini App, which follows Telegram’s theme', async () => {
    const user = renderBoth({ kind: 'telegram', webApp: null, haptic: () => {} });
    const { menu, group } = await menuTheme(user);
    expect(group).toBeNull();
    expect(within(menu).getByRole('radiogroup', { name: uzExpert['expert.density'] })).toBeInTheDocument();
  });
});
