import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import type { MockOptions } from '../../api/mock';
import type { UpcomingPayments } from '../../api/types';
import { uz } from '../../i18n/uz';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';

/**
 * Home's «Yaqin toʻlovlar» card over the seeded mock, with the clock fixed (Date only) to 15 November
 * 2026, 12:00 in Tashkent: this week's count and the overdue ones, the first three rows, «yana N ta» and
 * the way to the whole list; nothing at all when nothing is due or the list cannot be read.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const fill = (key: keyof typeof uz, params: Record<string, string | number> = {}) =>
  Object.entries(params).reduce<string>((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), uz[key]);

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

async function open(options: MockOptions = {}, wrap?: (inner: FetchLike) => FetchLike) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  renderWithApp(<App />, wrap ? wrap(mock.fetch) : mock.fetch, undefined, '/');
  return { user, mock };
}

const UPCOMING = /\/upcoming$/;
const card = async () => (await screen.findByRole('heading', { name: uz['home.upcoming'] })).closest('section')!;

describe('Home: Yaqin toʻlovlar', () => {
  it('this week: how many and how many overdue, the first three, «yana N ta», and the whole list', async () => {
    const { user, mock } = await open();
    const section = await card();
    expect(mock.find('GET', UPCOMING)[0]!.query.get('days')).toBe('7');
    expect(section).toHaveTextContent(`${fill('home.upcoming.week', { count: 7 })} · ${fill('home.upcoming.overdue', { count: 3 })}`);

    const links = within(section).getAllByRole('link');
    expect(links.map((l) => l.textContent)).toEqual([
      expect.stringMatching(/^Sherzod/),
      expect.stringMatching(/^Mobil aloqa/),
      expect.stringMatching(/^Internet/),
      `${uz['home.upcoming.all']}${fill('home.upcoming.more', { count: 7 })}`,
    ]);
    expect(links[0]).toHaveTextContent(`${fill('due.overdue', { days: 8 })}+300 $`);
    expect(links[0]!.getAttribute('href')).toMatch(/^\/debts\/\d+$/);
    expect(links[1]).toHaveAttribute('href', '/recurring');
    expect(links[2]).toHaveTextContent(uz['home.upcoming.unknown']);

    await user.click(links[3]!);
    expect(await screen.findByRole('heading', { level: 1, name: uz['home.upcoming'] })).toBeInTheDocument();
    await waitFor(() => expect(mock.find('GET', UPCOMING).at(-1)!.query.get('days')).toBe('30'));
  });

  const empty: UpcomingPayments = { today: '2026-11-15', through: '2026-11-21', days: 7, items: [], more: 0, currencies: [] };
  const answering = (status: number, body: unknown, answered: () => void) => (inner: FetchLike): FetchLike => async (request) => {
    if (!UPCOMING.test(new URL(request.url).pathname)) return inner(request);
    answered();
    return jsonResponse(status, body);
  };

  it('nothing due this week: a manager gets one line and the way to the longer list', async () => {
    const answered = vi.fn();
    await open({}, answering(200, empty, answered));
    const section = await card();
    expect(answered).toHaveBeenCalled();
    expect(section).toHaveTextContent(uz['home.upcoming.none']);
    const links = within(section).getAllByRole('link');
    expect(links).toHaveLength(1);
    expect(links[0]).toHaveAttribute('href', '/upcoming');
    expect(links[0]).toHaveTextContent(uz['home.upcoming.all']);
  });

  it.each([
    ['nothing is due this week (viewer)', 200, empty, 'viewer'],
    ['the list cannot be read', 500, { error: { code: 'internal', message: 'boom' } }, 'owner'],
  ] as const)('%s: no card at all', async (_, status, body, role) => {
    const answered = vi.fn();
    await open({ role }, answering(status, body, answered));
    await screen.findByRole('heading', { name: uz['home.debts'] });
    await waitFor(() => expect(answered).toHaveBeenCalled());
    expect(screen.queryByRole('heading', { name: uz['home.upcoming'] })).toBeNull();
  });
});
