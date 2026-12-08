/**
 * A zip container read in memory, only as far as a spreadsheet needs. Pure apart from the
 * platform's `DecompressionStream`.
 *
 *   directory  End of central directory → central directory; the local header only locates the data.
 *              Zip64, split archives, an encrypted entry and methods other than stored (0) and deflate
 *              (8) are refused as corrupt. Names are matched case-insensitively, `\` read as `/`.
 *   budget     One budget bounds everything inflated from one file: the caller checks the declared
 *              sizes against it before reading, and inflating stops as soon as an entry produces more
 *              than it declared — a header is never trusted. An entry that ends up shorter is corrupt too.
 *   inflate    `DecompressionStream('deflate-raw')`; a browser without it gets `unsupported`.
 */

export type ReadErrorCode = 'corrupt' | 'unsupported';

/** The one error this folder throws; every other failure is treated as `corrupt` by the caller. */
export class ReadError extends Error {
  readonly code: ReadErrorCode;
  constructor(code: ReadErrorCode) {
    super(code);
    this.code = code;
  }
}

export type Bytes = Uint8Array<ArrayBuffer>;

export interface ZipEntry {
  name: string;
  flags: number;
  method: number;
  compressedSize: number;
  size: number;
  offset: number;
}

/** Bytes still allowed to come out of one file. */
export interface Budget {
  left: number;
}

const corrupt = () => new ReadError('corrupt');
const ZIP64 = 0xffffffff;

export const entryKey = (name: string) => name.replace(/\\/g, '/').replace(/^\/+/, '').toLowerCase();

export class Zip {
  readonly entries = new Map<string, ZipEntry>();
  private readonly bytes: Bytes;
  private readonly view: DataView;

  constructor(bytes: Bytes) {
    this.bytes = bytes;
    this.view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
    const v = this.view;
    let eocd = -1;
    for (let i = bytes.length - 22; i >= 0 && i >= bytes.length - 22 - 0xffff; i--) {
      if (v.getUint32(i, true) === 0x06054b50) {
        eocd = i;
        break;
      }
    }
    if (eocd < 0) throw corrupt();
    if (eocd >= 20 && v.getUint32(eocd - 20, true) === 0x07064b50) throw corrupt();
    const count = v.getUint16(eocd + 10, true);
    const size = v.getUint32(eocd + 12, true);
    const start = v.getUint32(eocd + 16, true);
    const split = v.getUint16(eocd + 4, true) !== 0 || v.getUint16(eocd + 6, true) !== 0 || v.getUint16(eocd + 8, true) !== count;
    if (split || count === 0xffff || size === ZIP64 || start === ZIP64 || start + size > eocd) throw corrupt();
    const names = new TextDecoder('utf-8');
    let p = start;
    for (let n = 0; n < count; n++) {
      if (p + 46 > start + size || v.getUint32(p, true) !== 0x02014b50) throw corrupt();
      const nameLength = v.getUint16(p + 28, true);
      const next = p + 46 + nameLength + v.getUint16(p + 30, true) + v.getUint16(p + 32, true);
      if (next > start + size) throw corrupt();
      const entry: ZipEntry = {
        name: names.decode(bytes.subarray(p + 46, p + 46 + nameLength)),
        flags: v.getUint16(p + 8, true),
        method: v.getUint16(p + 10, true),
        compressedSize: v.getUint32(p + 20, true),
        size: v.getUint32(p + 24, true),
        offset: v.getUint32(p + 42, true),
      };
      if (entry.compressedSize === ZIP64 || entry.size === ZIP64 || entry.offset === ZIP64) throw corrupt();
      this.entries.set(entryKey(entry.name), entry);
      p = next;
    }
  }

  get(name: string): ZipEntry | undefined {
    return this.entries.get(entryKey(name));
  }

  /** An entry's content, charged to `budget` (which the caller has checked the declared size against). */
  async read(entry: ZipEntry, budget: Budget): Promise<Bytes> {
    const v = this.view;
    const p = entry.offset;
    if (entry.flags & 1 || entry.size > budget.left || p + 30 > this.bytes.length || v.getUint32(p, true) !== 0x04034b50) throw corrupt();
    const start = p + 30 + v.getUint16(p + 26, true) + v.getUint16(p + 28, true);
    const end = start + entry.compressedSize;
    if (end > this.bytes.length) throw corrupt();
    const data = this.bytes.subarray(start, end);
    let out: Bytes;
    if (entry.method === 0) {
      if (entry.compressedSize !== entry.size) throw corrupt();
      out = data;
    } else if (entry.method === 8) out = await inflate(data, entry.size);
    else throw corrupt();
    budget.left -= entry.size;
    return out;
  }
}

/** Raw deflate → exactly `size` bytes (more or fewer is corrupt; it stops at the first byte too many). */
async function inflate(data: Bytes, size: number): Promise<Bytes> {
  let stream: DecompressionStream;
  try {
    stream = new DecompressionStream('deflate-raw');
  } catch {
    throw new ReadError('unsupported');
  }
  const writer = stream.writable.getWriter();
  writer.write(data).catch(() => undefined);
  writer.close().catch(() => undefined);
  const reader = stream.readable.getReader();
  const out = new Uint8Array(size);
  let n = 0;
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      if (n + value.length > size) throw corrupt();
      out.set(value, n);
      n += value.length;
    }
  } catch {
    reader.cancel().catch(() => undefined);
    throw corrupt();
  }
  if (n !== size) throw corrupt();
  return out;
}
