// Store-and-forward link drops in the browser (format HLYDROP1, see
// core/pkg/transfer/drop.go): upload with tus 1.0.0 core requests, download
// with Range, both resumable across a page reload. Bytes in flight live in
// the origin-private file system (OPFS): the drop is built once (its nonces
// are random, so a rebuilt drop would differ) and downloads are appended in
// committed pieces.
import * as v from "valibot";
import { readStored, removeStored, writeStored } from "@halyard/ui/app/utils/stored";
import { isPast } from "@halyard/ui/app/utils/dates";
import { DropCreated, DropHeader, Manifest as ManifestSchema, check, checkServer } from "./schemas";
import { b64url, concat, equal, unb64, utf8 } from "./crypto/bytes";
import * as wc from "./crypto/webcrypto";
import { hashChunk, merkleRoot } from "./hash";
import { Rendezvous } from "./net";
import { buildManifest, CHUNK, type Manifest, type Outgoing, type Progress, type Received } from "./session";
import { serverUrl } from "./transfer";
import { loadZstd } from "./zstd";

const MAGIC = utf8("HLYDROP1");
const PIECE = 4 << 20; // bytes per PATCH request and per committed download piece

async function opfs(name: string, create = true): Promise<FileSystemFileHandle | null> {
  try {
    return await (await navigator.storage.getDirectory()).getFileHandle(name, { create });
  } catch {
    return null; // missing, or no origin-private file system here
  }
}

async function opfsFile(name: string): Promise<FileSystemFileHandle> {
  const h = await opfs(name);
  if (!h) throw new Error("this browser cannot store drops (it may block site storage, as private windows often do)");
  return h;
}

async function removeOpfs(name: string) {
  try {
    await (await navigator.storage.getDirectory()).removeEntry(name);
  } catch {
    /* already gone */
  }
}

async function appendTo(h: FileSystemFileHandle, at: number, b: Uint8Array) {
  const w = await h.createWritable({ keepExistingData: true });
  await w.write({ type: "write", position: at, data: b as BlobPart });
  await w.close(); // only a closed writable is kept
}

const frame = (b: Uint8Array) => {
  const n = new Uint8Array(4);
  new DataView(n.buffer).setUint32(0, b.length);
  return concat(n, b);
};

/** Splits a link (https://host/d/ID#KEY) into the drop's download URL and key. */
export function parseDropLink(link: string): { id: string; url: string; key: Uint8Array } {
  const u = new URL(link);
  const id = u.pathname.match(/^\/d\/([A-Za-z0-9_-]+)$/)?.[1];
  const key = unb64(u.hash.slice(1).replace(/-/g, "+").replace(/_/g, "/"));
  if (!id || key.length !== 32) throw new Error("this is not a complete drop link (it needs the part after #)");
  return { id, url: `${u.origin}/v1/drops/${id}`, key };
}

// ---- Upload ----

const PendingUpload = v.nullable(
  v.object({
    url: v.string(),
    token: v.string(),
    link: v.string(),
    file: v.string(), // OPFS name
    size: v.number(),
    expires: v.string(),
  }),
);
type PendingUpload = NonNullable<v.InferOutput<typeof PendingUpload>>;

const PENDING = "halyard.drop-upload";

export function pendingUpload(): PendingUpload | null {
  const p = readStored(PENDING, PendingUpload, null);
  if (p && isPast(p.expires)) {
    discardUpload();
    return null;
  }
  return p;
}

export function discardUpload() {
  const p = readStored(PENDING, PendingUpload, null);
  removeStored(PENDING);
  if (p) void removeOpfs(p.file);
}

