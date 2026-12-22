import { afterEach, describe, expect, it, vi } from "vitest";
import { fetchDrop, resumeUpload } from "../app/lib/drop";

// A small in-memory origin-private file system.
function fakeOpfs() {
  const files = new Map<string, Uint8Array>();
  const handle = (name: string) => ({
    getFile: async () => new Blob([(files.get(name) ?? new Uint8Array()) as BlobPart]),
    createWritable: async () => ({
      write: async ({ position, data }: { position: number; data: Uint8Array }) => {
        const old = files.get(name) ?? new Uint8Array();
        const next = new Uint8Array(Math.max(old.length, position + data.length));
        next.set(old);
        next.set(data, position);
        files.set(name, next);
      },
      close: async () => {},
    }),
  });
  const dir = {
    getFileHandle: async (name: string, o: { create?: boolean } = {}) => {
      if (!files.has(name)) {
        if (!o.create) throw new DOMException("missing", "NotFoundError");
        files.set(name, new Uint8Array());
      }
      return handle(name);
    },
    removeEntry: async (name: string) => void files.delete(name),
  };
  vi.stubGlobal("navigator", { storage: { getDirectory: async () => dir } });
  return files;
}

const link = `https://h/d/abc#${"A".repeat(43)}`;

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe("link drops", () => {
  it("gives up on an upload the server keeps refusing with a conflict", async () => {
    vi.useFakeTimers();
    const files = fakeOpfs();
    files.set("up", new Uint8Array(10));
    let patches = 0;
    vi.stubGlobal("fetch", async (_u: string, init: RequestInit) => {
      if (init.method === "HEAD") return new Response(null, { status: 200, headers: { "Upload-Offset": "0" } });
      patches++;
      return new Response(null, { status: 409 });
    });
    const p = { url: "https://h/u", token: "t", link, file: "up", size: 10, expires: new Date(Date.now() + 60_000).toISOString() };
    const done = resumeUpload(() => {}, p);
    const failed = expect(done).rejects.toThrow(/offset/);
    await vi.runAllTimersAsync();
    await failed;
    expect(patches).toBe(6);
  });

  it("says so plainly where the browser cannot store drops", async () => {
    vi.stubGlobal("navigator", { storage: { getDirectory: async () => Promise.reject(new DOMException("blocked", "SecurityError")) } });
    await expect(fetchDrop(link, () => {})).rejects.toThrow(/cannot store drops/);
  });

  it("forgets a damaged download, so a retry starts over", async () => {
    const files = fakeOpfs();
    vi.stubGlobal("fetch", async () => new Response(new Uint8Array(32), { status: 200, headers: { "Content-Length": "32" } }));
    await expect(fetchDrop(link, () => {})).rejects.toThrow();
    expect(files.has("drop-down-abc")).toBe(false);
  });

  it("keeps a download that stopped short, to resume it", async () => {
    const files = fakeOpfs();
    const start = new TextEncoder().encode("HLYDROP1");
    vi.stubGlobal("fetch", async () => new Response(start, { status: 200, headers: { "Content-Length": String(start.length) } }));
    await expect(fetchDrop(link, () => {})).rejects.toThrow(/incomplete/);
    expect(files.get("drop-down-abc")?.length).toBe(start.length);
  });
});
