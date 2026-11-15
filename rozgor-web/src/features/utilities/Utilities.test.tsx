import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import type { FetchLike } from '../../api/client';
import { uz } from '../../i18n/uz';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';
import { uzUtil } from './strings';

/**
 * The utilities area end to end over the seeded mock. The clock is fixed (Date only — timers stay
 * real) to 15 November 2026, 12:00 in Tashkent, so the seed's states are known: electricity paid,
 * gas running low, water with a jump and due today, internet 3 days overdue, the building fee due
 * on the 17th, the parents' meter reading due; rules: mobile 3 days overdue, kindergarten on the
 * 17th, salary on 5 December, tuition in September, gym paused.
 */
const NOW = new Date('2026-11-15T07:00:00Z');
const U = { ...uz, ...uzUtil };
type Key = keyof typeof U;
const fill = (key: Key, params: Record<string, string | number> = {}) =>
  Object.entries(params).reduce<string>((s, [k, v]) => s.replace(`{${k}}`, String(v)), U[key]);
// Testing Library compares text with whitespace collapsed: the no-break spaces of amounts read as spaces.
const NB = ' ';
const soum = (text: string) => `${text} soʻm`;

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

async function open(route: string, options: Parameters<typeof recordingMock>[0] = {}, wrap?: (inner: FetchLike) => FetchLike) {
  const user = userEvent.setup();
  const mock = recordingMock(options);
  renderWithApp(<App />, wrap ? wrap(mock.fetch) : mock.fetch, undefined, route);
  return { user, mock };
}

const region = (name: string) => screen.getByRole('region', { name });
const sectionOf = (title: string) => screen.getByRole('heading', { name: title }).closest('section')!;

async function openService(user: ReturnType<typeof userEvent.setup>, property: string, name: RegExp) {
  await screen.findByRole('region', { name: property });
  await user.click(within(region(property)).getByRole('link', { name }));
  return screen.findByRole('heading', { level: 1, name: name });
}