/** Encrypts out into a link drop, reserves it on the server, and uploads it; returns the link. */
export async function createDrop(out: Outgoing, onProgress: (stage: "preparing" | "transferring", p: Progress) => void): Promise<string> {
  const id = await wc.newIdentity(); // throwaway: a link drop is not tied to a device
  const m = await buildManifest(id, null, out, (bytes, total) => onProgress("preparing", { bytes, total }));
  const signed = JSON.stringify(m);
  const sig = await id.sign(utf8(wc.MANIFEST_SIG_CONTEXT + signed));
  const ck = crypto.getRandomValues(new Uint8Array(32));
  const sid = utf8(m.session_id);
  const name = `drop-up-${m.session_id}`;
  const h = await opfsFile(name);
  let size = 0;
  const put = async (b: Uint8Array) => {
    await appendTo(h, size, b);
    size += b.length;
  };
  await put(concat(MAGIC, frame(utf8('{"v":1}')), frame(utf8(signed)), frame(sig)));
  let done = 0;
  for (let i = 0; i < (m.chunks?.length ?? 0); i++) {
    const raw = await chunkBytes(out, m, i);
    await put(frame(concat(new Uint8Array(4), await wc.sealChunk(ck, sid, i, 0, raw)))); // flags 0: not compressed
    onProgress("preparing", { bytes: (done += raw.length), total: m.total_size });
  }
  const rv = await Rendezvous.connect(serverUrl(), id);
  let r: v.InferOutput<typeof DropCreated>;
  try {
    r = checkServer(DropCreated, await rv.request({ type: "drop_create", size }), "drop reservation");
  } finally {
    rv.close();
  }
  const link = `${location.origin}/d/${r.drop}#${b64url(ck)}`;
  const p: PendingUpload = { url: r.url, token: r.token, link, file: name, size, expires: r.expires };
  writeStored(PENDING, p); // for resuming after a reload; this upload goes on without it
  await resumeUpload((bp) => onProgress("transferring", bp), p);
  return link;
}

async function chunkBytes(out: Outgoing, m: Manifest, i: number): Promise<Uint8Array> {
  const fi = m.files!.findIndex((x) => i >= x.first_chunk && i < x.first_chunk + x.chunk_count);
  const file = (out as { files: { file: File }[] }).files[fi]!.file;
  const at = (i - m.files![fi]!.first_chunk) * CHUNK;
  return new Uint8Array(await file.slice(at, at + m.chunks![i]!.size).arrayBuffer());
}

/** Uploads the pending drop from where the server left off; returns its link. */
export async function resumeUpload(onProgress: (p: Progress) => void, p = pendingUpload()): Promise<string> {
  if (!p) throw new Error("no unfinished upload");
  const file = await (await opfs(p.file, false))?.getFile();
  if (!file || file.size !== p.size) {
    discardUpload();
    throw new Error("the prepared upload is gone from this browser; send it again");
  }
  const auth = { Authorization: `Bearer ${p.token}`, "Tus-Resumable": "1.0.0" };
  for (let tries = 0; ; ) {
    const head = await fetch(p.url, { method: "HEAD", headers: auth });
    if (!head.ok) throw new Error(`the server lost this drop (${head.status}); send it again`);
    let offset = Number(head.headers.get("Upload-Offset"));
    try {
      while (offset < p.size) {
        onProgress({ bytes: offset, total: p.size });
        const body = file.slice(offset, Math.min(offset + PIECE, p.size));
        const res = await fetch(p.url, {
          method: "PATCH",
          headers: { ...auth, "Content-Type": "application/offset+octet-stream", "Upload-Offset": String(offset) },
          body,
        });
        if (res.status === 409) throw new Error("the server's upload offset kept changing; try again"); // ask again, a few times
        if (!res.ok) throw new Error(`upload refused: ${res.status} ${(await res.text()).trim()}`);
        offset += body.size;
      }
    } catch (e) {
      if (++tries > 5) throw e;
      await new Promise((r) => setTimeout(r, 1000 * tries)); // network blip: retry from the server's offset
      continue;
    }
    if (offset >= p.size) break;
  }
  onProgress({ bytes: p.size, total: p.size });
  const link = p.link;
  discardUpload();
  return link;
}

// ---- Download ----

