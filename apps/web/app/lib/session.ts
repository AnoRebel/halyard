// The session protocol in the browser, on a Conn: the one-shot code exchange
// (core/pkg/pairing), the session handshake (core/pkg/secure/handshake.go),
// wire frames (core/pkg/wire), and sending/receiving a session
// (core/pkg/transfer/session.go). Byte fields in JSON are standard base64,
// as Go writes them.
import { b64, b64url, concat, equal, randomBytes, unb64, utf8 } from "./crypto/bytes";
import * as spake2 from "./crypto/spake2";
import * as wc from "./crypto/webcrypto";
import { hashChunk, merkleRoot } from "./hash";
import type { ChoosableFile, FileChoice, ZipEntry } from "@halyard/ui/app/utils/choose-files";
import { saveAs, type Names } from "@halyard/ui/app/utils/names";
import type { Conn } from "./net";
import { folderOf, Zip } from "./zip";
import { Accept, CodeConfirm, CodeOffer, CodeReply, Control, HsConfirm, HsHello, HsReply, Line, Manifest as ManifestSchema, Need, Offer, check, type Manifest } from "./schemas";

export type { Manifest };

const dec = new TextDecoder();

// ---- One-shot code exchange: newline-delimited JSON ----

async function sendLine(c: Conn, m: Record<string, unknown>) {
  await c.write(utf8(JSON.stringify({ v: 1, ...m }) + "\n"));
}

async function recvLine(c: Conn) {
  const line: number[] = [];
  for (;;) {
    const b = (await c.read(1))[0]!;
    if (b === 10) break;
    if (line.push(b) > 4096) throw new Error("pairing: message too long");
  }
  const m = check(Line, dec.decode(Uint8Array.from(line)), "code exchange message");
  if (m.v !== 1) throw new Error("pairing: unsupported version");
  if (m.error) throw new Error(`the other side reported: ${m.error}`);
  return m;
}

function joinParts(...parts: Uint8Array[]): Uint8Array {
  return concat(...parts.flatMap((p) => [Uint8Array.of(p.length >> 8, p.length & 0xff), p]));
}

const codeSigned = (role: "A" | "B", pA: Uint8Array, pB: Uint8Array, pubA: Uint8Array, pubB: Uint8Array) =>
  joinParts(utf8("halyard/pair/code/v1/" + role), pA, pB, pubA, pubB);

export const WRONG_CODE = "wrong code (it can't be used again: ask for a new one)";

/** Code exchange on the side that typed the code; returns the peer's key. */
export async function joinWithCode(c: Conn, self: wc.Identity, secret: string): Promise<Uint8Array> {
  const st = spake2.start("A", await spake2.password(utf8(secret)));
  const pubA = self.publicKey;
  await sendLine(c, { pub: b64(pubA), spake: b64(st.message) });
  const m = check(CodeReply, await recvLine(c), "code exchange reply");
  const pubB = unb64(m.pub);
  const fail = async (msg: string) => (await sendLine(c, { error: msg }).catch(() => {}), new Error(msg));
  if (pubB.length !== 32) throw await fail("pairing: protocol error");
  const keys = await st.finish(unb64(m.spake), pubA, pubB);
  if (!keys.verify(unb64(m.confirm))) throw await fail(WRONG_CODE);
  if (!(await wc.verify(pubB, codeSigned("B", st.message, unb64(m.spake), pubA, pubB), unb64(m.sig)))) throw await fail("pairing: invalid peer signature");
  const sig = await self.sign(codeSigned("A", st.message, unb64(m.spake), pubA, pubB));
  await sendLine(c, { confirm: b64(keys.confirmation), sig: b64(sig) });
  return pubB;
}

