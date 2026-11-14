import { describe, expect, it } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { uz } from '../../i18n/uz';
import type { MockOptions } from '../../api/mock';
import { recordingMock, renderWithApp } from '../../test/render';
import type { Shell } from '../../shell/ShellContext';
import type { TelegramWebApp } from '../../shell/telegram-types';

const fill = (template: string, params: Record<string, string>) =>
  template.replace(/\{(\w+)\}/g, (_, k: string) => params[k] ?? `{${k}}`);

async function openHousehold(options: MockOptions = {}, shell?: Shell) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  renderWithApp(<App />, mock.fetch, shell, '/settings');
  await user.click(await screen.findByRole('link', { name: /Karimovlar oilasi/ }));
  await screen.findByText('Jasur');
  return { user, mock };
}

describe('household management', () => {
  it('invite flow: create → link shown once → copy → share link → listed → revoke', async () => {
    const { user, mock } = await openHousehold();
    await user.click(await screen.findByRole('button', { name: uz['invite.create'] }));
    const sheet = await screen.findByRole('dialog', { name: uz['invite.create'] });
    await user.click(within(sheet).getByRole('radio', { name: uz['role.proxy'] }));
    await user.click(within(sheet).getByRole('button', { name: uz['invite.createSubmit'] }));

    const ready = await screen.findByRole('dialog', { name: uz['invite.readyTitle'] });
    const post = mock.find('POST', /\/invites$/)[0]!;
    expect(post.body).toEqual({ role: 'proxy', expiresInHours: 72, maxUses: 1 });
    const link = (post.response as { link: string }).link;
    expect(within(ready).getByTestId('invite-link')).toHaveTextContent(link);

    await user.click(within(ready).getByRole('button', { name: uz['invite.copy'] }));
    expect(await within(ready).findByText(uz['invite.copied'])).toBeInTheDocument();
    expect(await navigator.clipboard.readText()).toBe(link);

    const share = within(ready).getByRole('link', { name: uz['invite.share'] });
    const href = new URL(share.getAttribute('href')!);
    expect(href.origin + href.pathname).toBe('https://t.me/share/url');
    expect(href.searchParams.get('url')).toBe(link);

    await user.click(within(ready).getByRole('button', { name: uz['common.close'] }));
    // The seeded viewer invite and the new proxy invite are listed; the link itself is not.
    await waitFor(() => expect(screen.getAllByRole('button', { name: uz['invite.revoke'] })).toHaveLength(2));
    expect(screen.queryByText(link)).not.toBeInTheDocument();

    await user.click(screen.getAllByRole('button', { name: uz['invite.revoke'] })[0]!);
    const confirm = await screen.findByRole('alertdialog', { name: uz['invite.revokeConfirmTitle'] });
    await user.click(within(confirm).getByRole('button', { name: uz['invite.revoke'] }));
    await waitFor(() => expect(mock.find('DELETE', /\/invites\/\d+$/)).toHaveLength(1));
    await waitFor(() => expect(screen.getAllByRole('button', { name: uz['invite.revoke'] })).toHaveLength(1));
  });

  it('inside Telegram the invite is shared through the SDK link opener', async () => {
    const opened: string[] = [];
    const webApp = {
      openTelegramLink: (url: string) => opened.push(url),
      isVersionAtLeast: () => true,
      BackButton: { show() {}, hide() {}, onClick() {}, offClick() {} },
    } as unknown as TelegramWebApp;
    const { user } = await openHousehold({}, { kind: 'telegram', webApp, haptic: () => {} });
    await user.click(await screen.findByRole('button', { name: uz['invite.create'] }));
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: uz['invite.createSubmit'] }));
    const ready = await screen.findByRole('dialog', { name: uz['invite.readyTitle'] });
    await user.click(within(ready).getByRole('button', { name: uz['invite.share'] }));
    expect(opened).toHaveLength(1);
    expect(opened[0]).toMatch(/^https:\/\/t\.me\/share\/url\?url=https%3A%2F%2Ft\.me%2F/);
  });

  it('adds a virtual member, then can invite someone to take their place', async () => {
    const { user, mock } = await openHousehold();
    await user.click(screen.getByRole('button', { name: uz['member.addVirtual'] }));
    const sheet = await screen.findByRole('dialog', { name: uz['member.addVirtual'] });
    await user.type(within(sheet).getByLabelText(uz['member.name']), 'Buvijon');
    await user.click(within(sheet).getByRole('button', { name: uz['member.add'] }));
    expect(await screen.findByText('Buvijon')).toBeInTheDocument();
    expect(mock.find('POST', /\/members$/)[0]!.body).toEqual({ displayName: 'Buvijon', role: 'adult' });

    await user.click(screen.getByRole('button', { name: uz['invite.create'] }));
    const invite = await screen.findByRole('dialog', { name: uz['invite.create'] });
    const select = within(invite).getByLabelText(uz['invite.forMember']);
    await user.selectOptions(select, within(invite).getByRole('option', { name: 'Buvijon' }));
    expect(within(invite).queryByLabelText(uz['invite.maxUses'])).not.toBeInTheDocument();
    await user.click(within(invite).getByRole('button', { name: uz['invite.createSubmit'] }));
    await screen.findByRole('dialog', { name: uz['invite.readyTitle'] });
    const member = mock.find('POST', /\/members$/)[0]!.response as { id: number };
    expect(mock.find('POST', /\/invites$/)[0]!.body).toEqual({ role: 'adult', expiresInHours: 72, memberId: member.id });
  });

  it('changes a member role and surfaces 409 last_owner clearly', async () => {
    const { user, mock } = await openHousehold();
    await user.click(screen.getByRole('button', { name: fill(uz['member.manage'], { name: 'Jasur' }) }));
    let sheet = await screen.findByRole('dialog', { name: 'Jasur' });
    await user.click(within(sheet).getByRole('radio', { name: uz['role.viewer'] }));
    await user.click(within(sheet).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/members\/\d+$/)[0]?.status).toBe(200));
    expect(mock.find('PATCH', /\/members\/\d+$/)[0]!.body).toEqual({ role: 'viewer' });

    // The only owner tries to step down.
    await user.click(screen.getByRole('button', { name: fill(uz['member.manage'], { name: 'Dilnoza' }) }));
    sheet = await screen.findByRole('dialog', { name: 'Dilnoza' });
    await user.click(within(sheet).getByRole('radio', { name: uz['role.adult'] }));
    await user.click(within(sheet).getByRole('button', { name: uz['common.save'] }));
    expect(await within(sheet).findByText(uz['error.last_owner'])).toBeInTheDocument();
  });

  it('the last owner cannot leave: the message explains why', async () => {
    const { user } = await openHousehold();
    await user.click(screen.getByRole('button', { name: uz['household.leave'] }));
    const dialog = await screen.findByRole('alertdialog');
    await user.click(within(dialog).getByRole('button', { name: uz['household.leave'] }));
    expect(await within(dialog).findByText(uz['error.last_owner'])).toBeInTheDocument();
  });

  it('a non-owner can leave and is taken home', async () => {
    const { user, mock } = await openHousehold({ role: 'adult' });
    expect(screen.queryByRole('button', { name: uz['invite.create'] })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: uz['household.leave'] }));
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: uz['household.leave'] }));
    await waitFor(() => expect(mock.find('DELETE', /\/members\/\d+$/)[0]?.status).toBe(204));
    // No household left → onboarding.
    expect(await screen.findByText(uz['onboarding.title'])).toBeInTheDocument();
  });

  it('renames the household (owner)', async () => {
    const { user, mock } = await openHousehold();
    await user.click(screen.getByRole('button', { name: uz['household.edit'] }));
    const sheet = await screen.findByRole('dialog', { name: uz['household.edit'] });
    const name = within(sheet).getByLabelText(uz['household.form.name']);
    await user.clear(name);
    await user.type(name, 'Karimovlar');
    await user.click(within(sheet).getByRole('button', { name: uz['common.save'] }));
    expect(await screen.findByRole('heading', { name: 'Karimovlar' })).toBeInTheDocument();
    expect(mock.find('PATCH', /\/households\/\d+$/)[0]!.body).toEqual({ name: 'Karimovlar' });
  });
});
