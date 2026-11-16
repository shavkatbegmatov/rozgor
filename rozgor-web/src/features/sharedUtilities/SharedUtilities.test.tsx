import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { SharedUtility, SharedUtilityPaymentCreate } from '../../api/types';
import { uz } from '../../i18n/uz';
import { recordingMock, renderWithApp } from '../../test/render';
import { uzUtil } from '../utilities/strings';
import { buildPayBody, earliestPaidOn, periodLabel, previousPeriod } from './model';
import { uzShared } from './strings';

/**
 * Xonadonlararo kommunal over the seeded mock (api/mockSharedUtilities.ts), the clock fixed to
 * 15 November 2026, 12:00 in Tashkent. In "Katta oila": the parents' household ("Ota-onam", not
 * ours) shares «Gaz» (unpaid, about 185 000 soʻm) and «Elektr» (paid by «Akamlar», confirmed); our
 * «Internet» is shared and «Akamlar» paid it — waiting for our decision.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const U = { ...uz, ...uzUtil, ...uzShared };
type Key = keyof typeof U;
const fill = (key: Key, params: Record<string, string | number> = {}) =>
  Object.entries(params).reduce<string>((s, [k, v]) => s.replace(`{${k}}`, String(v)), U[key]);
const soum = (text: string) => `${text} soʻm`;

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

async function open(route: string, options: Parameters<typeof recordingMock>[0] = {}) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  renderWithApp(<App />, mock.fetch, undefined, route);
  return { user, mock };
}

const sectionOf = (title: string) => screen.getByRole('heading', { name: title }).closest('section')!;

async function openCircle() {
  const r = await open('/circles');
  await r.user.click(await screen.findByRole('link', { name: /Katta oila/ }));
  await screen.findByRole('heading', { level: 1, name: 'Katta oila' });
  await screen.findByRole('heading', { name: U['su.title'] });
  await waitFor(() => expect(within(sectionOf(U['su.title'])).getAllByRole('listitem').length).toBeGreaterThan(0));
  return r;
}

const item = (name: string) => within(sectionOf(U['su.title'])).getAllByTestId(/^shared-utility-/).find((li) => li.textContent?.startsWith(name))!;

describe('the circle sees what is shared, and nothing more', () => {
  it('lists the parents’ services with the month’s state, and ours as ours with the payment to decide', async () => {
    const { mock } = await openCircle();
    const gas = item('Gaz');
    expect(gas).toHaveTextContent('Ota-onam · Ota-onamning hovlisi');
    expect(gas).toHaveTextContent(fill('su.periodUnpaid', { month: 'Noyabr' }));
    expect(gas).toHaveTextContent(fill('su.account', { last4: '4521' }));
    expect(gas).toHaveTextContent(fill('su.expected', { amount: soum('185 000') }));
    expect(within(gas).getByRole('link', { name: fill('su.payFor', { name: 'Gaz' }) })).toBeInTheDocument();

    const power = item('Elektr');
    expect(power).toHaveTextContent(fill('su.periodPaid', { month: 'Noyabr' }));
    expect(power).toHaveTextContent(fill('su.payment.by', { label: 'Akamlar', status: U['su.status.confirmed'] }));
    expect(within(power).queryByRole('button', { name: U['su.confirm'] })).toBeNull();

    const internet = item('Internet');
    expect(internet).toHaveTextContent(U['su.mine']);
    expect(internet).toHaveTextContent(fill('su.payment.by', { label: 'Akamlar', status: U['su.status.pending'] }));
    // Our own service is not ours to pay through the circle; we decide its payment.
    expect(within(internet).queryByRole('link', { name: fill('su.payFor', { name: 'Internet' }) })).toBeNull();
    expect(within(internet).getByRole('button', { name: U['su.confirm'] })).toBeInTheDocument();

    // The response carries nothing of a household beyond the contract's fields.
    const [list] = mock.find('GET', /\/circles\/\d+\/shared-utilities$/);
    for (const it of (list!.response as { items: SharedUtility[] }).items) {
      expect(Object.keys(it).sort()).toEqual(
        ['accountLast4', 'billingDay', 'currency', 'expectedCostMinor', 'householdId', 'householdLabel', 'id', 'isMine', 'kind', 'name', 'payments', 'period', 'periodPaid', 'propertyName'],
      );
    }
    expect(JSON.stringify(list!.response)).not.toContain('UZ-889012');
  });

  it('pays the parents’ gas: one expense in our ledger, a pending payment in the circle', async () => {
    const { user, mock } = await openCircle();
    await user.click(within(item('Gaz')).getByRole('link', { name: fill('su.payFor', { name: 'Gaz' }) }));
    const form = await screen.findByRole('form', { name: U['su.pay.title'] });
    expect(form).toHaveTextContent(fill('su.pay.privacy', { label: 'Ota-onam' }));
    // Our household has no «Ota-onaga yordam» yet: the server opens it with this first payment.
    expect(await within(form).findByRole('combobox', { name: U['su.pay.category'] })).toHaveDisplayValue(U['su.pay.categoryNew']);
    await user.click(within(form).getByRole('button', { name: U['su.pay.submit'] }));

    await screen.findByRole('heading', { level: 1, name: 'Katta oila' });
    const [post] = mock.find('POST', /\/shared-utilities\/\d+\/payments$/);
    expect(post!.status).toBe(201);
    const body = post!.body as SharedUtilityPaymentCreate;
    expect(body).toMatchObject({ amountMinor: 18_500_000, period: '2026-11', paidOn: '2026-11-15' });
    expect(body.categoryId).toBeUndefined();
    expect(body.clientId).toMatch(/^[0-9a-f-]{36}$/);
    await waitFor(() => expect(item('Gaz')).toHaveTextContent(fill('su.payment.by', { label: 'Dilnoza va Jasur', status: U['su.status.pending'] })));
    // Our own payment: no decision buttons; a link to the expense in our history.
    expect(within(item('Gaz')).queryByRole('button', { name: U['su.confirm'] })).toBeNull();
    expect(within(item('Gaz')).getByRole('link', { name: U['su.openExpense'] })).toHaveAttribute('href', `/tx/${(post!.response as { transactionId: number }).transactionId}`);
  });

  it('takes back our own pending payment: only the circle record goes', async () => {
    const { user, mock } = await openCircle();
    await user.click(within(item('Gaz')).getByRole('link', { name: fill('su.payFor', { name: 'Gaz' }) }));
    const form = await screen.findByRole('form', { name: U['su.pay.title'] });
    await within(form).findByRole('combobox', { name: U['su.pay.category'] });
    await user.click(within(form).getByRole('button', { name: U['su.pay.submit'] }));
    await screen.findByRole('heading', { level: 1, name: 'Katta oila' });
    await waitFor(() => expect(within(item('Gaz')).getByRole('button', { name: U['su.withdraw'] })).toBeInTheDocument());
    await user.click(within(item('Gaz')).getByRole('button', { name: U['su.withdraw'] }));
    await waitFor(() => expect(item('Gaz')).not.toHaveTextContent(fill('su.payment.by', { label: 'Dilnoza va Jasur', status: U['su.status.pending'] })));
    const [del] = mock.find('DELETE', /\/utility-payments\/\d+$/);
    expect(del!.status).toBe(204);
    // Not someone else's: the brother's confirmed power payment offers no withdrawal.
    expect(within(item('Elektr')).queryByRole('button', { name: U['su.withdraw'] })).toBeNull();
  });

  it('confirms the brother’s payment of our internet: the month counts as paid', async () => {
    const { user, mock } = await openCircle();
    await user.click(within(item('Internet')).getByRole('button', { name: U['su.confirm'] }));
    await waitFor(() => expect(item('Internet')).toHaveTextContent(fill('su.payment.by', { label: 'Akamlar', status: U['su.status.confirmed'] })));
    const [post] = mock.find('POST', /\/utility-payments\/\d+\/confirm$/);
    const decision = post!.body as { accept: boolean; updatedAt?: string };
    expect(decision.accept).toBe(true);
    expect(typeof decision.updatedAt).toBe('string');
    expect(item('Internet')).toHaveTextContent(fill('su.periodPaid', { month: 'Noyabr' }));
  });
});

describe('the service’s own screen', () => {
  async function openInternet(options: Parameters<typeof recordingMock>[0] = {}) {
    const r = await open('/utilities', options);
    const region = await screen.findByRole('region', { name: 'Uyimiz' });
    await r.user.click(within(region).getByRole('link', { name: /^Internet/ }));
    await screen.findByRole('heading', { level: 1, name: 'Internet' });
    return r;
  }

  it('shows the sharing switch and the payment to decide; stopping hides it from the circle', async () => {
    const { user, mock } = await openInternet();
    const section = (await screen.findByRole('heading', { name: U['su.service.title'] })).closest('section')!;
    const toggle = within(section).getByRole('checkbox', { name: new RegExp(fill('su.service.share', { circle: 'Katta oila' })) });
    expect(toggle).toBeChecked();
    expect(section).toHaveTextContent(fill('su.payment.by', { label: 'Akamlar', status: U['su.status.pending'] }));

    // Rejecting it: the month stays unpaid.
    await user.click(within(section).getByRole('button', { name: U['su.reject'] }));
    await waitFor(() => expect(section).toHaveTextContent(fill('su.payment.by', { label: 'Akamlar', status: U['su.status.rejected'] })));

    await user.click(toggle);
    await waitFor(() => expect(mock.find('DELETE', /\/utility-services\/\d+\/circle-shares\/\d+$/)).toHaveLength(1));
    await waitFor(() => expect(toggle).not.toBeChecked());
    // The circle no longer lists it.
    const r = await mock.fetch(new Request(`http://app.test${mock.find('GET', /\/circle-shares$/)[0]!.path}`));
    const shares = (await r.json()) as { items: { circleId: number }[] };
    const circleId = shares.items[0]!.circleId;
    const list = (await (await mock.fetch(new Request(`http://app.test/api/v1/circles/${circleId}/shared-utilities`))).json()) as { items: SharedUtility[] };
    expect(list.items.map((s) => s.name)).not.toContain('Internet');
  });

  it('the owner may hide the expected amount from the circle', async () => {
    const { user, mock } = await openInternet();
    const section = (await screen.findByRole('heading', { name: U['su.service.title'] })).closest('section')!;
    const show = within(section).getByRole('checkbox', { name: new RegExp(U['su.service.showAmount']) });
    expect(show).toBeChecked();
    await user.click(show);
    await waitFor(() => expect(mock.find('PUT', /\/circle-shares\/\d+$/)).toHaveLength(1));
    expect(mock.find('PUT', /\/circle-shares\/\d+$/)[0]!.body).toEqual({ showAmount: false });
    await waitFor(() => expect(show).not.toBeChecked());
  });

  it('a confirmed payment by the circle makes the month paid here too', async () => {
    const { user } = await openInternet();
    const section = (await screen.findByRole('heading', { name: U['su.service.title'] })).closest('section')!;
    await user.click(within(section).getByRole('button', { name: U['su.confirm'] }));
    await waitFor(() => expect(screen.getByText(fill('util.paidByCircle', { amount: soum('120 000') }))).toBeInTheDocument());
  });

  it('a viewer sees no sharing and asks nothing about it', async () => {
    const { mock } = await openInternet({ role: 'viewer' });
    await screen.findByText(U['util.thisMonth']);
    expect(screen.queryByRole('heading', { name: U['su.service.title'] })).toBeNull();
    expect(mock.find('GET', /\/circle-shares$/)).toHaveLength(0);
  });
});

describe('model', () => {
  it('builds the pay body and refuses what the server would', () => {
    const base = { fromId: 1, amount: '150 000', period: '2026-11', accountId: 7, categoryId: null, paidOn: '2026-11-15', note: ' Click ' };
    expect(buildPayBody(base, 'UZS', '2026-11-15')).toEqual({
      body: { fromHouseholdId: 1, amountMinor: 15_000_000, accountId: 7, period: '2026-11', paidOn: '2026-11-15', note: 'Click' },
      errors: {},
    });
    expect(buildPayBody({ ...base, categoryId: 9 }, 'UZS', '2026-11-15').body?.categoryId).toBe(9);
    expect(buildPayBody({ ...base, amount: '0', accountId: null, paidOn: '2026-11-16' }, 'UZS', '2026-11-15')).toEqual({
      body: null,
      errors: { amount: true, account: true, paidOn: true },
    });
    // Not long before the month it pays: from the first of the month before.
    expect(earliestPaidOn('2026-11')).toBe('2026-10-01');
    expect(buildPayBody({ ...base, paidOn: '2026-09-30' }, 'UZS', '2026-11-15').errors).toEqual({ paidOn: true });
    expect(buildPayBody({ ...base, paidOn: '2026-10-01' }, 'UZS', '2026-11-15').errors).toEqual({});
  });

  it('names months and steps back a month', () => {
    const t = (key: Key) => U[key];
    expect(periodLabel(t, '2026-11', '2026-11-15')).toBe('Noyabr');
    expect(periodLabel(t, '2025-12', '2026-01-03')).toBe('Dekabr 2025');
    expect(previousPeriod('2026-01')).toBe('2025-12');
    expect(previousPeriod('2026-11')).toBe('2026-10');
  });
});
