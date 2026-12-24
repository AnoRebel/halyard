// Lists and unpacks a ZIP file that is only partly there: read() fetches the
// part it is asked for. The rules are core/pkg/zipview's: the archive comes
// from another device, so entries that lead outside their folder and links
// are marked and never unpacked, and none unpacks to more than its stated
// size. Protected entries (the old ZIP encryption and WinZip's AES) are
// decrypted here; the password goes nowhere.
import { ecb } from "@noble/ciphers/aes.js";
import type { ZipEntry } from "@halyard/ui/app/utils/choose-files";
import { buf, equal, utf8 } from "./crypto/bytes";

export type Read = (off: number, len: number) => Promise<Uint8Array>;

export const DAMAGED = "not a ZIP file, or a damaged one";
export const WRONG_PASSWORD = "wrong password for the ZIP file"; // as zipview.ErrPassword
const damaged = (why = "") => new Error(why ? `${DAMAGED}: ${why}` : DAMAGED);

const MAX_LIST = 32 << 20;
const STORE = 0;
const DEFLATE = 8;
const AES = 99;

interface Item {
  flags: number;
  stored: number; // the method field; AES hides the real one
  method: number;
  keyLen: number; // of an AES entry
  time: number;
  crc: number;
  packed: number;
  size: number;
  header: number; // where its local header is
}

const view = (b: Uint8Array) => new DataView(b.buffer, b.byteOffset, b.length);
function u64(d: DataView, o: number): number {
  const n = Number(d.getBigUint64(o, true));
  if (!Number.isSafeInteger(n)) throw damaged();
  return n;
}
function* extras(b: Uint8Array): Generator<[id: number, data: Uint8Array]> {
  const d = view(b);
  for (let o = 0; o + 4 <= b.length; ) {
    const n = d.getUint16(o + 2, true);
    if (o + 4 + n > b.length) return;
    yield [d.getUint16(o, true), b.subarray(o + 4, o + 4 + n)];
    o += 4 + n;
  }
}

// Names without the UTF-8 mark are often UTF-8 anyway; if not, bytes as they are.
function nameOf(b: Uint8Array, flagged: boolean): string {
  let s: string;
  try {
    s = new TextDecoder("utf-8", { fatal: !flagged }).decode(b);
  } catch {
    s = String.fromCharCode(...b);
  }
  return s.replaceAll("\\", "/");
}
// core/pkg/manifest.ValidPath
const safe = (p: string) => p !== "" && !p.includes("\0") && p[1] !== ":" && p.split("/").every((s) => s !== "" && s !== "." && s !== "..") && p.split("/")[0]!.toLowerCase() !== ".halyard-part";

export class Zip {
  private constructor(
    private read: Read,
    private size: number,
    readonly entries: ZipEntry[],
    private items: Item[],
  ) {}