/** Code exchange on the side that showed the code; returns the peer's key. */
export async function acceptWithCode(c: Conn, self: wc.Identity, secret: string): Promise<Uint8Array> {
  const m = check(CodeOffer, await recvLine(c), "code exchange offer");
  const pubA = unb64(m.pub);
  const fail = async (msg: string) => (await sendLine(c, { error: msg }).catch(() => {}), new Error(msg));
  if (pubA.length !== 32) throw await fail("pairing: protocol error");
  const st = spake2.start("B", await spake2.password(utf8(secret)));
  const pubB = self.publicKey;
  const keys = await st.finish(unb64(m.spake), pubA, pubB);
  const sig = await self.sign(codeSigned("B", unb64(m.spake), st.message, pubA, pubB));
  await sendLine(c, { pub: b64(pubB), spake: b64(st.message), confirm: b64(keys.confirmation), sig: b64(sig) });
  const m2 = check(CodeConfirm, await recvLine(c), "code exchange confirmation");
  if (!keys.verify(unb64(m2.confirm))) throw await fail(WRONG_CODE);
  if (!(await wc.verify(pubA, codeSigned("A", unb64(m.spake), st.message, pubA, pubB), unb64(m2.sig)))) throw await fail("pairing: invalid peer signature");
  return pubA;
}

// ---- Session handshake: 4-byte length || JSON ----

async function hsSend(c: Conn, m: Record<string, unknown>) {
  const b = utf8(JSON.stringify({ v: 1, ...m }));
  const h = new Uint8Array(4);
  new DataView(h.buffer).setUint32(0, b.length);
  await c.write(concat(h, b));
}

async function hsRecv(c: Conn) {
  const n = new DataView((await c.read(4)).buffer).getUint32(0);
  if (n > 4096) throw new Error("handshake message too large");
  const m = check(Line, dec.decode(await c.read(n)), "handshake message");
  if (m.v !== 1) throw new Error("handshake: unsupported version");
  if (m.error) throw new Error(`authentication failed (the other side reported: ${m.error})`);
  return m;
}

export interface Peer {
  key: Uint8Array;
  id: string;
  pairKey: Uint8Array;
}

const authFailed = async (c: Conn) => (await hsSend(c, { error: "authentication failed" }).catch(() => {}), new Error("authentication failed"));

/** Initiator side for session sid; the responder must present expect. */
export async function initiate(c: Conn, self: wc.Identity, sid: Uint8Array, expect: Uint8Array): Promise<Peer> {
  const eph = await wc.newX25519();
  const pubI = self.publicKey;
  await hsSend(c, { sid: b64(sid), pub: b64(pubI), eph: b64(eph.publicKey) });
  const m = check(HsReply, await hsRecv(c), "handshake reply");
  const pubR = unb64(m.pub);
  const ephR = unb64(m.eph);
  if (!equal(pubR, expect)) throw await authFailed(c);
  const tR = wc.hsTranscript("R", sid, pubI, eph.publicKey, pubR, ephR, c.binding);
  if (!(await wc.verify(pubR, tR, unb64(m.sig)))) throw await authFailed(c);
  const shared = await eph.ecdh(ephR).catch(async () => Promise.reject(await authFailed(c)));
  const tI = wc.hsTranscript("I", sid, pubI, eph.publicKey, pubR, ephR, c.binding);
  await hsSend(c, { sig: b64(await self.sign(tI)) });
  return { key: pubR, id: await wc.deviceId(pubR), pairKey: await wc.pairKey(shared, sid, tI) };
}

/** Responder side; allow decides whether the initiator's key may connect. */
export async function respond(c: Conn, self: wc.Identity, allow: (key: Uint8Array) => boolean): Promise<{ sid: Uint8Array; peer: Peer }> {
  const m = check(HsHello, await hsRecv(c), "handshake");
  const pubI = unb64(m.pub);
  const ephI = unb64(m.eph);
  const sid = unb64(m.sid);
  if (pubI.length !== 32 || !sid.length || !allow(pubI)) throw await authFailed(c);
  const eph = await wc.newX25519();
  const shared = await eph.ecdh(ephI).catch(async () => Promise.reject(await authFailed(c)));
  const pubR = self.publicKey;
  const tR = wc.hsTranscript("R", sid, pubI, ephI, pubR, eph.publicKey, c.binding);
  await hsSend(c, { pub: b64(pubR), eph: b64(eph.publicKey), sig: b64(await self.sign(tR)) });
  const m2 = check(HsConfirm, await hsRecv(c), "handshake confirmation");
  const tI = wc.hsTranscript("I", sid, pubI, ephI, pubR, eph.publicKey, c.binding);
  if (!(await wc.verify(pubI, tI, unb64(m2.sig)))) throw await authFailed(c);
  return { sid, peer: { key: pubI, id: await wc.deviceId(pubI), pairKey: await wc.pairKey(shared, sid, tI) } };
}

