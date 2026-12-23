import { describe, expect, it } from 'vitest';
import { initialLayout } from '../statement/layout';
import { isLive, parseStatement } from '../statement/rows';
import { MAX_CHAT_BYTES, MAX_FILE_BYTES, MAX_TABLE_ROWS, readTableFile, type ReadTableResult, type TableSheet } from './readTable';
import { CHAT_HEADER, plainNumber, readChatMessage } from './telegram';

/**
 * A bank bot's chat exported from Telegram Desktop. The shapes are the HUMO Card bot's own; every
 * card, shop, amount, balance and date here is invented.
 */
const message = (o: { title?: string; sign?: string; amount?: string; shop?: string; card?: string; when?: string; balance?: string } = {}) =>
  [
    `💸 ${o.title ?? "To'lov"}`,
    `${o.sign ?? '➖'} ${o.amount ?? '55.000,00 UZS'}`,
    `📍 ${o.shop ?? 'CLICK KOMMUNAL>TASHK'}`,
    `💳 HUMOCARD *${o.card ?? '1234'}`,
    `🕒 ${o.when ?? '09:32 26.11.2026'}`,
    `💰 ${o.balance ?? '1.426.851,28 UZS'}`,
  ].join('\n');

const chat = (texts: unknown[], extra: Record<string, unknown> = {}) => ({
  name: 'HUMO Card',
  type: 'bot_chat',
  id: 1,
  messages: texts.map((text, i) => ({ id: i + 1, type: 'message', date: '2026-11-26T09:32:05', date_unixtime: '1795667525', from: 'HUMO Card', text, text_entities: [] })),
  ...extra,
});

const file = (content: unknown, name = 'result.json') => new File([typeof content === 'string' ? content : JSON.stringify(content)], name);

async function sheetsOf(texts: unknown[]): Promise<TableSheet[]> {
  const read = await readTableFile(file(chat(texts)));
  if (!read.ok) throw new Error(read.error);
  expect(read.kind).toBe('chat');
  return read.sheets;
}

const cells = (text: string) => {
  const op = readChatMessage(text);
  return typeof op === 'string' ? op : op.cells;
};

