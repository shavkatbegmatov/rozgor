import { beforeEach, describe, expect, it } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { uz } from '../../i18n/uz';
import { recordingMock, renderWithApp } from '../../test/render';
import { detectBankPasteMode, suggestCardAccountName } from './model';

beforeEach(() => {
  window.localStorage.clear();
  window.sessionStorage.clear();
});

describe('HUMO smart helpers', () => {
  it('detects balances, batch, and single bank pastes accurately', () => {
    const balances = "🔹 HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI *1234\n💵 1'311'276.28 UZS\n\n🔹 HUMOCARD MY BANK *5678\n💵 13'216.89 UZS";
    expect(detectBankPasteMode(balances)).toBe('balances');

    const batch =
      "HUMO Card, [26.11.2026 09:32]\n💸 To'lov\n➖ 55.000,00 UZS\n📍 CLICK KOMMUNAL>TASHK\n💳 HUMOCARD *1234\n🕒 09:32 26.11.2026\n💰 1.426.851,28 UZS\n\n" +
      "HUMO Card, [26.11.2026 19:46]\n💸 Amaliyot\n➖ 100.500,00 UZS\n📍 BRB P2P HUMODAN HUMO\n💳 HUMOCARD *1234\n🕒 19:46 26.11.2026\n💰 1.311.276,28 UZS";
    expect(detectBankPasteMode(batch)).toBe('batch');

    const single = "💸 To'lov\n➖ 19.000,00 UZS\n📍 CLICK TEZ QR>Tashken\n💳 HUMOCARD *4417\n🕒 12:26 26.11.2026\n💰 13.216,89 UZS";
    expect(detectBankPasteMode(single)).toBe('single');

    expect(suggestCardAccountName('HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI', '1234')).toBe('Humo *1234');
    expect(suggestCardAccountName(null, '5678')).toBe('Karta *5678');
  });
});