// ---- Wire frames: type(1) || length(4) || body ----

type Frame = { kind: string; body: string; m: unknown } | { chunk: { index: number; flags: number; payload: Uint8Array } };

const MAX_FRAME = 32 << 20;

async function sendControl(c: Conn, kind: string, msgJSON: string) {
  await writeFrame(c, 0, utf8(`{"t":${JSON.stringify(kind)},"m":${msgJSON}}`));
}

async function sendChunk(c: Conn, index: number, flags: number, payload: Uint8Array) {
  const h = new Uint8Array(12);
  const dv = new DataView(h.buffer);
  dv.setBigUint64(0, BigInt(index));
  dv.setUint32(8, flags);
  await writeFrame(c, 1, concat(h, payload));
}

async function writeFrame(c: Conn, type: number, body: Uint8Array) {
  const h = new Uint8Array(5);
  h[0] = type;
  new DataView(h.buffer).setUint32(1, body.length);
  await c.write(concat(h, body));
}

async function recvFrame(c: Conn): Promise<Frame> {
  const h = await c.read(5);
  const n = new DataView(h.buffer).getUint32(1);
  if (n > MAX_FRAME) throw new Error("frame too large");
  const body = await c.read(n);
  if (h[0] === 0) {
    const text = dec.decode(body);
    const env = check(Control, text, "control message");
    return { kind: env.t, body: text, m: env.m };
  }
  if (h[0] === 1 && n >= 12) {
    const dv = new DataView(body.buffer, body.byteOffset);
    return { chunk: { index: Number(dv.getBigUint64(0)), flags: dv.getUint32(8), payload: body.subarray(12) } };
  }
  throw new Error("bad frame");
}

/** The exact JSON text of the value at key inside text (the manifest is signed as sent). */
export function rawValue(text: string, key: string): string {
  const start = text.indexOf(`"${key}":`) + key.length + 3;
  if (start < key.length + 3) throw new Error(`no ${key}`);
  let depth = 0;
  for (let i = start, inString = false; i < text.length; i++) {
    const ch = text[i];
    if (inString) {
      if (ch === "\\") i++;
      else if (ch === '"') inString = false;
    } else if (ch === '"') inString = true;
    else if (ch === "{" || ch === "[") depth++;
    else if (ch === "}" || ch === "]") {
      if (--depth === 0) return text.slice(start, i + 1);
    }
  }
  throw new Error(`unterminated ${key}`);
}

// ---- Manifests ----

export const CHUNK = 1 << 20; // the browser cuts fixed-size chunks; receivers only check hashes

/** A source the browser sends: files (with relative paths) or text. */
export type Outgoing = { files: { path: string; file: File }[] } | { text: string; contentType?: string };

/** to holds the recipients' keys, or is null for a link drop (no recipients). */
export async function buildManifest(self: wc.Identity, to: Uint8Array[] | null, out: Outgoing, onHash?: (done: number, total: number) => void): Promise<Manifest> {
  const party = async (k: Uint8Array) => ({ id: await wc.deviceId(k), key: b64(k) });
  const m: Manifest = {
    schema_version: 1,
    session_id: b64url(randomBytes(16)),
    sender: await party(self.publicKey),
    recipients: to ? await Promise.all(to.map(party)) : [],
    ...(to ? {} : { drop: true }),
    mode: "e2e",
    compression: false,
    chunking: { algorithm: "fixed", polynomial: 0, min: 1, avg: CHUNK, max: CHUNK },
    total_size: 0,
  };
  if ("text" in out) {
    m.text = { content_type: out.contentType || "text/plain; charset=utf-8", data: out.text };
    return m;
  }
  m.files = [];
  m.chunks = [];
  const total = out.files.reduce((n, f) => n + f.file.size, 0);
  let done = 0;
  for (const { path, file } of out.files) {
    const first = m.chunks.length;
    for (let o = 0; o < file.size; o += CHUNK) {
      const raw = new Uint8Array(await file.slice(o, o + CHUNK).arrayBuffer());
      m.chunks.push({ hash: b64(await hashChunk(raw)), size: raw.length });
      onHash?.((done += raw.length), total);
    }
    m.files.push({ path, type: "file", size: file.size, mode: 0o644, mtime: file.lastModified * 1e6, first_chunk: first, chunk_count: m.chunks.length - first });
    m.total_size += file.size;
  }
  const root = await merkleRoot(m.chunks.map((c) => unb64(c.hash)));
  if (root) m.merkle_root = b64(root);
  return m;
}