describe('utilities home', () => {
  it('shows what needs attention now and each service at a glance', async () => {
    await open('/utilities');
    const attention = (await screen.findByRole('heading', { name: U['util.attention.title'] })).closest('section')!;
    const rows = within(attention).getAllByRole('link');
    // Urgent first (late money or running out), then due today, then nudges.
    expect(rows.map((r) => r.textContent)).toEqual([
      expect.stringContaining(fill('util.att.balanceLow', { days: 2 })),
      expect.stringContaining(fill('util.att.payOverdue', { days: 3 })),
      expect.stringContaining(U['util.att.payToday']),
      expect.stringContaining(U['util.att.readingDue']),
      expect.stringContaining(fill('util.att.paySoon', { date: '17-noyabr' })),
    ]);
    expect(rows[0]).toHaveTextContent('Gaz · Uyimiz');
    expect(rows[1]).toHaveTextContent('Internet · Uyimiz');
    expect(rows[2]).toHaveTextContent(fill('util.att.anomaly', { percent: 106 }));
    expect(rows[3]).toHaveTextContent('Elektr · Ota-onamning uyi');

    const home = region('Uyimiz');
    const power = within(home).getByRole('link', { name: /^Elektr/ });
    expect(power).toHaveTextContent(U['util.badge.paid']);
    expect(power).toHaveTextContent(fill('util.paidThisMonth', { amount: soum('172 000') }));
    expect(power).toHaveTextContent(fill('util.lastReading', { value: `17${NB}031,75 kVt·soat`, date: '25-oktabr' }));
    expect(power).toHaveTextContent(fill('util.lastPeriodCost', { amount: soum('156 500') }));
    expect(within(home).getByRole('link', { name: /^Gaz/ })).toHaveTextContent(fill('util.prepaidDays', { days: 2 }));
    expect(within(home).getByRole('link', { name: /^Internet/ })).toHaveTextContent(fill('util.unpaidDue', { date: '12-noyabr' }));
    expect(within(home).getByRole('link', { name: /^Sovuq suv/ })).toHaveTextContent(fill('util.badge.jump', { percent: 106 }));
    expect(screen.getByRole('link', { name: new RegExp(U['rec.linkTitle']) })).toHaveTextContent(fill('rec.linkOverdue', { count: 1 }));
  });

  it('is reached from Home ("Yaqin toʻlovlar") and from Settings', async () => {
    const { user } = await open('/');
    const upcoming = (await screen.findByRole('heading', { name: uz['home.upcoming'] })).closest('section')!;
    const rows = await within(upcoming).findAllByRole('link');
    expect(rows.map((r) => r.textContent)).toEqual([
      expect.stringMatching(/^Internet · Uyimiz/),
      expect.stringMatching(/^Mobil aloqa/),
      expect.stringMatching(/^Sovuq suv · Uyimiz/),
      expect.stringMatching(/^Bogʻcha/),
      uz['home.upcomingAll'],
    ]);
    expect(rows[0]).toHaveTextContent(fill('due.overdue', { days: 3 }));
    expect(rows[1]).toHaveTextContent(`−${soum('50 000')}`);
    expect(rows[2]).toHaveTextContent(`${uz['due.today']}≈${soum('31 000')}`);
    expect(rows[3]).toHaveTextContent(fill('due.inDays', { days: 2 }));
    await user.click(rows[4]!);
    expect(await screen.findByRole('heading', { level: 1, name: U['util.title'] })).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: uz['common.back'] }));
    await user.click(await screen.findByRole('link', { name: uz['nav.settings'] }));
    await user.click(await screen.findByRole('link', { name: uz['settings.recurring'] }));
    expect(await screen.findByRole('heading', { level: 1, name: U['rec.title'] })).toBeInTheDocument();
  });

  it('adds a property; the limit is explained in words', async () => {
    const { user, mock } = await open('/utilities');
    await user.click(await screen.findByRole('button', { name: U['util.property.add'] }));
    const dialog = await screen.findByRole('dialog', { name: U['util.property.new'] });
    await user.type(within(dialog).getByLabelText(U['util.property.name']), 'Dala hovli');
    await user.click(within(dialog).getByRole('radio', { name: U['util.property.kind.dacha'] }));
    await user.click(within(dialog).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/properties$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/properties$/)[0]!.body).toEqual({ name: 'Dala hovli', kind: 'dacha', note: '' });
    expect(await screen.findByRole('region', { name: 'Dala hovli' })).toBeInTheDocument();
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('409 limit_reached on a new property', async () => {
    const { user } = await open('/utilities', {}, (inner) => async (req) =>
      req.method === 'POST' && new URL(req.url).pathname.endsWith('/properties') ? jsonResponse(409, { error: { code: 'limit_reached', message: 'x' } }) : inner(req),
    );
    await user.click(await screen.findByRole('button', { name: U['util.property.add'] }));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByLabelText(U['util.property.name']), 'Yana bir uy');
    await user.click(within(dialog).getByRole('button', { name: uz['common.save'] }));
    expect(await within(dialog).findByText(U['util.err.limitProperties'])).toBeInTheDocument();
  });
});

