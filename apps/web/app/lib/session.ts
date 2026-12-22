// The session protocol in the browser, on a Conn: the one-shot code exchange
// (core/pkg/pairing), the session handshake (core/pkg/secure/handshake.go),
// wire frames (core/pkg/wire), and sending/receiving a session
// (core/pkg/transfer/session.go). Byte fields in JSON are standard base64,
// as Go writes them.
import { b64, b64url, concat, equal, randomBytes, unb64, utf8 } from "./crypto/bytes";
import * as spake2 from "./crypto/spake2";
import * as wc from "./crypto/webcrypto";
import { hashChunk, merkleRoot } from "./hash";
import type { Conn } from "./net";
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

/** Serves a session to peer: offer, then the chunks it asks for. ck is the session's content key (one for all recipients). */
export async function serve(c: Conn, peer: Peer, m: Manifest, signed: string, sig: Uint8Array, out: Outgoing, ck: Uint8Array, onProgress?: (p: Progress) => void) {
  const sid = utf8(m.session_id);
  const key = b64(await wc.wrapContentKey(peer.pairKey, sid, ck));
  await sendControl(c, "offer", `{"manifest":${signed},"sig":${JSON.stringify(b64(sig))},"key":${JSON.stringify(key)},"zstd":false}`);
  const f = await recvFrame(c);
  if ("chunk" in f) throw new Error("unexpected chunk");
  if (f.kind === "decline") throw new Error("the recipient declined");
  if (f.kind !== "accept") throw new Error(`unexpected ${f.kind}`);
  let need = unb64(check(Accept, f.m, "accept").need ?? "");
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
      onProgress?.({ bytes: sent, total: m.total_size });
    }
    await sendControl(c, "sent", "{}");
    const r = await recvFrame(c);
    if ("chunk" in r) throw new Error("unexpected chunk");
    if (r.kind === "complete") return;
    if (r.kind !== "need") throw new Error(`unexpected ${r.kind}`);
    need = unb64(check(Need, r.m, "need").need ?? "");
  }
}

export interface Received {
  manifest: Manifest;
  text?: { content_type: string; data: string };
  files: { path: string; size: number; blob: Blob }[];
  /** Chunks that arrived zstd-compressed. */
  compressed: number;
}

type Decompress = (b: Uint8Array, o?: { defaultHeapSize?: number }) => Uint8Array;

/** Receives one session from peer, verifying every chunk and the Merkle root. */
export async function receive(c: Conn, peer: Peer, zstd: Decompress | null, onProgress?: (p: Progress, m: Manifest) => void): Promise<Received> {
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
  const chunks = m.chunks ?? [];
  const hashes = chunks.map((x) => unb64(x.hash));
  const root = await merkleRoot(hashes);
  if (chunks.length && (!root || !equal(root, unb64(m.merkle_root)))) throw new Error("invalid offer: Merkle root does not match its chunks");
  const got: (Uint8Array | undefined)[] = new Array(chunks.length);
  const needOf = () => {
    const bf = new Uint8Array((chunks.length + 7) >> 3);
    for (let i = 0; i < chunks.length; i++) if (!got[i]) bf[i >> 3]! |= 1 << (i & 7);
    return bf;
  };
  const useZstd = !!zstd && off.zstd;
  await sendControl(c, "accept", `{"zstd":${useZstd},"need":${JSON.stringify(b64(needOf()))}}`);
  let bytes = 0;
  let compressed = 0;
  let last = chunks.length + 1;
  let stalls = 0;
  for (;;) {
    const fr = await recvFrame(c);
    if ("chunk" in fr) {
      const { index: i, flags, payload } = fr.chunk;
      if (i < 0 || i >= chunks.length) throw new Error(`chunk index ${i} out of range`);
      try {
        let raw = ck ? await wc.openChunk(ck, sid, i, flags, payload) : payload;
        if (flags & wc.FLAG_COMPRESSED) {
          if (!useZstd) throw new Error("compressed chunk without zstd");
          raw = zstd!(raw, { defaultHeapSize: chunks[i]!.size });
          compressed++;
        }
        if (raw.length !== chunks[i]!.size || !equal(await hashChunk(raw), hashes[i]!)) continue; // corrupt: asked for again
        if (!got[i]) bytes += raw.length;
        got[i] = raw;
        onProgress?.({ bytes, total: m.total_size }, m);
      } catch {
        continue; // fails authentication or decompression: stays missing
      }
      continue;
    }
    if (fr.kind !== "sent") throw new Error(`unexpected ${fr.kind}`);
    let missing = 0;
    for (let i = 0; i < chunks.length; i++) if (!got[i]) missing++;
    if (missing === 0) break;
    if (missing < last) {
      last = missing;
      stalls = 0;
    }
    else if (++stalls >= 3) throw new Error("no progress after 3 rounds (chunks keep failing verification)");
    await sendControl(c, "need", `{"need":${JSON.stringify(b64(needOf()))}}`);
  }
  await sendControl(c, "complete", "{}");
  const files = (m.files ?? [])
    .filter((x) => x.type === "file")
    .map((x) => ({ path: x.path, size: x.size, blob: new Blob(got.slice(x.first_chunk, x.first_chunk + x.chunk_count) as BlobPart[]) }));
  return { manifest: m, files, compressed };
}