// ---- Sending and receiving ----

export interface Progress {
  bytes: number;
  total: number;
}

const bit = (bf: Uint8Array, i: number) => i >> 3 < bf.length && (bf[i >> 3]! & (1 << (i & 7))) !== 0;

/**
 * Serves a session to peer: offer, then the chunks it asks for. ck is the
 * session's content key (one for all recipients). A receiver that left files
 * out may ask for them until the connection closes: onPartial says that it
 * has what it chose, and serve ends with the connection.
 */
export async function serve(c: Conn, peer: Peer, m: Manifest, signed: string, sig: Uint8Array, out: Outgoing, ck: Uint8Array, onProgress?: (p: Progress) => void, onPartial?: () => void) {
  const sid = utf8(m.session_id);
  const key = b64(await wc.wrapContentKey(peer.pairKey, sid, ck));
  await sendControl(c, "offer", `{"manifest":${signed},"sig":${JSON.stringify(b64(sig))},"key":${JSON.stringify(key)},"zstd":false,"more":true}`);
  const f = await recvFrame(c);
  if ("chunk" in f) throw new Error("unexpected chunk");
  if (f.kind === "decline") throw new Error("the recipient declined");
  if (f.kind !== "accept") throw new Error(`unexpected ${f.kind}`);
  const acc = check(Accept, f.m, "accept");
  let need = unb64(acc.need ?? "");
  let total = m.total_size;
  const resize = (n?: number) => n !== undefined && n <= m.total_size && (total = n);
  resize(acc.size);
  const chunks = m.chunks ?? [];
  // Chunk i lives in the file whose range contains it.
  const owner = (i: number) => {
    const fi = m.files!.findIndex((x) => i >= x.first_chunk && i < x.first_chunk + x.chunk_count);
    return { file: (out as { files: { file: File }[] }).files[fi]!.file, offset: (i - m.files![fi]!.first_chunk) * CHUNK };
  };
  // A chunk sent again (the receiver asked for it twice) counts once.
  const counted = new Set<number>();
  let sent = 0;
  for (;;) {
    for (let i = 0; i < chunks.length; i++) {
      if (!bit(need, i)) continue;
      const { file, offset } = owner(i);
      const raw = new Uint8Array(await file.slice(offset, offset + chunks[i]!.size).arrayBuffer());
      await sendChunk(c, i, 0, await wc.sealChunk(ck, sid, i, 0, raw));
      if (!counted.has(i)) {
        counted.add(i);
        sent += raw.length;
      }
      onProgress?.({ bytes: sent, total: Math.max(total, sent) });
    }
    await sendControl(c, "sent", "{}");
    let r = await recvFrame(c);
    if (!("chunk" in r) && r.kind === "partial") {
      onPartial?.();
      try {
        r = await recvFrame(c);
      } catch {
        return; // it closed: that was all
      }
    }
    if ("chunk" in r) throw new Error("unexpected chunk");
    if (r.kind === "complete") return;
    if (r.kind === "decline") throw new Error("the recipient declined"); // after a look into a ZIP file
    if (r.kind !== "need") throw new Error(`unexpected ${r.kind}`);
    const n = check(Need, r.m, "need");
    need = unb64(n.need ?? "");
    resize(n.size);
  }
}