describe('one message', () => {
  it.each<[string, string, string[]]>([
    ['a payment', message(), ['2026-11-26', '09:32', '-55000.00', 'UZS', '1426851.28', 'CLICK KOMMUNAL>TASHK']],
    [
      'money in',
      message({ title: 'Amaliyot', sign: '➕', amount: '500.000,00 UZS', shop: 'BRB P2P UZCARDDAN HUMO', when: '20:05 26.11.2026', balance: '1.811.276,28 UZS' }),
      ['2026-11-26', '20:05', '500000.00', 'UZS', '1811276.28', 'BRB P2P UZCARDDAN HUMO'],
    ],
    ['a small sum, another clock face', message({ amount: '500,00 UZS' }).replace('🕒', '🕓'), ['2026-11-26', '09:32', '-500.00', 'UZS', '1426851.28', 'CLICK KOMMUNAL>TASHK']],
    [
      'fields sharing a line, spaces and a dot',
      '💸 Oplata ➖ 45 000.00 UZS\n📍 KORZINKA CHILONZOR\n💳 HUMOCARD *1234\n🕓 14:32 15.11.2026\n💰 1 234 567.89 UZS',
      ['2026-11-15', '14:32', '-45000.00', 'UZS', '1234567.89', 'KORZINKA CHILONZOR'],
    ],
    ['no merchant: the title is the note', '🎉 Popolnenie ➕ 500 000,00 UZS\n💳 HUMOCARD *9876\n🕓 09:05 01.11.2026\n💰 612 345,10 UZS', ['2026-11-01', '09:05', '500000.00', 'UZS', '612345.10', 'Popolnenie']],
    ['emoji with a variation selector, non-breaking spaces', message({ amount: '55\u00a0000,00\u00a0UZS' }).replace('➖', '➖\ufe0f'), ['2026-11-26', '09:32', '-55000.00', 'UZS', '1426851.28', 'CLICK KOMMUNAL>TASHK']],
    ['a balance below zero', message({ balance: '-1.500,50 UZS' }), ['2026-11-26', '09:32', '-55000.00', 'UZS', '-1500.50', 'CLICK KOMMUNAL>TASHK']],
    ['a balance in another currency tells nothing', message({ amount: '12,50 USD', balance: '1.426.851,28 UZS' }), ['2026-11-26', '09:32', '-12.50', 'USD', '', 'CLICK KOMMUNAL>TASHK']],
    ['no balance', message().split('\n').slice(0, 5).join('\n'), ['2026-11-26', '09:32', '-55000.00', 'UZS', '', 'CLICK KOMMUNAL>TASHK']],
    ['no time: the cells stay empty, not guessed', message().replace(/🕒.*\n/u, ''), ['', '', '-55000.00', 'UZS', '1426851.28', 'CLICK KOMMUNAL>TASHK']],
    ['an unreadable balance stays as written', message({ balance: 'yashirin' }), ['2026-11-26', '09:32', '-55000.00', 'UZS', 'yashirin', 'CLICK KOMMUNAL>TASHK']],
  ])('%s', (_, text, want) => {
    expect(cells(text)).toEqual(want);
  });

  it.each<[string, string, 'other' | 'unread']>([
    ['the balance list', '🔷 HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI *8015\n💵 301\'150.01 UZS\n\n🔷 HUMOCARD *4417\n💵 50\'776.28 UZS', 'other'],
    ['a blocked card', "💳 HUMOCARD *2345\n\n🔒 Sizning kartangiz bank tomonidan bloklangan.", 'other'],
    ['a declined payment', `${message()}\n❌ Mablagʻ yetarli emas`, 'other'],
    ['a declined payment (ru)', `Отклонено\n${message()}`, 'other'],
    ['a command', '/start', 'other'],
    ['a sign as a bullet', '➕ Yangi karta qoʻshish\n➖ Kartani oʻchirish', 'other'],
    ['nothing', '', 'other'],
    ['an operation in another shape', 'Oplata 45 000.00 UZS, KORZINKA, karta *1234, 14:32 15.11.2026', 'unread'],
    ['two amounts', message().replace('📍', '➖ 1.000,00 UZS\n📍'), 'unread'],
  ])('no row: %s', (_, text, want) => {
    expect(readChatMessage(text)).toBe(want);
  });

  it('reads numbers by their last separator, never through a float', () => {
    const cases = { '1.426.851,28': '1426851.28', "301'150.01": '301150.01', '1,234,567.8': '1234567.8', '11.000.000': '11000000', '1.426': '1426', '500': '500', '9 007 199 254 740 993,01': '9007199254740993.01' };
    for (const [text, want] of Object.entries(cases)) expect(plainNumber(text), text).toBe(want);
  });
});