  static async open(read: Read, size: number): Promise<Zip> {
    const part = async (off: number, len: number) => {
      if (off < 0 || len < 0 || off + len > size) throw damaged();
      return read(off, len);
    };
    const tailLen = Math.min(size, 65 << 10);
    const tail = await part(size - tailLen, tailLen);
    const t = view(tail);
    let at = tail.length - 22;
    while (at >= 0 && !(t.getUint32(at, true) === 0x06054b50 && at + 22 + t.getUint16(at + 20, true) <= tail.length)) at--;
    if (at < 0) throw damaged();
    let count = t.getUint16(at + 10, true);
    let listLen = t.getUint32(at + 12, true);
    let listOff = t.getUint32(at + 16, true);
    let end = size - tailLen + at;
    if ((count === 0xffff || listLen === 0xffffffff || listOff === 0xffffffff) && end >= 20) {
      const loc = view(await part(end - 20, 20));
      if (loc.getUint32(0, true) === 0x07064b50) {
        const off = u64(loc, 8);
        const z = view(await part(off, 56));
        if (z.getUint32(0, true) !== 0x06064b50) throw damaged();
        [count, listLen, listOff, end] = [u64(z, 32), u64(z, 40), u64(z, 48), off];
      }
    }
    if (listLen > MAX_LIST) throw new Error("the ZIP file holds too many files to list");
    // Something may be in front of the archive: offsets count from its start.
    const base = end - listLen - listOff;
    if (base < 0) throw damaged();
    const list = await part(listOff + base, listLen);
    const d = view(list);
    const entries: ZipEntry[] = [];
    const items: Item[] = [];
    let seen = 0;
    for (let o = 0; o + 46 <= list.length && d.getUint32(o, true) === 0x02014b50; seen++) {
      const [nameLen, extraLen, noteLen] = [d.getUint16(o + 28, true), d.getUint16(o + 30, true), d.getUint16(o + 32, true)];
      const next = o + 46 + nameLen + extraLen + noteLen;
      if (next > list.length) throw damaged();
      const flags = d.getUint16(o + 8, true);
      const stored = d.getUint16(o + 10, true);
      const it: Item = { flags, stored, method: stored, keyLen: 0, time: d.getUint16(o + 12, true), crc: d.getUint32(o + 16, true), packed: d.getUint32(o + 20, true), size: d.getUint32(o + 24, true), header: d.getUint32(o + 42, true) };
      for (const [id, x] of extras(list.subarray(o + 46 + nameLen, o + 46 + nameLen + extraLen))) {
        const v = view(x);
        if (id === 1) {
          let p = 0;
          const big = (n: number) => {
            if (n !== 0xffffffff) return n;
            if (p + 8 > x.length) throw damaged();
            return u64(v, (p += 8) - 8);
          };
          it.size = big(it.size);
          it.packed = big(it.packed);
          it.header = big(it.header);
        } else if (id === 0x9901 && stored === AES && x.length >= 7 && x[4]! >= 1 && x[4]! <= 3) {
          it.keyLen = 8 + 8 * x[4]!;
          it.method = v.getUint16(5, true);
        }
      }
      it.header += base;
      const path = nameOf(list.subarray(o + 46, o + 46 + nameLen), !!(flags & 0x800)).replace(/^\.\//, "");
      const unix = d.getUint8(o + 5) === 3 || d.getUint8(o + 5) === 19 ? (d.getUint32(o + 38, true) >>> 16) & 0xf000 : 0;
      o = next;
      if (path.endsWith("/") || unix === 0x4000) continue;
      if (it.packed > size) throw damaged();
      const locked = !!(flags & 1);
      const refused = unix && unix !== 0x8000 ? "link" : !safe(path) ? "name" : (it.method !== STORE && it.method !== DEFLATE) || flags & 0x2040 || (stored === AES && !locked) ? "method" : undefined;
      entries.push({ index: items.length, path, size: it.size, ...(locked ? { locked } : {}), ...(refused ? { refused } : {}) });
      items.push(it);
    }
    if (seen !== count) throw damaged();
    return new Zip(part, size, entries, items);
  }

  private async place(i: number): Promise<{ it: Item; off: number }> {
    const it = this.items[i];
    if (!it) throw new Error(`the ZIP file has no file ${i}`);
    if (this.entries[i]!.refused) throw new Error(`"${this.entries[i]!.path}" can't be taken out of the ZIP file`);
    const h = view(await this.read(it.header, 30));
    if (h.getUint32(0, true) !== 0x04034b50) throw damaged();
    return { it, off: it.header + 30 + h.getUint16(26, true) + h.getUint16(28, true) };
  }

  /** The parts of the file that hold the entries, with their headers: to fetch them at once. */
  ranges(entries: readonly number[], headOnly = false): { off: number; len: number }[] {
    return entries.map((i) => {
      const it = this.items[i];
      if (!it) throw new Error(`the ZIP file has no file ${i}`);
      const off = Math.min(it.header, this.size);
      // The header's own length isn't in the list; names and extras fit in this but for odd ones, read later.
      return { off, len: Math.min((headOnly ? headLen(it) : it.packed) + 1024, this.size - off) };
    });
  }

  /** Throws WRONG_PASSWORD if it opens one of the entries wrongly. The old encryption lets 1 in 256 pass; unpack finds those. */
  async checkPassword(entries: readonly number[], password: string): Promise<void> {
    for (const i of entries) {
      if (!this.entries[i]?.locked) continue;
      const { it, off } = await this.place(i);
      await unlock(it, await this.read(off, headLen(it)), password);
    }
  }

  async unpack(i: number, password = ""): Promise<Blob> {
    const { it, off } = await this.place(i);
    const raw = await this.read(off, it.packed);
    const what = `"${this.entries[i]!.path}" in the ZIP file`;
    let data: Uint8Array = raw;
    if (it.flags & 1) data = await (await unlock(it, raw, password))();
    const parts: BlobPart[] = [];
    let [n, crc] = [0, 0xffffffff];
    const take = (b: Uint8Array) => {
      n += b.length;
      if (n > it.size) throw new Error(`${what}: larger than it says`);
      for (let k = 0; k < b.length; k++) crc = CRC[(crc ^ b[k]!) & 0xff]! ^ (crc >>> 8);
      parts.push(buf(b));
    };
    if (it.method === STORE) take(data);
    else {
      const r = new Blob([buf(data)]).stream().pipeThrough(new DecompressionStream("deflate-raw")).getReader();
      try {
        for (let x = await r.read(); !x.done; x = await r.read()) take(x.value);
      } catch (e) {
        await r.cancel().catch(() => {});
        throw e instanceof TypeError ? new Error(`${what}: damaged`, { cause: e }) : e;
      }
    }
    if (n !== it.size) throw new Error(`${what}: damaged, wrong size`);
    // Newer AES entries leave the checksum out: they are authenticated.
    if ((it.stored !== AES || it.crc !== 0) && (crc ^ 0xffffffff) >>> 0 !== it.crc) throw new Error(`${what}: damaged, checksum error`);
    return new Blob(parts);
  }
}

/** Where the files of a ZIP file go (zipview.Folder). */
export function folderOf(path: string): string {
  const cut = path.lastIndexOf("/") + 1;
  const base = path.slice(cut);
  const dot = base.lastIndexOf(".");
  return path.slice(0, cut) + (dot > 0 ? base.slice(0, dot) : `${base} files`);
}

const CRC = Uint32Array.from({ length: 256 }, (_, i) => {
  let c = i;
  for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
  return c;
});

const headLen = (it: Item) => Math.min(it.packed, it.stored === AES ? it.keyLen / 2 + 2 : 12);

/** Checks the password with the data's first bytes; the result decrypts all of raw. */
async function unlock(it: Item, raw: Uint8Array, password: string): Promise<() => Promise<Uint8Array>> {
  const pw = utf8(password);
  if (raw.length < headLen(it) || it.packed < (it.stored === AES ? it.keyLen / 2 + 12 : 12)) throw damaged();
  if (it.stored !== AES) {
    const all = zipCrypto(pw, raw);
    const c = all[11]!;
    if (c !== it.crc >>> 24 && c !== it.time >>> 8) throw new Error(WRONG_PASSWORD);
    return async () => all.subarray(12);
  }
  const { subtle } = globalThis.crypto;
  const salt = it.keyLen / 2;
  const base = await subtle.importKey("raw", buf(pw), "PBKDF2", false, ["deriveBits"]);
  const keys = new Uint8Array(await subtle.deriveBits({ name: "PBKDF2", hash: "SHA-1", salt: buf(raw.subarray(0, salt)), iterations: 1000 }, base, (2 * it.keyLen + 2) * 8));
  if (!equal(keys.subarray(2 * it.keyLen), raw.subarray(salt, salt + 2))) throw new Error(WRONG_PASSWORD);
  return async () => {
    const body = raw.subarray(salt + 2, raw.length - 10);
    const mac = await subtle.importKey("raw", buf(keys.subarray(it.keyLen, 2 * it.keyLen)), { name: "HMAC", hash: "SHA-1" }, false, ["sign"]);
    const sum = new Uint8Array(await subtle.sign("HMAC", mac, buf(body)));
    if (!equal(sum.subarray(0, 10), raw.subarray(raw.length - 10))) throw damaged("it was changed, or the password is wrong");
    // The format's counter is little-endian and starts at 1; the browser's
    // own counter mode is big-endian, so the blocks are encrypted here.
    const cipher = ecb(keys.slice(0, it.keyLen), { disablePadding: true });
    const out = new Uint8Array(body.length);
    const STEP = 1 << 16;
    for (let o = 0; o < body.length; o += STEP) {
      const n = Math.min(STEP, body.length - o);
      const pad = new Uint8Array(Math.ceil(n / 16) * 16);
      const d = view(pad);
      for (let b = 0; b < pad.length; b += 16) d.setBigUint64(b, BigInt((o + b) / 16 + 1), true);
      const ks = cipher.encrypt(pad);
      for (let k = 0; k < n; k++) out[o + k] = body[o + k]! ^ ks[k]!;
    }
    return out;
  };
}

function zipCrypto(password: Uint8Array, data: Uint8Array): Uint8Array {
  let [a, b, c] = [0x12345678, 0x23456789, 0x34567890];
  const update = (x: number) => {
    a = CRC[(a ^ x) & 0xff]! ^ (a >>> 8);
    b = (Math.imul(b + (a & 0xff), 134775813) + 1) | 0;
    c = CRC[(c ^ (b >>> 24)) & 0xff]! ^ (c >>> 8);
  };
  password.forEach(update);
  const out = new Uint8Array(data.length);
  for (let i = 0; i < data.length; i++) {
    const t = (c | 2) & 0xffff;
    out[i] = data[i]! ^ ((Math.imul(t, t ^ 1) >>> 8) & 0xff);
    update(out[i]!);
  }
  return out;
}