export interface ReceivedFile {
  path: string;
  size: number;
  blob: Blob;
}
/** An offered or partly received transfer's files, to choose among. */
export interface Choosing {
  manifest: Manifest;
  files(): ChoosableFile[];
  /** Looks into a ZIP file, fetching only what that takes. */
  inside(file: number): Promise<readonly ZipEntry[]>;
  /** Throws if a password doesn't open what was chosen. */
  check(choice: FileChoice): Promise<void>;
}
/** Decides about an offer: a choice, "all", or null to decline. */
export type Choose = (o: Choosing) => Promise<FileChoice | "all" | null>;

export interface Received {
  manifest: Manifest;
  text?: { content_type: string; data: string };
  files: ReceivedFile[];
  /** Chunks that arrived zstd-compressed. */
  compressed: number;
  /** Files that were left out. */
  left?: number;
  /** What couldn't be unpacked, and why. */
  problems?: string[];
  /** Set while the sender can still be asked for the rest: the caller ends it with close. */
  more?: Choosing & { take(choice: FileChoice, onProgress?: (p: Progress) => void): Promise<Received>; close(): Promise<void> };
}

type Decompress = (b: Uint8Array, o?: { defaultHeapSize?: number }) => Uint8Array;

/**
 * Receives one session from peer, verifying every chunk and the Merkle root.
 * With choose, the user decides what to take of several files or a ZIP file;
 * null is the answer to a declined offer.
 */
export async function receive(c: Conn, peer: Peer, zstd: Decompress | null, onProgress?: (p: Progress, m: Manifest) => void, choose?: Choose): Promise<Received | null> {
  const f = await recvFrame(c);
  if ("chunk" in f || f.kind !== "offer") throw new Error("invalid offer");
  const signed = rawValue(f.body, "manifest");
  const off = check(Offer, f.m, "offer");
  const m = check(ManifestSchema, signed, "manifest");
  const sender = unb64(m.sender?.key);
  if (m.schema_version !== 1 || !(await wc.verifyManifest(sender, utf8(signed), unb64(off.sig)))) throw new Error("invalid offer: manifest signature");
  if (!equal(sender, peer.key)) throw new Error("invalid offer: not sent by the connected device");
  if (m.mode === "none") throw new Error("this session is unencrypted, which the browser does not accept");
  const sid = utf8(m.session_id);
  const ck = m.mode === "e2e" ? await wc.unwrapContentKey(peer.pairKey, sid, unb64(off.key)) : null;
  if (m.text) {
    await sendControl(c, "accept", '{"zstd":false,"need":null}');
    const s = await recvFrame(c);
    if ("chunk" in s || s.kind !== "sent") throw new Error("text session: unexpected message");
    await sendControl(c, "complete", "{}");
    return { manifest: m, text: m.text, files: [], compressed: 0 };
  }
  const hashes = (m.chunks ?? []).map((x) => unb64(x.hash));
  const root = await merkleRoot(hashes);
  if (hashes.length && (!root || !equal(root, unb64(m.merkle_root)))) throw new Error("invalid offer: Merkle root does not match its chunks");
  if ((m.files ?? []).some((x) => x.first_chunk + x.chunk_count > hashes.length)) throw new Error("invalid offer: a file has chunks that aren't listed");
  const inc = new Incoming(c, m, hashes, ck, off.zstd ? zstd : null);
  const files = inc.files();
  const choice = choose && (files.length > 1 || files[0]?.zip) ? await choose(inc) : "all";
  if (!choice) {
    await sendControl(c, "decline", '{"reason":"declined"}');
    return null;
  }
  const report = (p: Progress) => onProgress?.(p, m);
  return inc.take(choice, off.more, report);
}

/** One file session being received: its chunks, and what was taken of it. */
class Incoming implements Choosing {
  private got: (Uint8Array | undefined)[];
  private zips = new Map<number, Promise<Zip>>();
  private saved = new Map<number, Set<number> | "whole">(); // by file: the entries taken out, or all of it
  private accepted = false;
  private bytes = 0;
  private compressed = 0;
  private report: ((p: Progress) => void) | undefined;
  private size = 0; // of what is being taken
  private names: Names = {}; // new names given to files and folders
  private turn: Promise<unknown> = Promise.resolve(); // one request to the sender at a time