/** Downloads (resuming a partial download kept in this browser) and opens a link drop. */
export async function fetchDrop(link: string, onProgress: (p: Progress) => void): Promise<Received> {
  const { id, url, key } = parseDropLink(link);
  const name = `drop-down-${id}`;
  const h = await opfsFile(name);
  let have = (await h.getFile()).size;
  const res = await fetch(url, { headers: have ? { Range: `bytes=${have}-` } : {} });
  if (res.status === 404) throw new Error("this drop does not exist or has expired");
  if (res.status === 416) {
    // Already complete (the range starts at its end).
  } else if (res.status === 200 || res.status === 206) {
    if (res.status === 200) have = 0; // the server ignored the range: start over
    const total = res.status === 206 ? Number(res.headers.get("Content-Range")?.split("/")[1]) : Number(res.headers.get("Content-Length"));
    const reader = res.body!.getReader();
    let buf: Uint8Array[] = [];
    let n = 0;
    const commit = async () => {
      if (!n) return;
      await appendTo(h, have, concat(...buf));
      have += n;
      buf = [];
      n = 0;
    };
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      buf.push(value);
      n += value.length;
      if (n >= PIECE) await commit();
      onProgress({ bytes: have + n, total });
    }
    await commit();
  } else {
    throw new Error(`cannot download the drop: ${res.status} ${(await res.text()).trim()}`);
  }
  let r: Received;
  try {
    r = await openDrop(await h.getFile(), key);
  } catch (e) {
    // Short of the end (the connection dropped) it resumes; anything else
    // (damaged, wrong key, or short although the server has no more) would
    // only fail again from these bytes: start over next time.
    if (!(e instanceof IncompleteDrop) || res.status === 416) await removeOpfs(name);
    throw e;
  }
  await removeOpfs(name);
  return r;
}

class IncompleteDrop extends Error {}

/** Verifies and decrypts a complete link drop. */
export async function openDrop(file: Blob, key: Uint8Array): Promise<Received> {
  let at = 0;
  const take = async (n: number) => {
    if (at + n > file.size) throw new IncompleteDrop("the drop is incomplete or damaged");
    const b = new Uint8Array(await file.slice(at, at + n).arrayBuffer());
    at += n;
    return b;
  };
  const frameOf = async (limit: number) => {
    const n = new DataView((await take(4)).buffer).getUint32(0);
    if (n > limit) throw new Error("the drop is damaged (oversized frame)");
    return take(n);
  };
  if (!equal(await take(8), MAGIC)) throw new Error("this is not a Halyard drop");
  const damaged = "the drop is damaged or not a Halyard drop";
  const header = check(DropHeader, new TextDecoder().decode(await frameOf(64 << 10)), "drop header", damaged);
  if (header.v !== 1) throw new Error("unsupported drop version");
  if (header.seal) throw new Error("this drop is sealed to one device; open it there with `halyard drop get`");
  const signedBytes = await frameOf(256 << 20);
  const sig = await frameOf(64);
  const signed = new TextDecoder().decode(signedBytes);
  const m = check(ManifestSchema, signed, "drop manifest", damaged);
  if (!m.drop || m.mode !== "e2e" || !(await wc.verifyManifest(unb64(m.sender?.key), signedBytes, sig))) throw new Error("the drop's signature does not verify");
  if (m.text) return { manifest: m, text: m.text, files: [], compressed: 0 };
  const chunks = m.chunks ?? [];
  const hashes = chunks.map((c) => unb64(c.hash));
  const root = await merkleRoot(hashes);
  if (chunks.length && (!root || !equal(root, unb64(m.merkle_root)))) throw new Error("the drop's Merkle root does not match its chunks");
  const sid = utf8(m.session_id);
  const parts: Uint8Array[] = [];
  let compressed = 0;
  let zstd: Awaited<ReturnType<typeof loadZstd>> | undefined;
  for (let i = 0; i < chunks.length; i++) {
    const b = await frameOf(4 + chunks[i]!.size + 64);
    const flags = new DataView(b.buffer, b.byteOffset).getUint32(0);
    let raw: Uint8Array;
    try {
      raw = await wc.openChunk(key, sid, i, flags, b.subarray(4));
    } catch {
      throw new Error(`chunk ${i} does not decrypt (wrong link key or damaged drop)`);
    }
    if (flags & wc.FLAG_COMPRESSED) {
      zstd ??= await loadZstd();
      if (!zstd) throw new Error("this drop is compressed and the zstd decoder could not load");
      raw = zstd(raw, { defaultHeapSize: chunks[i]!.size });
      compressed++;
    }
    if (raw.length !== chunks[i]!.size || !equal(await hashChunk(raw), hashes[i]!)) throw new Error(`chunk ${i} fails verification`);
    parts.push(raw);
  }
  const files = (m.files ?? [])
    .filter((x) => x.type === "file")
    .map((x) => ({ path: x.path, size: x.size, blob: new Blob(parts.slice(x.first_chunk, x.first_chunk + x.chunk_count) as BlobPart[]) }));
  return { manifest: m, files, compressed };
}