describe('setting up a service', () => {
  it('kind defaults, the tariff editor with its worked example, then the new service page', async () => {
    const { user, mock } = await open('/utilities');
    await screen.findByRole('region', { name: 'Ota-onamning uyi' });
    await user.click(within(region('Ota-onamning uyi')).getByRole('link', { name: U['util.service.add'] }));
    const form = await screen.findByRole('form', { name: U['util.service.new'] });
    // Electricity by default: kVt·soat and two tariff rows.
    expect(within(form).getByLabelText(U['util.service.name'])).toHaveValue('Elektr');
    expect(within(form).getByRole('radio', { name: 'kVt·soat' })).toHaveAttribute('aria-checked', 'true');

    await user.click(within(form).getByRole('radio', { name: U['util.kind.gas'] }));
    expect(within(form).getByLabelText(U['util.service.name'])).toHaveValue('Gaz');
    expect(within(form).getByRole('radio', { name: 'm³' })).toHaveAttribute('aria-checked', 'true');
    const prices = within(form).getAllByLabelText(fill('util.tariff.price', { unit: 'm³' }));
    expect(prices).toHaveLength(2);
    await user.type(prices[0]!, '1500');
    await user.type(within(form).getByLabelText(U['util.tariff.upTo']), '300');
    await user.type(prices[1]!, '3000');
    // The example from the user's own rows: 375 m³ = 300 × 1 500 + 75 × 3 000.
    expect(within(form).getByText(/Sizning tarifingizda/)).toHaveTextContent(`375 m³: 300 m³ × ${soum('1 500')} + 75 m³ × ${soum('3 000')} = ${soum('675 000')}`);
    await user.click(within(form).getByRole('checkbox', { name: new RegExp(U['util.service.prepaid']) }));
    await user.selectOptions(within(form).getByLabelText(U['util.service.readingDay']), '20');

    await user.click(within(form).getByRole('radio', { name: U['util.kind.internet'] }));
    expect(within(form).queryByText(U['util.tariff.title'])).not.toBeInTheDocument();
    expect(within(form).queryByLabelText(U['util.service.readingDay'])).not.toBeInTheDocument();
    await user.click(within(form).getByRole('radio', { name: U['util.kind.gas'] }));
    expect(within(form).getAllByLabelText(fill('util.tariff.price', { unit: 'm³' }))).toHaveLength(2);
    await user.type(within(form).getAllByLabelText(fill('util.tariff.price', { unit: 'm³' }))[0]!, '1500');
    await user.type(within(form).getByLabelText(U['util.tariff.upTo']), '300');
    await user.type(within(form).getAllByLabelText(fill('util.tariff.price', { unit: 'm³' }))[1]!, '3000');
    await user.type(within(form).getByLabelText(U['util.service.accountNumber']), '7700456');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));

    await waitFor(() => expect(mock.find('POST', /\/utility-services$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/utility-services$/)[0]!.body).toMatchObject({
      kind: 'gas',
      name: 'Gaz',
      unit: 'm3',
      accountNumber: '7700456',
      tariff: [
        { upTo: 300, priceMinor: 150_000 },
        { upTo: null, priceMinor: 300_000 },
      ],
      readingDay: null,
    });
    expect(await screen.findByRole('heading', { level: 1, name: 'Gaz' })).toBeInTheDocument();
  });

  it('tariff rows must ascend; nothing is sent until they do', async () => {
    const { user, mock } = await open('/utilities/services/new');
    const form = await screen.findByRole('form', { name: U['util.service.new'] });
    const prices = within(form).getAllByLabelText(fill('util.tariff.price', { unit: 'kVt·soat' }));
    await user.type(prices[0]!, '600');
    await user.type(within(form).getByLabelText(U['util.tariff.upTo']), '0');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    expect(await within(form).findByText(U['util.tariff.err.zero'])).toBeInTheDocument();
    expect(within(form).getByText(U['util.tariff.err.required'])).toBeInTheDocument(); // the second price
    expect(mock.find('POST', /\/utility-services$/)).toHaveLength(0);
  });
});

