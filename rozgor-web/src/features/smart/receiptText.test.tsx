import { beforeEach, describe, expect, it } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { App } from '../../app/App';
import { receiptSample } from '../../api/mockSmart';
import { uz } from '../../i18n/uz';
import { recordingMock, renderWithApp } from '../../test/render';
import { parseReceiptMoney, parseSoliqReceiptText } from './receiptText';

beforeEach(() => {
  window.localStorage.clear();
  window.sessionStorage.clear();
});

const DRAFT = {
  receiptRef: 'UZ170703100597:2421:20261024112936:514343190161',
  occurredAt: '2026-10-24T06:29:36Z',
};

describe('parseReceiptMoney', () => {
  it('parses comma-thousands, space-thousands, and European formats into tiyin', () => {
    expect(parseReceiptMoney('9,000.00')).toBe(900_000);
    expect(parseReceiptMoney('964.29')).toBe(96_429);
    expect(parseReceiptMoney('1 250 000,50')).toBe(125_000_050);
    expect(parseReceiptMoney('0.00')).toBe(0);
    expect(parseReceiptMoney('0')).toBe(0);
    expect(parseReceiptMoney('45 000 UZS')).toBe(4_500_000);
    expect(parseReceiptMoney('abc')).toBeNull();
  });
});

describe('parseSoliqReceiptText', () => {
  it('parses a full expanded Soliq OFD receipt copied from the browser', () => {
    const copied = `SOLIQ
mobile ilovasi
Yuklab olish

Savdo cheki/Sotuv
"BARAKA SERVIS" MCHJ
Toshkent shahar, Chilonzor tumani
UZ170703100597
Chek raqami: 2421
Onlayn NKM nomi: PAX A-930
SN: 1234567890
24.10.2026 11:29:36
Soddalashtirilgan

Nomi\tSoni\tNarxi
Avtoturargoh xizmati\t1\t9,000.00
QQS qiymati\t964.29
QQS foizi\t12 %
Chegirma/Boshqa\t0/0
Shtrix kodi
MXIK kodi\t10199001007000000
MXIK nomi\tAvtoturargoh xizmatlari
O'lchov birligi\tсоат
Markirovka kodi
Komitent STIR/JSHSHIR\t0
Naqd pul\t0.00
Bank kartalari\t9,000.00
Bank kartasi turi\tShaxsiy
To'lov turi\tBank kartasi
RRN kodi\t123456789012
Jami to'lov\t9,000.00
Umumiy QQS qiymati\t964.29`;

    const res = parseSoliqReceiptText(copied, DRAFT);
    expect(res.ok).toBe(true);
    if (!res.ok) return;
    expect(res.paymentMethod).toBe('card');
    expect(res.content.totalMinor).toBe(900_000);
    expect(res.content.merchant).toBe('"BARAKA SERVIS" MCHJ');
    expect(res.content.vatMinor).toBe(96_429);
    expect(res.content.items).toHaveLength(1);
    expect(res.content.items[0]).toMatchObject({
      position: 1,
      name: 'Avtoturargoh xizmati',
      quantity: 1,
      unit: 'соат',
      unitPriceMinor: 900_000,
      totalMinor: 900_000,
      discountMinor: 0,
      vatMinor: 96_429,
      vatPercent: 12,
      productCode: '10199001007000000',
      barcode: null,
    });
  });

  it('parses multi-item stacked (mobile) Soliq receipt with cash payment and discount', () => {
    const copied = `Savdo cheki/Sotuv
SUPERMARKET NAMUNA
Nomi
Soni
Narxi
Non issiq
2
8,000.00
O'lchov birligi
dona
Sut 1L
1
12,000.00
Chegirma/Boshqa
1,000.00/0
Naqd pul
19,000.00
Bank kartalari
0.00
Jami to'lov
19,000.00`;

    const res = parseSoliqReceiptText(copied, DRAFT);
    expect(res.ok).toBe(true);
    if (!res.ok) return;
    expect(res.paymentMethod).toBe('cash');
    expect(res.content.totalMinor).toBe(19_000_00);
    expect(res.content.items).toHaveLength(2);
    expect(res.content.items[0]).toMatchObject({ name: 'Non issiq', quantity: 2, unit: 'dona', totalMinor: 800_000, unitPriceMinor: 400_000 });
    expect(res.content.items[1]).toMatchObject({ name: 'Sut 1L', quantity: 1, discountMinor: 100_000, totalMinor: 1_100_000 });
  });

  it('rejects a receipt copied from a different terminal or receipt number', () => {
    const other = `Savdo cheki/Sotuv
BOSHQA DO'KON
UZ999999999999
Chek raqami: 9999
Jami to'lov\t50,000.00`;
    expect(parseSoliqReceiptText(other, DRAFT)).toEqual({ ok: false, reason: 'mismatch' });
  });

  it('rejects refund receipts and unrecognized text', () => {
    const refund = `Qaytarish cheki
BOSHQA DO'KON
Jami to'lov\t50,000.00`;
    expect(parseSoliqReceiptText(refund, DRAFT)).toEqual({ ok: false, reason: 'refund' });
    expect(parseSoliqReceiptText('Salom dunyo', DRAFT)).toEqual({ ok: false, reason: 'unrecognized' });
  });
});

