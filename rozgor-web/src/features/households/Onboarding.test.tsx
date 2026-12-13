import { describe, expect, it, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { HouseholdDetail, User } from '../../api/types';
import { jsonResponse, renderWithApp } from '../../test/render';
import { uz } from '../../i18n/uz';
import { OnboardingScreen } from './OnboardingScreen';

const user: User = {
  id: 7,
  firstName: 'Dilnoza',
  lastName: null,
  username: null,
  photoUrl: null,
  locale: 'uz',
  timezone: 'Asia/Tashkent',
  defaultHouseholdId: null,
  eveningReminderHour: null,
};

const created: HouseholdDetail = {
  id: 42,
  name: 'Karimovlar',
  baseCurrency: 'UZS',
  timezone: 'Asia/Tashkent',
  myRole: 'owner',
  myMemberId: 1,
  memberCount: 1,
  createdAt: '2026-11-14T10:00:00Z',
  members: [],
};

describe('Onboarding', () => {
  it('validates the name before calling the API', async () => {
    const fetch = vi.fn(async () => jsonResponse(201, created));
    renderWithApp(<OnboardingScreen user={user} />, fetch);

    await userEvent.click(screen.getByRole('button', { name: uz['household.form.submit'] }));

    expect(await screen.findByText(uz['household.form.nameRequired'])).toBeInTheDocument();
    expect(fetch).not.toHaveBeenCalled();
  });

  it('submits POST /households with name and display name, then refreshes /me', async () => {
    const requests: { method: string; path: string; body: unknown }[] = [];
    const fetch = vi.fn(async (req: Request) => {
      const path = new URL(req.url).pathname;
      requests.push({ method: req.method, path, body: req.method === 'GET' ? null : await req.json() });
      return path === '/api/v1/households' ? jsonResponse(201, created) : jsonResponse(200, { user, households: [created] });
    });
    const { queryClient } = renderWithApp(<OnboardingScreen user={user} />, fetch);
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries');

    const name = screen.getByLabelText(uz['household.form.name']);
    const displayName = screen.getByLabelText(uz['household.form.displayName']);
    expect(displayName).toHaveValue('Dilnoza'); // prefilled from the Telegram name

    await userEvent.type(name, '  Karimovlar  ');
    await userEvent.clear(displayName);
    await userEvent.type(displayName, 'Dilnoza opa');
    await userEvent.click(screen.getByRole('button', { name: uz['household.form.submit'] }));

    await waitFor(() => expect(invalidate).toHaveBeenCalledWith({ queryKey: ['me'] }));
    expect(requests[0]).toEqual({
      method: 'POST',
      path: '/api/v1/households',
      body: { name: 'Karimovlar', displayName: 'Dilnoza opa' },
    });
    expect(window.localStorage.getItem('rozgor.householdId')).toBe('42');
  });

  it('shows the household limit error from the API', async () => {
    const fetch = vi.fn(async () => jsonResponse(409, { error: { code: 'household_limit', message: 'limit' } }));
    renderWithApp(<OnboardingScreen user={user} />, fetch);

    await userEvent.type(screen.getByLabelText(uz['household.form.name']), 'Yana bitta');
    await userEvent.click(screen.getByRole('button', { name: uz['household.form.submit'] }));

    expect(await screen.findByText(uz['error.household_limit'])).toBeInTheDocument();
  });
});