describe('meter readings', () => {
  it('records a reading with a live preview; a lower value asks about a replaced meter', async () => {
    const { user, mock } = await open('/utilities');
    await openService(user, 'Uyimiz', /^Elektr/);
    await user.click(screen.getByRole('button', { name: U['util.reading.add'] }));
    const dialog = await screen.findByRole('dialog', { name: U['util.reading.add'] });
    const value = within(dialog).getByLabelText(U['util.reading.value']);
    expect(within(dialog).getByText(fill('util.reading.previous', { value: `17${NB}031,75 kVt·soat`, date: '25-oktabr' }))).toBeInTheDocument();

    await user.type(value, '120');
    expect(within(dialog).getByText(U['util.reading.err.lower'])).toBeInTheDocument();
    expect(within(dialog).getByRole('checkbox', { name: new RegExp(U['util.reading.reset']) })).not.toBeChecked();

    await user.clear(value);
    await user.type(value, '17300');
    const preview = within(dialog).getByRole('region', { name: U['util.preview.title'] });
    expect(preview).toHaveTextContent(fill('util.preview.used', { value: '268,25 kVt·soat', days: 21 }));
    expect(preview).toHaveTextContent(fill('util.reading.perDay', { value: '12,77 kVt·soat' }));
    expect(preview).toHaveTextContent(fill('util.preview.cost', { amount: soum('188 250') }));
    expect(preview).toHaveTextContent(`200 kVt·soat × ${soum('600')} = ${soum('120 000')}`);
    expect(preview).toHaveTextContent(`68,25 kVt·soat × ${soum('1 000')} = ${soum('68 250')}`);
    expect(within(dialog).queryByRole('checkbox')).not.toBeInTheDocument();

    await user.click(within(dialog).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/readings$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/readings$/)[0]!.body).toEqual({ readingOn: '2026-11-15', value: 17300, reset: false, note: '' });
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    const readings = sectionOf(U['util.reading.title']);
    expect(await within(readings).findByRole('button', { name: fill('util.reading.open', { date: '15-noyabr' }) })).toHaveTextContent('17 300 kVt·soat');

    // A second one today is caught before sending.
    await user.click(screen.getByRole('button', { name: U['util.reading.add'] }));
    const again = await screen.findByRole('dialog', { name: U['util.reading.add'] });
    await user.type(within(again).getByLabelText(U['util.reading.value']), '17400');
    expect(within(again).getByText(U['util.reading.err.duplicate'])).toBeInTheDocument();
  });

  it('a replaced meter: the reset option sends reset and counts from zero', async () => {
    const { user, mock } = await open('/utilities');
    await openService(user, 'Uyimiz', /^Elektr/);
    await user.click(screen.getByRole('button', { name: U['util.reading.add'] }));
    const dialog = await screen.findByRole('dialog', { name: U['util.reading.add'] });
    await user.type(within(dialog).getByLabelText(U['util.reading.value']), '12,5');
    await user.click(within(dialog).getByRole('checkbox', { name: new RegExp(U['util.reading.reset']) }));
    expect(within(dialog).getByRole('region', { name: U['util.preview.title'] })).toHaveTextContent(fill('util.preview.used', { value: '12,5 kVt·soat', days: 21 }));
    await user.click(within(dialog).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/readings$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/readings$/)[0]!.body).toMatchObject({ value: 12.5, reset: true });
  });

  it('server reading errors in words (out_of_range); the chart and the photo request', async () => {
    const { user, mock } = await open('/utilities', {}, (inner) => async (req) =>
      req.method === 'POST' && new URL(req.url).pathname.endsWith('/readings')
        ? jsonResponse(422, { error: { code: 'validation_failed', message: 'x', details: { fields: { value: 'out_of_range' } } } })
        : inner(req),
    );
    await openService(user, 'Uyimiz', /^Elektr/);
    const readings = sectionOf(U['util.reading.title']);
    // A year of readings (the 25th of each month) → 11 periods so far, labelled by month.
    await within(readings).findByRole('list', { name: U['util.chart.caption'] });
    expect(within(within(readings).getByRole('list', { name: U['util.chart.caption'] })).getAllByRole('listitem')).toHaveLength(11);

    await user.click(within(readings).getByRole('button', { name: U['util.reading.photo'] }));
    expect(await within(readings).findByText(U['util.reading.photoSent'])).toBeInTheDocument();
    expect(mock.find('POST', /\/send-photo$/)[0]!.status).toBe(202);

    await user.click(screen.getByRole('button', { name: U['util.reading.add'] }));
    const dialog = await screen.findByRole('dialog', { name: U['util.reading.add'] });
    await user.type(within(dialog).getByLabelText(U['util.reading.value']), '17300');
    await user.click(within(dialog).getByRole('button', { name: uz['common.save'] }));
    expect(await within(dialog).findByText(U['util.err.readingOutOfRange'])).toBeInTheDocument();
  });

  it('edits and deletes a reading', async () => {
    const { user, mock } = await open('/utilities');
    await openService(user, 'Uyimiz', /^Elektr/);
    const readings = sectionOf(U['util.reading.title']);
    await user.click(await within(readings).findByRole('button', { name: fill('util.reading.open', { date: '25-oktabr' }) }));
    const dialog = await screen.findByRole('dialog', { name: U['util.reading.edit'] });
    expect(within(dialog).getByLabelText(U['util.reading.value'])).toHaveValue('17031,75');
    await user.click(within(dialog).getByRole('button', { name: U['util.reading.delete'] }));
    const confirm = await screen.findByRole('alertdialog');
    await user.click(within(confirm).getByRole('button', { name: U['util.reading.delete'] }));
    await waitFor(() => expect(mock.find('DELETE', /\/readings\/\d+$/)[0]?.status).toBe(204));
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument());
    expect(within(readings).queryByRole('button', { name: fill('util.reading.open', { date: '25-oktabr' }) })).not.toBeInTheDocument();
  });
});