describe('ReceiptEntryScreen: paste copied Soliq receipt page', () => {
  it('prefills amount, merchant, card account, and receipt items on paste and saves them', async () => {
    const user = userEvent.setup();
    const mock = recordingMock({});
    renderWithApp(<App />, mock.fetch, undefined, '/tx/receipt');

    // Step 1: paste QR link
    const linkInput = await screen.findByLabelText(uz['smart.receipt.link']);
    await user.click(linkInput);
    await user.paste(receiptSample(2));
    await user.click(screen.getByRole('button', { name: uz['smart.receipt.check'] }));

    // Step 2: open manual paste box and paste copied Soliq receipt text
    const pasteArea = await screen.findByLabelText(uz['smart.receipt.pasteFromPage']);
    const copied = `Savdo cheki/Sotuv
"BARAKA SERVIS" MCHJ
UZ191211501019
Chek raqami: 11864
Nomi\tSoni\tNarxi
Avtoturargoh xizmati\t1\t9,000.00
QQS qiymati\t964.29
QQS foizi\t12 %
MXIK kodi\t10199001007000000
O'lchov birligi\tсоат
Naqd pul\t0.00
Bank kartalari\t9,000.00
Jami to'lov\t9,000.00
Umumiy QQS qiymati\t964.29`;
    await user.click(pasteArea);
    await user.paste(copied);

    // Prefilled immediately!
    expect(await screen.findByLabelText(uz['tx.amount'])).toHaveValue('9 000');
    expect(screen.getByLabelText(uz['tx.note'])).toHaveValue('"BARAKA SERVIS" MCHJ');
    expect(screen.getByText('Avtoturargoh xizmati')).toBeInTheDocument();

    // Pick a category and save
    await user.click(screen.getByRole('radio', { name: 'Transport' }));
    await user.click(screen.getByRole('button', { name: uz['common.save'] }));

    await waitFor(() => expect(mock.find('POST', /\/transactions$/)).toHaveLength(1));
    const txBody = mock.find('POST', /\/transactions$/)[0]!.body as Record<string, unknown>;
    expect(txBody.amountMinor).toBe(900_000);
    expect(txBody.note).toBe('"BARAKA SERVIS" MCHJ');
    expect(txBody.receiptItems).toEqual([
      expect.objectContaining({
        name: 'Avtoturargoh xizmati',
        quantity: 1,
        unit: 'соат',
        totalMinor: 900_000,
        vatMinor: 96_429,
        vatPercent: 12,
        productCode: '10199001007000000',
      }),
    ]);
  });
});