describe('HUMO balance sync, batch queue, and phone ingest UI', () => {
  it('parses HUMO Balans summary: adjusts matched card and creates account for unmatched card', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ smartSeed: true });
    renderWithApp(<App />, mock.fetch, undefined, '/tx/bank');

    const area = await screen.findByLabelText(uz['smart.bank.label']);
    const balMsg =
      "🔹 HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI *4417\n💵 4'000'000.00 UZS\n\n" +
      "🔹 HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI *9876\n💵 13'216.89 UZS";
    await user.click(area);
    await user.paste(balMsg);
    await user.click(screen.getByRole('button', { name: uz['smart.bank.parse'] }));

    expect(await screen.findByText('Humo karta')).toBeInTheDocument();
    expect(screen.getByText('•••• 9876')).toBeInTheDocument();

    // 1-tap adjust matched card *4417
    await user.click(screen.getByRole('button', { name: uz['smart.balance.adjust'] }));
    await waitFor(() => expect(mock.find('POST', /\/accounts\/\d+\/adjust$/)).toHaveLength(1));

    // 1-tap create account for unmatched card *9876
    await user.click(screen.getByRole('button', { name: uz['smart.balance.createAccount'] }));
    await waitFor(() => expect(mock.find('POST', /\/accounts$/)).toHaveLength(1));
  });

  it('parses a batch of HUMO messages and shows P2P badge + hint', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ smartSeed: true });
    renderWithApp(<App />, mock.fetch, undefined, '/tx/bank');

    const area = await screen.findByLabelText(uz['smart.bank.label']);
    const batch =
      "HUMO Card, [26.11.2026 09:32]\n💸 To'lov\n➖ 55.000,00 UZS\n📍 CLICK KOMMUNAL>TASHK\n💳 HUMOCARD *4417\n🕒 09:32 26.11.2026\n💰 1.426.851,28 UZS\n\n" +
      "HUMO Card, [26.11.2026 19:46]\n💸 Amaliyot\n➖ 100.500,00 UZS\n📍 BRB P2P HUMODAN HUMO\n💳 HUMOCARD *4417\n🕒 19:46 26.11.2026\n💰 1.311.276,28 UZS";
    await user.click(area);
    await user.paste(batch);
    await user.click(screen.getByRole('button', { name: uz['smart.bank.parse'] }));

    expect(await screen.findByText(/CLICK KOMMUNAL>TASHK/)).toBeInTheDocument();
    expect(screen.getByText(uz['smart.batch.p2pBadge'])).toBeInTheDocument();

    // Opening the P2P draft shows the P2P transfer hint notice
    await user.click(screen.getByText(/BRB P2P HUMODAN HUMO/));
    expect(await screen.findByText(uz['smart.bank.p2pHint'])).toBeInTheDocument();
  });

  it('marks a message whose expense was typed by hand later that day, but not the bank’s other operation', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({ smartSeed: true });
    const get = async (path: string): Promise<unknown> => (await mock.fetch(new Request(`http://app.test/api/v1${path}`))).json();
    const hid = ((await get('/me')) as { households: { id: number }[] }).households[0]!.id;
    const card = ((await get(`/households/${hid}/accounts`)) as { items: { id: number; cardLast4: string | null }[] }).items.find((a) => a.cardLast4 === '4417')!;
    const food = ((await get(`/households/${hid}/categories`)) as { items: { id: number; systemKey: string | null }[] }).items.find((c) => c.systemKey === 'food')!;
    const record = async (body: object) => {
      const res = await mock.fetch(
        new Request(`http://app.test/api/v1/households/${hid}/transactions`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ type: 'expense', accountId: card.id, categoryId: food.id, ...body }),
        }),
      );
      expect(res.status).toBe(201);
    };
    await record({ amountMinor: 5_500_000, occurredAt: '2026-11-26T15:00:00Z' });
    await record({ amountMinor: 10_050_000, occurredAt: '2026-11-26T09:00:00Z', statedBalanceMinor: 1, statedBalanceSource: 'bank' });

    renderWithApp(<App />, mock.fetch, undefined, '/tx/bank');
    await user.click(await screen.findByLabelText(uz['smart.bank.label']));
    await user.paste(
      "💸 To'lov\n➖ 55.000,00 UZS\n📍 CLICK KOMMUNAL>TASHK\n💳 HUMOCARD *4417\n🕒 09:32 26.11.2026\n💰 1.426.851,28 UZS\n\n" +
        '💸 Amaliyot\n➖ 100.500,00 UZS\n📍 BRB P2P HUMODAN HUMO\n💳 HUMOCARD *4417\n🕒 19:46 26.11.2026\n💰 1.311.276,28 UZS',
    );
    await user.click(screen.getByRole('button', { name: uz['smart.bank.parse'] }));

    const badge = await screen.findByText(uz['smart.batch.similar']);
    expect(badge.closest('button')).toHaveTextContent('CLICK KOMMUNAL>TASHK');
    await user.click(badge);
    expect(await screen.findByText(uz['smart.bank.possibleDuplicate'])).toBeInTheDocument();
    expect(screen.getByRole('link', { name: uz['smart.openExisting'] })).toBeInTheDocument();
  });

  it('creates, displays once, and revokes a phone ingest token', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({});
    renderWithApp(<App />, mock.fetch, undefined, '/settings/ingest');

    const input = await screen.findByLabelText(uz['smart.ingest.label']);
    await user.type(input, 'Android MacroDroid');
    await user.click(screen.getByRole('button', { name: uz['smart.ingest.create'] }));

    expect(await screen.findByText(uz['smart.ingest.createdOnce'])).toBeInTheDocument();
    expect(screen.getByText(/Authorization: Bearer rzi_mock_/)).toBeInTheDocument();
    await user.click(screen.getAllByRole('button', { name: uz['common.close'] })[0]!);

    expect(await screen.findByText('Android MacroDroid')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: uz['smart.ingest.revoke'] }));
    const dialog = await screen.findByRole('alertdialog');
    await user.click(within(dialog).getByRole('button', { name: uz['smart.ingest.revoke'] }));
    await waitFor(() => expect(mock.find('DELETE', /\/ingest-tokens\/\d+$/)).toHaveLength(1));
  });
});
