import { beforeEach, describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { BANK_SAMPLES, bankClientId, buildSyntheticPdf, parseBankText, receiptSample } from '../../api/mockSmart';
import { uz } from '../../i18n/uz';
import { takeSharedText } from '../../offline/share';
import { stripSensitiveQuery } from '../../offline/strip';
import type { Shell } from '../../shell/ShellContext';
import type { TelegramWebApp } from '../../shell/telegram-types';
import { jsonResponse, recordingMock, renderWithApp } from '../../test/render';

beforeEach(() => {
  window.localStorage.clear();
  window.sessionStorage.clear();
});

const fill = (template: string, params: Record<string, string>) => template.replace(/\{(\w+)\}/g, (_, k: string) => params[k] ?? '');

async function pasteBank(text: string, options: Parameters<typeof recordingMock>[0] = {}) {
  const user = userEvent.setup();
  const mock = recordingMock({ smartSeed: true, ...options });
  renderWithApp(<App />, mock.fetch, undefined, '/tx/bank');
  const area = await screen.findByLabelText(uz['smart.bank.label']);
  await user.click(area);
  await user.paste(text);
  await user.click(screen.getByRole('button', { name: uz['smart.bank.parse'] }));
  return { user, mock };
}

const posts = (mock: ReturnType<typeof recordingMock>) => mock.find('POST', /\/transactions$/);

describe('smart entry: a bank message', () => {
  it('matched account and a remembered merchant: the form comes prefilled, saved with the message’s own key', async () => {
    const { user, mock } = await pasteBank(BANK_SAMPLES.known);
    const amount = await screen.findByLabelText(uz['tx.amount']);
    expect(amount).toHaveValue('125 000');
    expect(within(screen.getByRole('radiogroup', { name: uz['tx.account'] })).getByRole('radio', { checked: true })).toHaveTextContent('Humo karta');
    expect(await screen.findByRole('radio', { name: 'Supermarket', checked: true })).toBeInTheDocument();
    expect(screen.getByLabelText(uz['tx.note'])).toHaveValue('KORZINKA CHILONZOR');
    // Remembered already: the switch is offered (to change it) but off.
    expect(screen.getByRole('checkbox', { name: new RegExp(uz['tx.remember']) })).not.toBeChecked();
    // The balance difference as a quiet hint with a link to the account.
    const hint = screen.getByText(/Bankdagi qoldiq Roʻzgʻordagidan/);
    expect(within(hint.closest('p')!).getByRole('link', { name: uz['smart.bank.openAccount'] })).toHaveAttribute('href', expect.stringMatching(/^\/accounts\/\d+$/));

    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(posts(mock)[0]?.status).toBe(201));
    const body = posts(mock)[0]!.body as Record<string, unknown>;
    expect(body).toMatchObject({ type: 'expense', amountMinor: 12_500_000, clientId: bankClientId(BANK_SAMPLES.known), occurredAt: parseBankText(BANK_SAMPLES.known)!.occurredAt });
    expect(body).not.toHaveProperty('rememberPhrase');
  });

  it('a new merchant: the remember switch is on, and next time the category comes by itself', async () => {
    const { user, mock } = await pasteBank(BANK_SAMPLES.newMerchant);
    await screen.findByLabelText(uz['tx.amount']);
    expect(screen.queryByRole('checkbox', { name: new RegExp(uz['tx.remember']) })).not.toBeInTheDocument();
    await user.click(screen.getByRole('radio', { name: 'Salomatlik' }));
    const remember = screen.getByRole('checkbox', { name: new RegExp(uz['tx.remember']) });
    expect(remember).toBeChecked();
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(posts(mock)[0]?.status).toBe(201));
    expect(posts(mock)[0]!.body).toMatchObject({ rememberPhrase: 'APTEKA 999' });

    // The same pharmacy again (another payment): the category is known now.
    const parse = await mock.fetch(
      new Request(`http://app.test${mock.find('POST', /bank-messages\/parse$/)[0]!.path}`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ text: BANK_SAMPLES.newMerchant.replace('38 500.00', '12 000.00') }),
      }),
    );
    const draft = (await parse.json()) as { categoryId: number | null };
    expect(draft.categoryId).toBe((posts(mock)[0]!.body as { categoryId: number }).categoryId);
  });

  it('switched off, nothing is remembered', async () => {
    const { user, mock } = await pasteBank(BANK_SAMPLES.newMerchant);
    await user.click(await screen.findByRole('radio', { name: 'Salomatlik' }));
    await user.click(screen.getByRole('checkbox', { name: new RegExp(uz['tx.remember']) }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(posts(mock)[0]?.status).toBe(201));
    expect(posts(mock)[0]!.body).not.toHaveProperty('rememberPhrase');
  });

  it('an unmatched card: no account is guessed, the card’s last four digits are the hint', async () => {
    const { user, mock } = await pasteBank(BANK_SAMPLES.unmatched);
    expect(await screen.findByText(fill(uz['smart.bank.cardHint'], { last4: '5555' }))).toBeInTheDocument();
    expect(within(screen.getByRole('radiogroup', { name: uz['tx.account'] })).queryByRole('radio', { checked: true })).not.toBeInTheDocument();
    await user.click(screen.getByRole('radio', { name: 'Transport' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    expect(await screen.findByText(uz['tx.err.accountRequired'])).toBeInTheDocument();
    expect(posts(mock)).toHaveLength(0);
    expect(screen.queryByText(/Bankdagi qoldiq/)).not.toBeInTheDocument();
  });

  it('a message that does not say the direction: an income, and the form says it is a guess', async () => {
    const { user, mock } = await pasteBank(BANK_SAMPLES.changed);
    expect(await screen.findByLabelText(uz['tx.amount'])).toHaveValue('300 000');
    expect(screen.getByText(uz['smart.bank.assumedHint'])).toBeInTheDocument();
    expect(within(screen.getByRole('radiogroup', { name: uz['tx.account'] })).getByRole('radio', { checked: true })).toHaveTextContent('Humo karta');
    await user.click(screen.getByRole('radio', { name: 'Ish haqi' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(posts(mock)[0]?.status).toBe(201));
    expect(posts(mock)[0]!.body).toMatchObject({ type: 'income', amountMinor: 30_000_000, clientId: bankClientId(BANK_SAMPLES.changed) });
  });

  it('a message that says the direction carries no such note', async () => {
    await pasteBank(BANK_SAMPLES.income);
    expect(await screen.findByLabelText(uz['tx.amount'])).toHaveValue('500 000');
    expect(screen.queryByText(uz['smart.bank.assumedHint'])).not.toBeInTheDocument();
  });

  it('two such messages pasted together are two, not four pieces', async () => {
    const second = BANK_SAMPLES.changed.replace('300.000', '70.000').replace('11:05', '12:10');
    const { mock } = await pasteBank(`${BANK_SAMPLES.changed}\n${second}`);
    expect(await screen.findByText(fill(uz['smart.batch.title'], { count: '2' }))).toBeInTheDocument();
    expect(mock.find('POST', /bank-messages\/parse-batch$/)[0]!.response).toMatchObject({
      unrecognized: 0,
      items: [{ amountMinor: 30_000_000, directionAssumed: true }, { amountMinor: 7_000_000, directionAssumed: true }],
    });
  });

  it('a message already recorded: says so and links to it, nothing to save', async () => {
    const { mock } = await pasteBank(BANK_SAMPLES.recorded);
    expect(await screen.findByText(uz['smart.bank.already'])).toBeInTheDocument();
    const draft = mock.find('POST', /bank-messages\/parse$/)[0]!.response as { existingTransactionId: number };
    expect(screen.getByRole('link', { name: uz['smart.openExisting'] })).toHaveAttribute('href', `/tx/${draft.existingTransactionId}`);
    expect(screen.queryByRole('button', { name: uz['common.save'] })).not.toBeInTheDocument();
  });

  it('an unrecognised message: a kind explanation and the manual form, with the text kept', async () => {
    const { user, mock } = await pasteBank(BANK_SAMPLES.unrecognized);
    expect(await screen.findByText(uz['smart.bank.unrecognized'])).toBeInTheDocument();
    expect(await screen.findByLabelText(uz['tx.amount'])).toHaveValue('');
    expect(screen.getByText(BANK_SAMPLES.unrecognized)).toBeInTheDocument();
    await user.click(screen.getByText(uz['smart.bank.showText']));
    await user.click(screen.getByRole('button', { name: uz['smart.bank.editText'] }));
    expect(await screen.findByLabelText(uz['smart.bank.label'])).toHaveValue(BANK_SAMPLES.unrecognized);
    expect(posts(mock)).toHaveLength(0);
  });

  it('the text goes only into the parse request: never a URL, storage or another request', async () => {
    const { user, mock } = await pasteBank(BANK_SAMPLES.known);
    await screen.findByLabelText(uz['tx.amount']);
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(posts(mock)[0]?.status).toBe(201));
    const secret = '3 455 000.00';
    const carrying = mock.requests.filter((r) => JSON.stringify(r.body ?? '').includes(secret) || r.query.toString().includes('455'));
    expect(carrying.map((r) => r.path)).toEqual([expect.stringMatching(/bank-messages\/parse$/)]);
    for (const area of [window.localStorage, window.sessionStorage]) {
      for (let i = 0; i < area.length; i++) expect(area.getItem(area.key(i)!)).not.toContain('KORZINKA CHILONZOR\nKarta');
    }
    expect(window.location.href).not.toContain('Balans');
  });

  it('a viewer gets no smart entry', async () => {
    renderWithApp(<App />, recordingMock({ role: 'viewer' }).fetch, undefined, '/tx/bank');
    expect(await screen.findByText(uz['tx.noAccess'])).toBeInTheDocument();
    expect(screen.queryByLabelText(uz['smart.bank.label'])).not.toBeInTheDocument();
  });

  it('the add screen offers both smart entries', async () => {
    renderWithApp(<App />, recordingMock().fetch, undefined, '/tx/new');
    expect(await screen.findByRole('link', { name: uz['smart.fromBank'] })).toHaveAttribute('href', '/tx/bank');
    expect(screen.getByRole('link', { name: uz['smart.scanReceipt'] })).toHaveAttribute('href', '/tx/receipt');
  });
});

function telegramShell(scanned: string): Shell & { webApp: TelegramWebApp } {
  const back = { isVisible: false, show: () => back, hide: () => back, onClick: () => back, offClick: () => back };
  const webApp = {
    initData: 'x',
    version: '7.0',
    platform: 'android',
    colorScheme: 'light',
    themeParams: {},
    isExpanded: true,
    BackButton: back,
    HapticFeedback: {},
    ready: () => {},
    expand: () => {},
    close: () => {},
    isVersionAtLeast: () => true,
    onEvent: () => {},
    offEvent: () => {},
    openLink: vi.fn(),
    showScanQrPopup: vi.fn((_params: { text?: string }, callback?: (text: string) => boolean | void) => {
      // A shop's own QR first (ignored, the popup stays), then the receipt.
      expect(callback?.('https://example.com/pay')).toBe(false);
      expect(callback?.(scanned)).toBe(true);
    }),
  } as unknown as TelegramWebApp;
  return { kind: 'telegram', webApp, haptic: () => {} };
}

describe('smart entry: a bank message — keys and currencies', () => {
  it.each(['declined', 'otp', 'promo'] as const)('no money moved (%s): unrecognised, nothing drafted', async (sample) => {
    const { mock } = await pasteBank(BANK_SAMPLES[sample]);
    expect(await screen.findByText(uz['smart.bank.unrecognized'])).toBeInTheDocument();
    expect(mock.find('POST', /bank-messages\/parse$/)[0]!.status).toBe(422);
  });

  it('neither time nor balance in the message: the key is random, never "already recorded"', async () => {
    const { mock } = await pasteBank(BANK_SAMPLES.bare);
    await screen.findByLabelText(uz['tx.amount']);
    const first = mock.find('POST', /bank-messages\/parse$/)[0]!.response as { clientId: string; existingTransactionId: number | null };
    expect(first.existingTransactionId).toBeNull();
    expect(first.clientId).not.toBe(bankClientId(BANK_SAMPLES.bare));
  });

  it('a currency none of the accounts has: explained, sent to manual entry, never saved in another currency', async () => {
    const { mock } = await pasteBank(BANK_SAMPLES.foreignCurrency);
    expect(await screen.findByText(uz['smart.noCurrency'].replace('{currency}', 'EUR'))).toBeInTheDocument();
    expect(screen.getByRole('link', { name: uz['smart.receipt.manual'] })).toHaveAttribute('href', '/tx/new?type=expense');
    expect(screen.queryByRole('button', { name: uz['common.save'] })).not.toBeInTheDocument();
    expect(posts(mock)).toHaveLength(0);
  });

  it('only accounts in the message’s currency are offered', async () => {
    await pasteBank(BANK_SAMPLES.known);
    const group = await screen.findByRole('radiogroup', { name: uz['tx.account'] });
    expect(within(group).queryByRole('radio', { name: /Dollar/ })).not.toBeInTheDocument();
  });

  it('409 after editing a bank draft that was already saved: the saved one is shown, no endless "save again"', async () => {
    const user = userEvent.setup();
    const { mock } = await pasteBank(BANK_SAMPLES.newMerchant);
    await user.click(await screen.findByRole('radio', { name: 'Salomatlik' }));
    // The message is saved (say, from another tab) with these values…
    const body = { type: 'expense', amountMinor: 3_850_000, accountId: (mock.find('POST', /bank-messages\/parse$/)[0]!.response as { accountId: number }).accountId, categoryId: 0 };
    const path = mock.find('POST', /bank-messages\/parse$/)[0]!.path.replace('/bank-messages/parse', '/transactions');
    const categories = (mock.find('GET', /\/categories$/).at(-1)!.response as { items: { id: number; name: string }[] }).items;
    body.categoryId = categories.find((c) => c.name === 'Salomatlik')!.id;
    const saved = await mock.fetch(new Request(`http://app.test${path}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ...body, clientId: bankClientId(BANK_SAMPLES.newMerchant) }) }));
    const savedId = ((await saved.json()) as { id: number }).id;
    // …and here the user changes the amount and saves: same key, other values → 409.
    const amount = screen.getByLabelText(uz['tx.amount']);
    await user.clear(amount);
    await user.type(amount, '40000');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    expect(await screen.findByText(uz['smart.bank.conflictRecorded'])).toBeInTheDocument();
    expect(posts(mock).at(-1)!.status).toBe(409);
    expect(screen.getByRole('link', { name: uz['smart.openExisting'] })).toHaveAttribute('href', `/tx/${savedId}`);
    expect(screen.queryByRole('button', { name: uz['common.save'] })).not.toBeInTheDocument();
  });

  it('after a failed attempt, changing the drafted values sends a new request under the form’s own key', async () => {
    const user = userEvent.setup();
    let fail = true;
    const mock = recordingMock({ smartSeed: true });
    const flaky: typeof mock.fetch = async (request) => {
      if (fail && request.method === 'POST' && new URL(request.url).pathname.endsWith('/transactions')) {
        fail = false;
        return jsonResponse(500, { error: { code: 'internal', message: 'x' } });
      }
      return mock.fetch(request);
    };
    renderWithApp(<App />, flaky, undefined, '/tx/bank');
    await user.click(await screen.findByLabelText(uz['smart.bank.label']));
    await user.paste(BANK_SAMPLES.known);
    await user.click(screen.getByRole('button', { name: uz['smart.bank.parse'] }));
    await user.click(await screen.findByRole('button', { name: uz['common.save'] }));
    await screen.findByText(uz['error.generic']);
    const amount = screen.getByLabelText(uz['tx.amount']);
    await user.clear(amount);
    await user.type(amount, '126000');
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(posts(mock).at(-1)?.status).toBe(201));
    expect((posts(mock).at(-1)!.body as { clientId: string }).clientId).not.toBe(bankClientId(BANK_SAMPLES.known));
  });
});

describe('a shared message', () => {
  it('a `text` / `title` in the address bar is dropped on any route, before anything reads it', () => {
    const replaceState = vi.fn();
    stripSensitiveQuery({ pathname: '/history', search: '?title=HUMO&text=Tolov&mock-role=adult', hash: '#x' }, { state: null, replaceState });
    expect(replaceState).toHaveBeenCalledWith(null, '', '/history?mock-role=adult#x');
    const untouched = vi.fn();
    stripSensitiveQuery({ pathname: '/', search: '?mock-role=adult', hash: '' }, { state: null, replaceState: untouched });
    expect(untouched).not.toHaveBeenCalled();
  });

  it('the page takes it from the service worker once, over a message channel', async () => {
    const worker = { postMessage: vi.fn((_m: unknown, [port]: Transferable[]) => (port as MessagePort).postMessage({ text: 'HUMO Tolov: 1 UZS' })) };
    await expect(takeSharedText(worker)).resolves.toBe('HUMO Tolov: 1 UZS');
    expect(worker.postMessage).toHaveBeenCalledWith({ type: 'TAKE_SHARE' }, expect.any(Array));
    await expect(takeSharedText(null)).resolves.toBeNull();
    await expect(takeSharedText({ postMessage: () => {} }, 20)).resolves.toBeNull();
  });

  function withController(text: string | null) {
    const controller = { postMessage: vi.fn((_m: unknown, [port]: Transferable[]) => (port as MessagePort).postMessage({ text })) };
    Object.defineProperty(navigator, 'serviceWorker', { value: { controller }, configurable: true });
    return controller;
  }

  it('arriving from the share sheet: parsed straight away; the flag leaves the address bar', async () => {
    withController(BANK_SAMPLES.known);
    const mock = recordingMock({ smartSeed: true });
    renderWithApp(<App />, mock.fetch, undefined, '/tx/bank?shared=1');
    expect(await screen.findByLabelText(uz['tx.amount'])).toHaveValue('125 000');
    expect(mock.find('POST', /bank-messages\/parse$/)).toHaveLength(1);
    expect(mock.requests.every((r) => !r.query.toString().includes('HUMO'))).toBe(true);
  });

  it('title only (no text): treated the same', async () => {
    withController(BANK_SAMPLES.known); // the worker joins title and text; only a title arrived
    const mock = recordingMock({ smartSeed: true });
    renderWithApp(<App />, mock.fetch, undefined, '/tx/bank?shared=1');
    expect(await screen.findByLabelText(uz['tx.amount'])).toHaveValue('125 000');
  });

  it('nothing shared after all: the paste box', async () => {
    withController(null);
    renderWithApp(<App />, recordingMock().fetch, undefined, '/tx/bank?shared=1');
    expect(await screen.findByLabelText(uz['smart.bank.label'])).toHaveValue('');
  });

  it('a viewer’s shared text is never sent to the parse endpoint', async () => {
    const controller = withController(BANK_SAMPLES.known);
    const mock = recordingMock({ role: 'viewer' });
    renderWithApp(<App />, mock.fetch, undefined, '/tx/bank?shared=1');
    expect(await screen.findByText(uz['tx.noAccess'])).toBeInTheDocument();
    expect(controller.postMessage).not.toHaveBeenCalled();
    expect(mock.find('POST', /bank-messages\/parse$/)).toHaveLength(0);
  });
});

describe('smart entry: a receipt QR code', () => {
  it('inside Telegram: the Mini App scanner → the expense form; the amount is typed by the user', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ smartSeed: true });
    const shell = telegramShell(receiptSample(2));
    renderWithApp(<App />, mock.fetch, shell, '/tx/receipt');
    await user.click(await screen.findByRole('button', { name: uz['smart.receipt.scan'] }));
    expect(shell.webApp.showScanQrPopup).toHaveBeenCalledOnce();
    const amount = await screen.findByLabelText(uz['tx.amount']);
    expect(amount).toHaveValue('');
    expect(screen.queryByRole('radiogroup', { name: uz['tx.type.label'] })).not.toBeInTheDocument();
    // The receipt can be opened to read the amount (the server's link, through Telegram).
    await user.click(screen.getByRole('button', { name: uz['smart.receipt.open'] }));
    expect(shell.webApp.openLink).toHaveBeenCalledWith(receiptSample(2));
    await user.type(amount, '142300');
    await user.click(screen.getByRole('radio', { name: 'Oziq-ovqat' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(posts(mock)[0]?.status).toBe(201));
    expect(posts(mock)[0]!.body).toMatchObject({ type: 'expense', amountMinor: 14_230_000, receiptRef: 'UZ191211501019:11864:20261114121540:309186447523', occurredAt: '2026-11-14T07:15:40.000Z' });
  });

  it('an /epi receipt keeps its kind in the reference', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ smartSeed: true });
    renderWithApp(<App />, mock.fetch, undefined, '/tx/receipt');
    await user.type(await screen.findByLabelText(uz['smart.receipt.link']), receiptSample(3));
    await user.click(screen.getByRole('button', { name: uz['smart.receipt.check'] }));
    await screen.findByLabelText(uz['tx.amount']);
    expect((mock.find('POST', /receipts\/parse$/)[0]!.response as { receiptRef: string; amountMinor: null }).receiptRef).toMatch(/:epi$/);
  });

  it('in a browser without a scanner: pasting the link works; the camera is never asked for', async () => {
    const user = userEvent.setup();
    const getUserMedia = vi.fn();
    Object.defineProperty(navigator, 'mediaDevices', { value: { getUserMedia }, configurable: true });
    const mock = recordingMock({ smartSeed: true });
    renderWithApp(<App />, mock.fetch, undefined, '/tx/receipt');
    expect(await screen.findByText(uz['smart.receipt.noScanner'])).toBeInTheDocument();
    await user.type(screen.getByLabelText(uz['smart.receipt.link']), receiptSample(2));
    await user.click(screen.getByRole('button', { name: uz['smart.receipt.check'] }));
    expect(await screen.findByLabelText(uz['tx.amount'])).toHaveValue('');
    expect(getUserMedia).not.toHaveBeenCalled();
  });

  it.each(['https://evil.ofd.soliq.uz/check?t=A&r=1&c=20261114121540&s=1', 'https://ofd.soliq.uz/other?t=A&r=1&c=20261114121540&s=1', 'http://ofd.soliq.uz/check?t=A&r=1&c=20261114121540&s=1'])(
    'a pasted link that is not a receipt (%s) is never sent',
    async (link) => {
      const user = userEvent.setup();
      const mock = recordingMock();
      renderWithApp(<App />, mock.fetch, undefined, '/tx/receipt');
      await user.type(await screen.findByLabelText(uz['smart.receipt.link']), link);
      await user.click(screen.getByRole('button', { name: uz['smart.receipt.check'] }));
      expect(await screen.findByText(uz['smart.receipt.unrecognized'])).toBeInTheDocument();
      expect(mock.find('POST', /receipts\/parse$/)).toHaveLength(0);
    },
  );

  it('a receipt already recorded: explained, with a link to it', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ smartSeed: true });
    renderWithApp(<App />, mock.fetch, undefined, '/tx/receipt');
    await user.type(await screen.findByLabelText(uz['smart.receipt.link']), receiptSample(1));
    await user.click(screen.getByRole('button', { name: uz['smart.receipt.check'] }));
    expect(await screen.findByText(uz['smart.receipt.duplicate'])).toBeInTheDocument();
    const draft = mock.find('POST', /receipts\/parse$/)[0]!.response as { existingTransactionId: number };
    expect(screen.getByRole('link', { name: uz['smart.openExisting'] })).toHaveAttribute('href', `/tx/${draft.existingTransactionId}`);
    expect(screen.queryByRole('button', { name: uz['common.save'] })).not.toBeInTheDocument();
  });

  it('recorded meanwhile (409 duplicate_receipt on save): explained, with the link', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ smartSeed: true });
    renderWithApp(<App />, mock.fetch, undefined, '/tx/receipt');
    await user.type(await screen.findByLabelText(uz['smart.receipt.link']), receiptSample(3));
    await user.click(screen.getByRole('button', { name: uz['smart.receipt.check'] }));
    const amount = await screen.findByLabelText(uz['tx.amount']);
    const parsePath = mock.find('POST', /receipts\/parse$/)[0]!.path;
    const draft = mock.find('POST', /receipts\/parse$/)[0]!.response as { receiptRef: string };
    const accounts = (mock.find('GET', /\/accounts$/).at(-1)!.response as { items: { id: number }[] }).items;
    const categories = (mock.find('GET', /\/categories$/).at(-1)!.response as { items: { id: number; kind: string }[] }).items;
    await mock.fetch(
      new Request(`http://app.test${parsePath.replace('/receipts/parse', '/transactions')}`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ type: 'expense', amountMinor: 2_700_000, accountId: accounts[0]!.id, categoryId: categories.find((c) => c.kind === 'expense')!.id, receiptRef: draft.receiptRef }),
      }),
    );
    await user.type(amount, '27000');
    await user.click(screen.getByRole('radio', { name: 'Oziq-ovqat' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    expect(await screen.findByText(uz['tx.err.duplicateReceipt'])).toBeInTheDocument();
    expect(posts(mock).at(-1)!.status).toBe(409);
    expect(screen.getByRole('link', { name: uz['smart.openExisting'] })).toHaveAttribute('href', expect.stringMatching(/^\/tx\/\d+$/));
  });

  it('a transaction with a receipt opens the server’s link, safely — never one built from the amount', async () => {
    const mock = recordingMock({ smartSeed: true });
    const me = (await (await mock.fetch(new Request('http://app.test/api/v1/me'))).json()) as { households: { id: number }[] };
    const hid = me.households[0]!.id;
    const list = (await (await mock.fetch(new Request(`http://app.test/api/v1/households/${hid}/transactions?limit=100&q=Korzinka`))).json()) as { items: { id: number; receiptUrl: string | null }[] };
    const tx = list.items.find((t) => t.receiptUrl)!;
    renderWithApp(<App />, mock.fetch, undefined, `/tx/${tx.id}`);
    const link = await screen.findByRole('link', { name: uz['tx.openReceipt'] });
    expect(link).toHaveAttribute('href', receiptSample(1));
    expect(link).toHaveAttribute('target', '_blank');
    expect(link).toHaveAttribute('rel', 'noopener noreferrer');
  });
});

describe('smart entry: PDF receipt and cashback', () => {
  it('uploads a synthetic PDF, pre-fills cashback wallet, detects exact & soft duplicates, and handles oversized/unreadable files', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ smartSeed: true });
    const me = (await (await mock.fetch(new Request('http://app.test/api/v1/me'))).json()) as { households: { id: number }[] };
    const hid = me.households[0]!.id;
    const cbRes = await mock.fetch(
      new Request(`http://app.test/api/v1/households/${hid}/accounts`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: 'Keshbek hamyoni', type: 'ewallet', currency: 'UZS', openingBalanceMinor: 0 }),
      }),
    );
    const cbWallet = (await cbRes.json()) as { id: number };

    // 1. Oversized PDF (> 2 MiB) is refused locally without calling parse-pdf.
    const { unmount } = renderWithApp(<App />, mock.fetch, undefined, '/tx/bank');
    const fileInput1 = (await screen.findByRole('button', { name: uz['smart.bank.uploadPdf'] })).previousElementSibling as HTMLInputElement;
    const hugeFile = new File([new ArrayBuffer(2 * 1024 * 1024 + 1)], 'huge.pdf', { type: 'application/pdf' });
    await user.upload(fileInput1, hugeFile);
    expect(await screen.findByText(uz['smart.bank.pdfTooLarge'])).toBeInTheDocument();
    expect(mock.find('POST', /bank-messages\/parse-pdf$/)).toHaveLength(0);

    // 2. Valid synthetic PDF parses amount, cashback, and auto-selects cashback wallet.
    const pdf1 = buildSyntheticPdf([
      'Karta: *4417',
      'Sotuvchi: Synth Shop',
      "To'lov summasi: 75 000.00 UZS",
      'Keshbek: 1 500.00 UZS',
      'Sana: 14.11.2026 15:20',
      'Tranzaktsiya: synth-web-pdf-1',
    ]);
    await user.upload(fileInput1, new File([pdf1.slice()], 'chek1.pdf', { type: 'application/pdf' }));
    expect(await screen.findByLabelText(uz['tx.amount'])).toHaveValue('75 000');
    expect(screen.getByLabelText(uz['tx.cashback'])).toHaveValue('1 500');
    const cbGroup = screen.getByRole('radiogroup', { name: uz['tx.cashbackAccount'] });
    expect(within(cbGroup).getByRole('radio', { checked: true })).toHaveTextContent('Keshbek hamyoni');
    await user.click(screen.getByRole('radio', { name: 'Oziq-ovqat' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));
    await waitFor(() => expect(posts(mock)[0]?.status).toBe(201));
    expect(posts(mock)[0]!.body).toMatchObject({
      type: 'expense',
      amountMinor: 7_500_000,
      cashbackMinor: 150_000,
      cashbackAccountId: cbWallet.id,
    });
    const createdTxId = (posts(mock)[0]!.response as { id: number }).id;
    unmount();

    // 3. Same PDF again shows AlreadyRecorded.
    const r3 = renderWithApp(<App />, mock.fetch, undefined, '/tx/bank');
    const fileInput2 = (await screen.findByRole('button', { name: uz['smart.bank.uploadPdf'] })).previousElementSibling as HTMLInputElement;
    await user.upload(fileInput2, new File([pdf1.slice()], 'chek1.pdf', { type: 'application/pdf' }));
    expect(await screen.findByText(uz['smart.bank.already'])).toBeInTheDocument();
    expect(screen.getByRole('link', { name: uz['smart.openExisting'] })).toHaveAttribute('href', `/tx/${createdTxId}`);

    // 4. Different reference, same amount & close time => shows soft duplicate warning.
    await user.click(screen.getByRole('button', { name: uz['smart.bank.another'] }));
    const fileInput3 = (await screen.findByRole('button', { name: uz['smart.bank.uploadPdf'] })).previousElementSibling as HTMLInputElement;
    const pdf2 = buildSyntheticPdf([
      'Karta: *4417',
      'Sotuvchi: Synth Shop',
      "To'lov summasi: 75 000.00 UZS",
      'Sana: 14.11.2026 15:23',
      'Tranzaktsiya: synth-web-pdf-2',
    ]);
    await user.upload(fileInput3, new File([pdf2.slice()], 'chek2.pdf', { type: 'application/pdf' }));
    expect(await screen.findByText(uz['smart.bank.possibleDuplicate'])).toBeInTheDocument();
    expect(screen.getByRole('link', { name: uz['smart.openExisting'] })).toHaveAttribute('href', `/tx/${createdTxId}`);
    r3.unmount();

    // 5. Unreadable file triggers manual fallback notice.
    const r4 = renderWithApp(<App />, mock.fetch, undefined, '/tx/bank');
    const fileInput4 = (await screen.findByRole('button', { name: uz['smart.bank.uploadPdf'] })).previousElementSibling as HTMLInputElement;
    await user.upload(fileInput4, new File([new TextEncoder().encode('bad-pdf')], 'bad.pdf', { type: 'application/pdf' }));
    expect(await screen.findByText(uz['smart.bank.pdfUnrecognized'])).toBeInTheDocument();
    r4.unmount();
  });
});
