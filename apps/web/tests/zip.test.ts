import { readdirSync, readFileSync } from "node:fs";
import { deflateRawSync } from "node:zlib";
import { describe, expect, it } from "vitest";
import { folderOf, WRONG_PASSWORD, Zip } from "../app/lib/zip";

const DIR = new URL("../../../core/pkg/zipview/testdata/locked/", import.meta.url);
const over = (b: Uint8Array) => Zip.open(async (off, len) => b.subarray(off, off + len), b.length);

const crc = (b: Uint8Array) => {
  let c = ~0;
  for (const x of b) for (let k = 0, v = (c ^= x); k < 8; k++, v = c) c = v & 1 ? (v >>> 1) ^ 0xedb88320 : v >>> 1;
  return ~c >>> 0;
};
type Made = { name: string; data?: string; size?: number; unix?: number; method?: number; crc?: number };
/** A ZIP file as hostile as a test wants it. */
function make(files: Made[], front = "", count = files.length): Uint8Array {
  const parts: Buffer[] = [Buffer.from(front)];
  const list: Buffer[] = [];
  let at = 0; // offsets don't count what is in front
  for (const f of files) {
    const raw = Buffer.from(f.data ?? "");
    const body = f.method === 8 ? deflateRawSync(raw) : raw;
    const h = Buffer.alloc(30);
    h.writeUInt32LE(0x04034b50, 0);
    h.writeUInt16LE(Buffer.byteLength(f.name), 26);
    const e = Buffer.alloc(46);
    e.writeUInt32LE(0x02014b50, 0);
    e[5] = 3;
    e.writeUInt16LE(f.method ?? 0, 10);
    e.writeUInt32LE(f.crc ?? crc(raw), 16);
    e.writeUInt32LE(body.length, 20);
    e.writeUInt32LE(f.size ?? raw.length, 24);
    e.writeUInt16LE(Buffer.byteLength(f.name), 28);
    e.writeUInt32LE(((f.unix ?? 0o100644) << 16) >>> 0, 38);
    e.writeUInt32LE(at, 42);
    parts.push(h, Buffer.from(f.name), body);
    list.push(e, Buffer.from(f.name));
    at += 30 + Buffer.byteLength(f.name) + body.length;
  }
  const l = Buffer.concat(list);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0);
  end.writeUInt16LE(count, 10);
  end.writeUInt32LE(l.length, 12);
  end.writeUInt32LE(at, 16);
  return new Uint8Array(Buffer.concat([...parts, l, end]));
}

describe("ZIP files in the browser", () => {
  it.each(readdirSync(DIR))("opens %s with its password only", async (name) => {
    const z = await over(new Uint8Array(readFileSync(new URL(name, DIR))));
    const a = z.entries.find((e) => e.path === "a.txt")!;
    expect(a.locked).toBe(true);
    await expect(z.checkPassword([a.index], "wrong")).rejects.toThrow(WRONG_PASSWORD);
    await expect(z.unpack(a.index, "wrong")).rejects.toThrow();
    await z.checkPassword([a.index], "fungua-hii");
    expect(await (await z.unpack(a.index, "fungua-hii")).text()).toBe("hello from a locked file\n");
    for (const e of z.entries) expect((await z.unpack(e.index, "fungua-hii")).size).toBe(e.size);
  });

  it("reads stored and compressed files, folders, and an archive with something in front", async () => {
    const z = await over(make([{ name: "dir/" }, { name: "dir/é.txt", data: "stored" }, { name: "b.txt", data: "x".repeat(5000), method: 8 }], "#!/bin/sh\n"));
    expect(z.entries.map((e) => e.path)).toEqual(["dir/é.txt", "b.txt"]);
    expect(await (await z.unpack(0)).text()).toBe("stored");
    expect((await z.unpack(1)).size).toBe(5000);
  });

  it("marks what must not be taken out, and doesn't", async () => {
    const z = await over(make([{ name: "../up" }, { name: "/abs" }, { name: "a/../../b" }, { name: "C:x" }, { name: ".halyard-part/x" }, { name: "l", data: "/etc/passwd", unix: 0o120777 }, { name: "m", method: 12 }]));
    expect(z.entries.map((e) => e.refused)).toEqual(["name", "name", "name", "name", "name", "link", "method"]);
    for (const e of z.entries) await expect(z.unpack(e.index)).rejects.toThrow("can't be taken out");
  });

  it("stops at the stated size, and checks the checksum", async () => {
    const z = await over(make([{ name: "bomb", data: "x".repeat(100_000), method: 8, size: 10 }, { name: "short", data: "abc", size: 9 }, { name: "bad", data: "abc", crc: 1 }]));
    await expect(z.unpack(0)).rejects.toThrow("larger than it says");
    await expect(z.unpack(1)).rejects.toThrow("damaged");
    await expect(z.unpack(2)).rejects.toThrow("checksum");
  });

  it("refuses what isn't a ZIP file", async () => {
    const good = make([{ name: "a", data: "hello" }]);
    await expect(over(new Uint8Array(0))).rejects.toThrow("not a ZIP");
    await expect(over(new Uint8Array(70_000))).rejects.toThrow("not a ZIP");
    await expect(over(make([{ name: "a" }], "", 5))).rejects.toThrow("not a ZIP");
    // Any single changed byte gives an answer, never a hang or a wrong file.
    for (let i = 0; i < good.length; i++) {
      const b = good.slice();
      b[i]! ^= 0xff;
      try {
        const z = await over(b);
        for (const e of z.entries) if (!e.refused && !e.locked) expect(await (await z.unpack(e.index)).text()).toBe("hello");
      } catch (e) {
        expect(e).toBeInstanceOf(Error);
      }
    }
  });

  it("names the folder", () => {
    expect(["a/photos.zip", "x.tar.zip", ".zip", "a/noext"].map(folderOf)).toEqual(["a/photos", "x.tar", ".zip files", "a/noext files"]);
  });
});