  constructor(
    private c: Conn,
    readonly manifest: Manifest,
    private hashes: Uint8Array[],
    private ck: Uint8Array | null,
    private zstd: Decompress | null,
  ) {
    this.got = new Array(hashes.length);
  }

  files(): ChoosableFile[] {
    return (this.manifest.files ?? []).flatMap((x, index) =>
      x.type === "file" ? [{ index, path: x.path, save_as: saveAs(x.path, this.names), size: x.size, saved: this.saved.get(index) === "whole", zip: x.size > 0 && /\.zip$/i.test(x.path) }] : [],
    );
  }

  async inside(file: number): Promise<readonly ZipEntry[]> {
    const { entries } = await this.zip(file);
    const saved = this.saved.get(file);
    return entries.map((e) => ({ ...e, saved: saved === "whole" || !!saved?.has(e.index) }));
  }

  async check(choice: FileChoice): Promise<void> {
    for (const { file, entries, password } of choice.zips ?? []) {
      const z = await this.zip(file);
      const locked = entries.filter((i) => z.entries[i]?.locked);
      await this.fetch(z.ranges(locked, true).flatMap((r) => this.chunksIn(file, r.off, r.len)));
      await z.checkPassword(locked, password ?? "");
    }
  }

  private zip(file: number): Promise<Zip> {
    const known = this.zips.get(file);
    if (known) return known;
    const x = this.manifest.files?.[file];
    if (x?.type !== "file") return Promise.reject(new Error(`the transfer has no file ${file}`));
    const z = Zip.open((off, len) => this.read(file, off, len), x.size);
    this.zips.set(file, z);
    z.catch(() => this.zips.delete(file)); // may work the next time
    return z;
  }

  private chunksIn(file: number, off: number, len: number): number[] {
    const x = this.manifest.files![file]!;
    const out: number[] = [];
    for (let i = x.first_chunk, at = 0; i < x.first_chunk + x.chunk_count && at < off + len; i++) {
      const next = at + this.manifest.chunks![i]!.size;
      if (next > off) out.push(i);
      at = next;
    }
    return out;
  }

  /** Part of a file, fetched if it isn't there. */
  private async read(file: number, off: number, len: number): Promise<Uint8Array> {
    if (!len) return new Uint8Array(0);
    const idx = this.chunksIn(file, off, len);
    await this.fetch(idx);
    let at = 0;
    for (let i = this.manifest.files![file]!.first_chunk; i < idx[0]!; i++) at += this.manifest.chunks![i]!.size;
    const all = concat(...idx.map((i) => this.got[i]!));
    if (all.length < off - at + len) throw new Error("the file is shorter than it says");
    return all.subarray(off - at, off - at + len);
  }

  /** Gets chunks from the sender; size tells it how much is taken in all. */
  private fetch(chunks: readonly number[], size?: number, always = false): Promise<void> {
    const run = this.turn.then(async () => {
      let last = Infinity;
      for (let stalls = 0; ; ) {
        const missing = chunks.filter((i) => !this.got[i]);
        if (!missing.length && !(always && !this.accepted)) return;
        if (missing.length < last) stalls = 0;
        else if (++stalls >= 3) throw new Error("no progress after 3 rounds (chunks keep failing verification)");
        last = missing.length;
        const need = new Uint8Array((this.hashes.length + 7) >> 3);
        for (const i of missing) need[i >> 3]! |= 1 << (i & 7);
        const m = { need: b64(need), ...(size === undefined ? {} : { size }) };
        if (this.accepted) await sendControl(this.c, "need", JSON.stringify(m));
        else await sendControl(this.c, "accept", JSON.stringify({ zstd: !!this.zstd, ...m }));
        this.accepted = true;
        await this.round();
      }
    });
    this.turn = run.catch(() => {});
    return run;
  }