describe('a chat', () => {
  it('makes a sheet per card, the busiest first, each by the operations’ own time', async () => {
    const sheets = await sheetsOf([
      message({ when: '10:00 02.11.2026', shop: 'IKKINCHI' }),
      message({ card: '5678', shop: 'BOSHQA KARTA' }),
      message({ when: '09:00 01.11.2026', shop: 'BIRINCHI' }),
      '/start',
      message({ when: '10:00 02.11.2026', shop: 'UCHINCHI' }),
      'Oplata\n45 000.00 UZS,  karta *1234',
    ]);
    const unread = ['2026-11-26 09:32 · Oplata 45 000.00 UZS, karta *1234'];
    expect(sheets.map((s) => [s.name, s.chat, s.truncated])).toEqual([
      ['*1234', { card: '1234', unread, other: 1 }, false],
      ['*5678', { card: '5678', unread, other: 1 }, false],
    ]);
    expect(sheets[0]!.rows[0]).toEqual(CHAT_HEADER);
    expect(sheets[0]!.rows.slice(1).map((r) => r[5])).toEqual(['BIRINCHI', 'IKKINCHI', 'UCHINCHI']);
    expect(sheets[0]!.lines).toEqual([1, 2, 3, 4]);
  });

  it('reads a text exported in pieces (links, bold, custom emoji) and skips service lines', async () => {
    const text = [{ type: 'custom_emoji', text: '💸', document_id: 'x' }, " To'lov\n➖ ", { type: 'bold', text: '55.000,00 UZS' }, '\n📍 ', { type: 'link', text: 'CLICK.UZ' }, '\n💳 HUMOCARD *1234\n🕒 09:32 26.11.2026\n💰 1.426.851,28 UZS'];
    const read = await readTableFile(file(chat([], { messages: [{ id: 1, type: 'service', action: 'create', text: message() }, { id: 2, type: 'message', text }, null, 'x'] })));
    expect(read).toEqual({
      ok: true,
      kind: 'chat',
      sheets: [{ name: '*1234', rows: [CHAT_HEADER, ['2026-11-26', '09:32', '-55000.00', 'UZS', '1426851.28', 'CLICK.UZ']], lines: [1, 2], truncated: false, chat: { card: '1234', unread: [], other: 0 } }],
    });
  });

  it('a row without a time stays where it came', async () => {
    const [sheet] = await sheetsOf([message({ shop: 'A' }), message({ shop: 'B' }).replace(/🕒.*\n/u, ''), message({ shop: 'C', when: '10:00 27.11.2026' })]);
    expect(sheet!.rows.slice(1).map((r) => r[5])).toEqual(['A', 'B', 'C']);
  });

  it('is read by the statement’s own rules without a choice to make', async () => {
    const [sheet] = await sheetsOf([
      message({ amount: '50.000,00 UZS', balance: '950.000,00 UZS', when: '09:00 01.11.2026', shop: 'NON' }),
      message({ sign: '➕', amount: '100.000,00 UZS', balance: '1.050.000,00 UZS', when: '09:00 01.11.2026', shop: 'MAOSH' }),
      message({ amount: '7,00 USD', when: '09:00 02.11.2026', shop: 'CHET EL' }),
    ]);
    const layout = initialLayout(sheet!.rows);
    expect(layout).toEqual({ headerRow: 0, mapping: ['date', 'time', 'amount', 'currency', 'balance', 'note'] });
    const parsed = parseStatement(
      sheet!.rows,
      { ...layout, dayOrder: null, sign: 'negativeExpense', edits: new Map(), excluded: new Set(), flipped: new Set(), typeWords: new Map() },
      { currency: 'UZS', timezone: 'Asia/Tashkent', now: new Date('2026-12-01T00:00:00Z') },
    );
    expect(parsed.order).toBe('asc');
    expect(parsed.notData).toEqual([]);
    expect(parsed.rows.map((r) => [r.at === null ? null : new Date(r.at).toISOString(), r.delta, r.balance, r.note, isLive(r), r.errors])).toEqual([
      ['2026-11-01T04:00:00.000Z', -5_000_000n, 95_000_000n, 'NON', true, {}],
      ['2026-11-01T04:00:01.000Z', 10_000_000n, 105_000_000n, 'MAOSH', true, {}],
      // Another currency than the account's: an error to look at, never an amount taken as soʻm.
      ['2026-11-02T04:00:00.000Z', -700n, null, 'CHET EL', false, { currency: 'currency' }],
    ]);
  });

  it('cuts at the row limit and says so', async () => {
    const [sheet] = await sheetsOf(Array.from({ length: MAX_TABLE_ROWS + 5 }, () => message()));
    expect(sheet!.rows).toHaveLength(MAX_TABLE_ROWS);
    expect(sheet!.truncated).toBe(true);
  });
});

describe('what is not a bank bot’s chat', () => {
  const error = async (f: File): Promise<unknown> => {
    const read: ReadTableResult = await readTableFile(f);
    return read.ok ? read.kind : read.error;
  };

  it('names what is wrong', async () => {
    expect(await error(file({ about: 'x', chats: { list: [] } }))).toBe('not_chat');
    expect(await error(file({ messages: 'x' }))).toBe('not_chat');
    expect(await error(file(chat(['salom', '/start'])))).toBe('chat_empty');
    expect(await error(file(chat([])))).toBe('chat_empty');
    expect(await error(file('{"messages": ['))).toBe('corrupt');
    expect(await error(file('\ufeff \n{"messages": []}'))).toBe('chat_empty');
    expect(await error(file('<!DOCTYPE html>\n<html><head><title>Exported Data</title></head><body><div class="page_wrap"></div></body></html>', 'messages.html'))).toBe('chat_html');
  });

  it('lets a chat be larger than a table, up to its own limit', async () => {
    const pad = (bytes: number) => ' '.repeat(bytes);
    const big = JSON.stringify(chat([message()], { padding: pad(MAX_FILE_BYTES) }));
    expect(await error(file(big))).toBe('chat');
    expect(await error(file(`sana;summa\n${pad(MAX_FILE_BYTES)}`, 'a.csv'))).toBe('too_large');
    const over = new File(['{', new Uint8Array(MAX_CHAT_BYTES)], 'result.json');
    expect(await error(over)).toBe('chat_large');
  });
});