describe('paying a service', () => {
  it('"Toʻlov yozish" opens the expense form in the service category, linked to it; back to the service', async () => {
    const { user, mock } = await open('/utilities');
    await openService(user, 'Uyimiz', /^Internet/);
    await user.click(screen.getByRole('link', { name: U['util.pay'] }));
    const amount = await screen.findByLabelText(uz['tx.amount']);
    expect(screen.getByRole('radio', { name: 'Aloqa va internet' })).toHaveAttribute('aria-checked', 'true');
    const service = screen.getByRole('radiogroup', { name: uz['tx.service'] });
    expect(within(service).getByRole('radio', { name: /^Internet/ })).toHaveAttribute('aria-checked', 'true');
    await user.type(amount, '150000');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)[0]?.status).toBe(201));
    const body = mock.find('POST', /\/transactions$/)[0]!.body as Record<string, unknown>;
    expect(body).toMatchObject({ type: 'expense', amountMinor: 15_000_000, utilityServiceId: expect.any(Number) as number });
    // Back on the service: paid now, and the payment is in its history.
    expect(await screen.findByRole('heading', { level: 1, name: 'Internet' })).toBeInTheDocument();
    const payments = sectionOf(U['util.payments.title']);
    expect(await within(payments).findByText(`−${soum('150 000')}`)).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByText(fill('util.att.payOverdue', { days: 3 }))).not.toBeInTheDocument());
  });

  it('the general expense form offers a service once its category matches, and unlinking', async () => {
    const { user, mock } = await open('/tx/new');
    const amount = await screen.findByLabelText(uz['tx.amount']);
    await user.type(amount, '45000');
    expect(screen.queryByRole('radiogroup', { name: uz['tx.service'] })).not.toBeInTheDocument();
    await user.click(screen.getByRole('radio', { name: 'Oziq-ovqat' }));
    expect(screen.queryByRole('radiogroup', { name: uz['tx.service'] })).not.toBeInTheDocument();
    await user.click(screen.getByRole('radio', { name: 'Kommunal' }));
    const services = await screen.findByRole('radiogroup', { name: uz['tx.service'] });
    expect(within(services).getByRole('radio', { name: uz['tx.serviceNone'] })).toHaveAttribute('aria-checked', 'true');
    // Same name in two places: the property tells them apart.
    expect(within(services).getAllByRole('radio', { name: /^Elektr/ }).map((r) => r.textContent)).toEqual(['ElektrUyimiz', 'ElektrOta-onamning uyi']);
    await user.click(within(services).getByRole('radio', { name: /^Shirkat/ }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)[0]?.status).toBe(201));
    const services2 = (mock.find('GET', /\/utility-services$/)[0]!.response as { items: { id: number; name: string }[] }).items;
    expect((mock.find('POST', /\/transactions$/)[0]!.body as { utilityServiceId: number }).utilityServiceId).toBe(services2.find((s) => s.name === 'Shirkat toʻlovi')!.id);
  });
});