  /** Stores what arrives until the sender says that is all. */
  private async round(): Promise<void> {
    const chunks = this.manifest.chunks ?? [];
    for (;;) {
      const fr = await recvFrame(this.c);
      if (!("chunk" in fr)) {
        if (fr.kind !== "sent") throw new Error(`unexpected ${fr.kind}`);
        return;
      }
      const { index: i, flags, payload } = fr.chunk;
      if (i < 0 || i >= chunks.length) throw new Error(`chunk index ${i} out of range`);
      try {
        let raw = this.ck ? await wc.openChunk(this.ck, utf8(this.manifest.session_id), i, flags, payload) : payload;
        if (flags & wc.FLAG_COMPRESSED) {
          if (!this.zstd) continue; // not asked for: stays missing
          raw = this.zstd(raw, { defaultHeapSize: chunks[i]!.size });
          this.compressed++;
        }
        if (raw.length !== chunks[i]!.size || !equal(await hashChunk(raw), this.hashes[i]!)) continue; // corrupt: asked for again
        if (!this.got[i]) this.bytes += raw.length;
        this.got[i] = raw;
        this.report?.({ bytes: this.bytes, total: Math.max(this.size, this.bytes) });
      } catch {
        continue; // fails authentication or decompression: stays missing
      }
    }
  }

  /** Gets what was chosen and tells the sender how it ended. more: it goes on answering after that. */
  async take(choice: FileChoice | "all", more: boolean, report?: (p: Progress) => void): Promise<Received> {
    const all = this.files();
    const pick: FileChoice = choice === "all" ? { files: all.map((x) => x.index) } : choice;
    this.names = { ...this.names, ...pick.names };
    const wanted = new Set<number>();
    for (const i of pick.files) {
      const x = this.manifest.files?.[i];
      if (x?.type !== "file") throw new Error(`the transfer has no file ${i}`);
      for (let k = 0; k < x.chunk_count; k++) wanted.add(x.first_chunk + k);
    }
    const problems: string[] = [];
    const fail = (what: string, e: unknown) => problems.push(`${what}: ${e instanceof Error ? e.message : String(e)}`);
    for (const { file, entries } of pick.zips ?? []) {
      for (const r of (await this.zip(file)).ranges(entries)) for (const i of this.chunksIn(file, r.off, r.len)) wanted.add(i);
    }
    this.report = report;
    this.size = this.hashes.reduce((n, _, i) => (this.got[i] || wanted.has(i) ? n + this.manifest.chunks![i]!.size : n), 0);
    await this.fetch([...wanted], this.size < this.manifest.total_size ? this.size : undefined, true);

    const files: ReceivedFile[] = pick.files.map((i) => {
      const x = this.manifest.files![i]!;
      this.saved.set(i, "whole");
      return { path: saveAs(x.path, this.names), size: x.size, blob: new Blob(this.got.slice(x.first_chunk, x.first_chunk + x.chunk_count) as BlobPart[]) };
    });
    for (const { file, entries, password } of pick.zips ?? []) {
      const z = await this.zip(file);
      const before = this.saved.get(file);
      const saved = before instanceof Set ? before : new Set<number>();
      for (const i of entries) {
        const e = z.entries[i]!;
        try {
          const zip = this.manifest.files![file]!.path;
          const depth = zip.split("/").length;
          const to = saveAs(`${zip}/${e.path}`, this.names).split("/");
          files.push({ path: [folderOf(to.slice(0, depth).join("/")), ...to.slice(depth)].join("/"), size: e.size, blob: await z.unpack(i, password) });
          saved.add(i);
        } catch (err) {
          fail(e.path, err);
        }
      }
      this.saved.set(file, saved.size === z.entries.length ? "whole" : saved);
    }
    const left = this.files().filter((x) => !x.saved).length;
    const goesOn = left > 0 && more;
    await sendControl(this.c, goesOn ? "partial" : "complete", goesOn ? JSON.stringify({ left }) : "{}");
    return {
      manifest: this.manifest,
      files,
      compressed: this.compressed,
      left,
      problems,
      ...(goesOn
        ? {
            more: {
              manifest: this.manifest,
              files: () => this.files(),
              inside: (i) => this.inside(i),
              check: (ch) => this.check(ch),
              take: (ch, rep) => this.take(ch, true, rep),
              close: () => this.c.close(),
            },
          }
        : {}),
    };
  }
}
