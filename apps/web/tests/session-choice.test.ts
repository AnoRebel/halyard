// Both sides of a session over a pipe: taking some files, looking into a ZIP
// file, getting the rest later, and declining.
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { buf, concat, randomBytes, utf8 } from "../app/lib/crypto/bytes";
import * as wc from "../app/lib/crypto/webcrypto";
import type { Conn } from "../app/lib/net";
import { buildManifest, receive, serve, type Choose, type Progress } from "../app/lib/session";

/** Two connected ends; sent counts the bytes each wrote. */
function pipe(): [Conn & { sent: number }, Conn & { sent: number }] {
  const end = () => {
    let data = new Uint8Array(0);
    let wake = () => {};
    let eof = false;
    return {
      put: (b: Uint8Array) => ((data = concat(data, b)), wake()),
      end: () => ((eof = true), wake()),
      async read(n: number) {
        while (data.length < n) {
          if (eof) throw new Error("the connection closed");
          await new Promise<void>((r) => (wake = r));
        }
        const out = data.slice(0, n);
        data = data.slice(n);
        return out;
      },
    };
  };
  const [a, b] = [end(), end()];
  const conn = (mine: typeof a, theirs: typeof a) => {
    const c = {
      sent: 0,
      binding: new Uint8Array(32),
      read: (n: number) => mine.read(n),
      write: async (x: Uint8Array) => ((c.sent += x.length), theirs.put(x)),
      close: async () => (mine.end(), theirs.end()),
    };
    return c;
  };
  return [conn(a, b), conn(b, a)];
}

const locked = new Uint8Array(readFileSync(new URL("../../../core/pkg/zipview/testdata/locked/aes256-7z.zip", import.meta.url)));
// The ZIP file with a lot in front of it, so that looking inside needs little of it.
const zip = concat(new Uint8Array(3_700_000).fill(7), locked);

async function run(choose: Choose) {
  const [sender, receiver] = [await wc.newIdentity(), await wc.newIdentity()];
  const files = [
    { path: "trip/a.txt", file: new File(["first"], "a.txt") },
    { path: "trip/b.txt", file: new File(["second"], "b.txt") },
    { path: "trip/photos.zip", file: new File([buf(zip)], "photos.zip") },
  ];
  const m = await buildManifest(sender, [receiver.publicKey], { files });
  const signed = JSON.stringify(m);
  const sig = await sender.sign(utf8(wc.MANIFEST_SIG_CONTEXT + signed));
  const pairKey = randomBytes(32);
  const [a, b] = pipe();
  const seen: Progress[] = [];
  let partial = 0;
  const served = serve(a, { key: receiver.publicKey, id: "r", pairKey }, m, signed, sig, { files }, randomBytes(32), (p) => seen.push(p), () => partial++).then(
    () => "ended",
    (e: Error) => e.message,
  );
  const got = await receive(b, { key: sender.publicKey, id: "s", pairKey }, null, undefined, choose);
  return { got, served, seen, a, partial: () => partial };
}
const texts = async (fs: { path: string; blob: Blob }[]) => Object.fromEntries(await Promise.all(fs.map(async (f) => [f.path, await f.blob.text()])));

describe("choosing files in the browser", () => {
  it("takes some, from a protected ZIP file too, and the rest later on the same connection", async () => {
    const { got, served, seen, a, partial } = await run(async (o) => {
      expect(o.files().map((f) => [f.path, f.zip])).toEqual([["trip/a.txt", false], ["trip/b.txt", false], ["trip/photos.zip", true]]);
      const inside = await o.inside(2);
      const entry = inside.find((e) => e.path === "a.txt")!;
      const choice = { files: [1], zips: [{ file: 2, entries: [entry.index], password: "wrong" }] };
      await expect(o.check(choice)).rejects.toThrow("wrong password");
      choice.zips[0]!.password = "fungua-hii";
      await o.check(choice);
      return choice;
    });
    expect(await texts(got!.files)).toEqual({ "trip/b.txt": "second", "trip/photos/a.txt": "hello from a locked file\n" });
    expect(got!.left).toBe(2);
    expect(a.sent).toBeLessThan(zip.length); // the ZIP file didn't come whole
    expect(seen.at(-1)!.bytes).toBe(seen.at(-1)!.total);
    await new Promise((r) => setTimeout(r));
    expect(partial()).toBe(1);

    const more = got!.more!;
    expect(more.files().map((f) => f.saved)).toEqual([false, true, false]);
    expect((await more.inside(2)).find((e) => e.path === "a.txt")!.saved).toBe(true);
    const rest = await more.take({ files: [0] });
    expect(await texts(rest.files)).toEqual({ "trip/a.txt": "first" });
    expect(rest.left).toBe(1);
    await rest.more!.close();
    expect(await served).toBe("ended");
  });

  it("ends when everything was taken", async () => {
    const { got, served } = await run(async () => "all");
    expect(got!.files.map((f) => f.size)).toEqual([5, 6, zip.length]);
    expect(got!.more).toBeUndefined();
    expect(await served).toBe("ended");
  });

  it("can decline, before and after a look into a ZIP file", async () => {
    for (const look of [false, true]) {
      const { got, served } = await run(async (o) => (look && (await o.inside(2)), null));
      expect(got).toBeNull();
      expect(await served).toBe("the recipient declined");
    }
  });

  it("two looks at once take turns", async () => {
    const { got } = await run(async (o) => {
      const [x, y] = await Promise.all([o.inside(2), o.inside(2)]);
      expect(x).toEqual(y);
      return { files: [0] };
    });
    expect(got!.files).toHaveLength(1);
  });
});