describe('recurring payments', () => {
  const rowTitles = () =>
    screen
      .getAllByRole('button', { name: /: batafsil$/ })
      .map((b) => b.getAttribute('aria-label')!.replace(': batafsil', ''));

  it('ordered by due date with what is overdue or soon; paused last', async () => {
    await open('/recurring');
    await screen.findByRole('button', { name: fill('rec.openLabel', { title: 'Mobil aloqa' }) });
    expect(rowTitles()).toEqual(['Mobil aloqa', 'Bogʻcha', 'Maosh', 'Kontrakt (universitet)', 'Sport zal']);
    const mobile = screen.getByRole('button', { name: fill('rec.openLabel', { title: 'Mobil aloqa' }) });
    expect(mobile).toHaveTextContent(fill('due.overdue', { days: 3 }));
    expect(mobile).toHaveTextContent(fill('rec.every.month', { day: 12 }));
    expect(screen.getByRole('button', { name: fill('rec.openLabel', { title: 'Maosh' }) })).toHaveTextContent(U['rec.variable']);
    expect(screen.getByRole('button', { name: fill('rec.openLabel', { title: 'Sport zal' }) })).toHaveTextContent(U['rec.paused']);
    // Quick "Toʻladim" only for what is due now or soon.
    expect(screen.getByRole('button', { name: fill('rec.payLabel', { title: 'Mobil aloqa' }) })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: fill('rec.payLabel', { title: 'Bogʻcha' }) })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: fill('rec.payLabel', { title: 'Kontrakt (universitet)' }) })).not.toBeInTheDocument();
  });

  it('"Toʻladim" records the due date with the fixed amount and shows the next date', async () => {
    const { user, mock } = await open('/recurring');
    await user.click(await screen.findByRole('button', { name: fill('rec.payLabel', { title: 'Mobil aloqa' }) }));
    const dialog = await screen.findByRole('dialog', { name: fill('rec.payTitle', { title: 'Mobil aloqa' }) });
    expect(within(dialog).getByLabelText(uz['tx.amount'])).toHaveValue('50 000');
    expect(within(dialog).getByText(fill('rec.payNext', { date: '12-dekabr' }))).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: U['rec.paySubmit'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)[0]?.status).toBe(201));
    const rules = (mock.find('GET', /\/recurring$/)[0]!.response as { items: { id: number; title: string }[] }).items;
    expect(mock.find('POST', /\/transactions$/)[0]!.body).toMatchObject({ type: 'expense', amountMinor: 5_000_000, recurringRuleId: rules.find((r) => r.title === 'Mobil aloqa')!.id });
    expect(await screen.findByRole('status')).toHaveTextContent(fill('rec.donePaid', { title: 'Mobil aloqa', date: '12-dekabr' }));
    // The list now shows the rule moved on.
    await waitFor(() => expect(screen.getByRole('button', { name: fill('rec.openLabel', { title: 'Mobil aloqa' }) })).toHaveTextContent('12-dekabr'));
  });

  it('a rule without a fixed amount asks for it; income goes to an account', async () => {
    const { user, mock } = await open('/recurring');
    await user.click(await screen.findByRole('button', { name: fill('rec.openLabel', { title: 'Maosh' }) }));
    const sheet = await screen.findByRole('dialog', { name: 'Maosh' });
    await user.click(within(sheet).getByRole('button', { name: U['rec.received'] }));
    const dialog = await screen.findByRole('dialog', { name: fill('rec.receiveTitle', { title: 'Maosh' }) });
    expect(within(dialog).getByText(U['rec.amountAsk'])).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: U['rec.paySubmit'] }));
    expect(await within(dialog).findByText(uz['tx.err.amountRequired'])).toBeInTheDocument();
    expect(mock.find('POST', /\/transactions$/)).toHaveLength(0);
    await user.type(within(dialog).getByLabelText(uz['tx.amount']), '9500000');
    await user.click(within(dialog).getByRole('button', { name: U['rec.paySubmit'] }));
    await waitFor(() => expect(mock.find('POST', /\/transactions$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/transactions$/)[0]!.body).toMatchObject({ type: 'income', amountMinor: 950_000_000, accountId: expect.any(Number) as number });
    expect(await screen.findByRole('status')).toHaveTextContent(fill('rec.donePaid', { title: 'Maosh', date: '2027-yil 5-yanvar' }));
  });

  it('"Oʻtkazib yuborish" moves the due date without a transaction', async () => {
    const { user, mock } = await open('/recurring');
    await user.click(await screen.findByRole('button', { name: fill('rec.openLabel', { title: 'Bogʻcha' }) }));
    const sheet = await screen.findByRole('dialog', { name: 'Bogʻcha' });
    await user.click(within(sheet).getByRole('button', { name: U['rec.skip'] }));
    const confirm = await screen.findByRole('alertdialog', { name: fill('rec.skipTitle', { date: '17-noyabr' }) });
    expect(confirm).toHaveTextContent(fill('rec.skipBody', { date: '17-dekabr' }));
    await user.click(within(confirm).getByRole('button', { name: U['rec.skip'] }));
    await waitFor(() => expect(mock.find('POST', /\/skip$/)[0]?.status).toBe(200));
    expect(await screen.findByRole('status')).toHaveTextContent(fill('rec.doneSkipped', { title: 'Bogʻcha', date: '17-dekabr' }));
    expect(mock.find('POST', /\/transactions$/)).toHaveLength(0);
  });

  it('adds a rule with a varying amount, weekly, tied to nothing; pause from its sheet', async () => {
    const { user, mock } = await open('/recurring/new');
    const form = await screen.findByRole('form', { name: U['rec.new'] });
    await user.type(within(form).getByLabelText(U['rec.titleLabel']), 'Bozor');
    await user.click(within(form).getByRole('radio', { name: U['rec.amountMode.variable'] }));
    await user.click(within(form).getByRole('radio', { name: 'Oziq-ovqat' }));
    await user.click(within(form).getByRole('radio', { name: U['rec.freq.weekly'] }));
    await user.click(within(form).getByRole('radio', { name: 'shanba' }));
    expect(within(form).getByText(new RegExp(fill('rec.firstOn', { date: '21-noyabr' })))).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/recurring$/)[0]?.status).toBe(201));
    expect(mock.find('POST', /\/recurring$/)[0]!.body).toMatchObject({ title: 'Bozor', amountMinor: null, frequency: 'weekly', weekday: 6, dayOfMonth: null, nextDueOn: '2026-11-21', utilityServiceId: null });
    // Back on the list, then paused from its sheet.
    await user.click(await screen.findByRole('button', { name: fill('rec.openLabel', { title: 'Bozor' }) }));
    const sheet = await screen.findByRole('dialog', { name: 'Bozor' });
    await user.click(within(sheet).getByRole('button', { name: U['rec.pause'] }));
    await waitFor(() => expect(mock.find('PATCH', /\/recurring\/\d+$/)[0]?.body).toEqual({ paused: true }));
    expect(await within(sheet).findByRole('button', { name: U['rec.resume'] })).toBeInTheDocument();
  });
});

describe('roles (contract: setup owner/adult; readings, payments, skip also proxy; viewer reads)', () => {
  it('viewer: sees everything, changes nothing', async () => {
    const { user, mock } = await open('/utilities', { role: 'viewer' });
    await screen.findByRole('region', { name: 'Uyimiz' });
    expect(screen.queryByRole('button', { name: U['util.property.add'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: U['util.service.add'] })).not.toBeInTheDocument();
    await openService(user, 'Uyimiz', /^Elektr/);
    expect(screen.queryByRole('button', { name: U['util.reading.add'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: U['util.pay'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: U['util.service.edit'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /koʻrsatkichi$/ })).not.toBeInTheDocument(); // rows do not open the editor

    await user.click(screen.getByRole('button', { name: uz['common.back'] }));
    await user.click(await screen.findByRole('link', { name: new RegExp(U['rec.linkTitle']) }));
    await user.click(await screen.findByRole('button', { name: fill('rec.openLabel', { title: 'Mobil aloqa' }) }));
    const sheet = await screen.findByRole('dialog', { name: 'Mobil aloqa' });
    expect(within(sheet).queryByRole('button', { name: U['rec.paid'] })).not.toBeInTheDocument();
    expect(within(sheet).queryByRole('link', { name: U['rec.edit'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: U['rec.add'] })).not.toBeInTheDocument();
    expect(mock.requests.filter((r) => r.status === 403)).toHaveLength(0);
  });

  it('proxy: records readings, pays and skips, but does not set up or edit', async () => {
    const { user, mock } = await open('/utilities', { role: 'proxy' });
    await screen.findByRole('region', { name: 'Uyimiz' });
    expect(screen.queryByRole('button', { name: U['util.property.add'] })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: fill('util.property.editLabel', { name: 'Uyimiz' }) })).not.toBeInTheDocument();
    await openService(user, 'Uyimiz', /^Elektr/);
    expect(screen.queryByRole('link', { name: U['util.service.edit'] })).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: U['util.pay'] })).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: U['util.reading.add'] }));
    const dialog = await screen.findByRole('dialog', { name: U['util.reading.add'] });
    await user.type(within(dialog).getByLabelText(U['util.reading.value']), '17100');
    await user.click(within(dialog).getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(mock.find('POST', /\/readings$/)[0]?.status).toBe(201));

    await user.click(screen.getByRole('button', { name: uz['common.back'] }));
    await user.click(await screen.findByRole('link', { name: new RegExp(U['rec.linkTitle']) }));
    expect(screen.queryByRole('link', { name: U['rec.add'] })).not.toBeInTheDocument();
    await user.click(await screen.findByRole('button', { name: fill('rec.openLabel', { title: 'Bogʻcha' }) }));
    const sheet = await screen.findByRole('dialog', { name: 'Bogʻcha' });
    expect(within(sheet).getByRole('button', { name: U['rec.skip'] })).toBeInTheDocument();
    expect(within(sheet).getByRole('button', { name: U['rec.paid'] })).toBeInTheDocument();
    expect(within(sheet).queryByRole('link', { name: U['rec.edit'] })).not.toBeInTheDocument();
    expect(within(sheet).queryByRole('button', { name: U['rec.pause'] })).not.toBeInTheDocument();
    expect(mock.requests.filter((r) => r.status === 403)).toHaveLength(0);
  });

  it('proxy opening a setup screen directly gets an explanation', async () => {
    await open('/utilities/services/new', { role: 'proxy' });
    expect(await screen.findByText(U['util.noManage'])).toBeInTheDocument();
    expect(screen.queryByRole('form')).not.toBeInTheDocument();
  });
});
