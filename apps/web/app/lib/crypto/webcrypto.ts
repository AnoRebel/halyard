// Halyard's cryptography in the browser, with WebCrypto: device identity
// (Ed25519), the session handshake (X25519 + HKDF), content keys and chunks
// (AES-256-GCM), and drops sealed to a device. It must match the Go core
// byte for byte: core/pkg/secure/testdata/vectors.json is the reference.
import { base32, buf, concat, equal, utf8 } from "./bytes";

const subtle = globalThis.crypto.subtle;

// PKCS#8 prefixes for raw 32-byte private keys (RFC 8410).
const ED25519_PKCS8 = Uint8Array.of(0x30, 0x2e, 0x02, 0x01, 0x00, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x70, 0x04, 0x22, 0x04, 0x20);
const X25519_PKCS8 = Uint8Array.of(0x30, 0x2e, 0x02, 0x01, 0x00, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x6e, 0x04, 0x22, 0x04, 0x20);

const b64url = (s: string) => Uint8Array.from(atob(s.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));

async function sha(name: "SHA-256" | "SHA-512", data: Uint8Array): Promise<Uint8Array> {
  return new Uint8Array(await subtle.digest(name, buf(data)));
}

/** HKDF-SHA256 with 32 bytes of output. */
export async function hkdf(secret: Uint8Array, salt: Uint8Array, info: Uint8Array): Promise<Uint8Array> {
  const k = await subtle.importKey("raw", buf(secret), "HKDF", false, ["deriveBits"]);
  return new Uint8Array(await subtle.deriveBits({ name: "HKDF", hash: "SHA-256", salt: buf(salt), info: buf(info) }, k, 256));
}

/** A device ID: lowercase base32 of the first 20 bytes of SHA-256(public key). */
export async function deviceId(pub: Uint8Array): Promise<string> {
  return base32((await sha("SHA-256", pub)).slice(0, 20));
}

export interface Identity {
  publicKey: Uint8Array;
  sign(msg: Uint8Array): Promise<Uint8Array>;
  seed: Uint8Array;
}

/** An Ed25519 identity from its 32-byte seed. */
export async function identityFromSeed(seed: Uint8Array): Promise<Identity> {
  const key = await subtle.importKey("pkcs8", buf(concat(ED25519_PKCS8, seed)), "Ed25519", true, ["sign"]);
  const jwk = await subtle.exportKey("jwk", key);
  return {
    publicKey: b64url(jwk.x!),
    seed,
    sign: async (msg) => new Uint8Array(await subtle.sign("Ed25519", key, buf(msg))),
  };
}

/** A new random identity (anonymous sessions). */
export async function newIdentity(): Promise<Identity> {
  return identityFromSeed(globalThis.crypto.getRandomValues(new Uint8Array(32)));
}

export async function verify(pub: Uint8Array, msg: Uint8Array, sig: Uint8Array): Promise<boolean> {
  try {
    const k = await subtle.importKey("raw", buf(pub), "Ed25519", false, ["verify"]);
    return await subtle.verify("Ed25519", k, buf(sig), buf(msg));
  } catch {
    return false;
  }
}

export interface X25519Key {
  publicKey: Uint8Array;
  /** ECDH with a peer's public key; throws for a low-order result. */
  ecdh(peer: Uint8Array): Promise<Uint8Array>;
}

/** An X25519 key from a raw 32-byte private scalar (clamped by X25519). */
export async function x25519FromPrivate(priv: Uint8Array): Promise<X25519Key> {
  const key = await subtle.importKey("pkcs8", buf(concat(X25519_PKCS8, priv)), "X25519", true, ["deriveBits"]);
  const jwk = await subtle.exportKey("jwk", key);
  return {
    publicKey: b64url(jwk.x!),
    async ecdh(peer) {
      const p = await subtle.importKey("raw", buf(peer), "X25519", false, []);
      const s = new Uint8Array(await subtle.deriveBits({ name: "X25519", public: p }, key, 256));
      if (equal(s, new Uint8Array(32))) throw new Error("low-order X25519 key");
      return s;
    },
  };
}

export async function newX25519(): Promise<X25519Key> {
  return x25519FromPrivate(globalThis.crypto.getRandomValues(new Uint8Array(32)));
}

/** The handshake transcript a role ("I" or "R") signs. */
export function hsTranscript(role: "I" | "R", sid: Uint8Array, pubI: Uint8Array, ephI: Uint8Array, pubR: Uint8Array, ephR: Uint8Array, cb: Uint8Array): Uint8Array {
  const parts: Uint8Array[] = [utf8("halyard/session/v1/" + role)];
  for (const p of [sid, pubI, ephI, pubR, ephR, cb]) parts.push(Uint8Array.of(p.length >> 8, p.length & 0xff), p);
  return concat(...parts);
}

/** The session's pairwise key from the X25519 secret and the initiator's transcript. */
export async function pairKey(shared: Uint8Array, sid: Uint8Array, transcriptI: Uint8Array): Promise<Uint8Array> {
  return hkdf(shared, sid, concat(utf8("halyard/session/v1/pair-key|"), await sha("SHA-256", transcriptI)));
}

async function aesKey(raw: Uint8Array, usage: KeyUsage[]): Promise<CryptoKey> {
  return subtle.importKey("raw", buf(raw), "AES-GCM", false, usage);
}

/** AES-256-GCM open of nonce(12) || ciphertext; throws on tampering. */
async function openGCM(key: Uint8Array, sealed: Uint8Array, aad: Uint8Array): Promise<Uint8Array> {
  if (sealed.length < 28) throw new Error("ciphertext too short");
  const k = await aesKey(key, ["decrypt"]);
  return new Uint8Array(await subtle.decrypt({ name: "AES-GCM", iv: buf(sealed.slice(0, 12)), additionalData: buf(aad) }, k, buf(sealed.slice(12))));
}

async function sealGCM(key: Uint8Array, plain: Uint8Array, aad: Uint8Array): Promise<Uint8Array> {
  const iv = globalThis.crypto.getRandomValues(new Uint8Array(12));
  const k = await aesKey(key, ["encrypt"]);
  return concat(iv, new Uint8Array(await subtle.encrypt({ name: "AES-GCM", iv, additionalData: buf(aad) }, k, buf(plain))));
}

/** Unwraps a session's content key sent under the pairwise key (or a drop's device key). */
export async function unwrapContentKey(wrapKey: Uint8Array, sid: Uint8Array, wrapped: Uint8Array): Promise<Uint8Array> {
  return openGCM(await hkdf(wrapKey, sid, utf8("halyard/content-key-wrap/v1")), wrapped, sid);
}

export async function wrapContentKey(wrapKey: Uint8Array, sid: Uint8Array, contentKey: Uint8Array): Promise<Uint8Array> {
  return sealGCM(await hkdf(wrapKey, sid, utf8("halyard/content-key-wrap/v1")), contentKey, sid);
}

export const FLAG_COMPRESSED = 1;

function chunkAAD(sid: Uint8Array, index: number, flags: number): Uint8Array {
  const t = new DataView(new ArrayBuffer(12));
  t.setBigUint64(0, BigInt(index));
  t.setUint32(8, flags);
  return concat(utf8("halyard/chunk/v2|"), sid, new Uint8Array(t.buffer));
}

/** Opens one sealed chunk (still compressed when flags say so). */
export async function openChunk(contentKey: Uint8Array, sid: Uint8Array, index: number, flags: number, sealed: Uint8Array): Promise<Uint8Array> {
  return openGCM(contentKey, sealed, chunkAAD(sid, index, flags));
}

export async function sealChunk(contentKey: Uint8Array, sid: Uint8Array, index: number, flags: number, plain: Uint8Array): Promise<Uint8Array> {
  return sealGCM(contentKey, plain, chunkAAD(sid, index, flags));
}

/** Opens a drop's content key sealed to this device (identity seed). */
export async function openDropSeal(seed: Uint8Array, sid: Uint8Array, eph: Uint8Array, wrapped: Uint8Array): Promise<Uint8Array> {
  const me = await x25519FromPrivate((await sha("SHA-512", seed)).slice(0, 32));
  const shared = await me.ecdh(eph);
  const k = await hkdf(shared, concat(eph, me.publicKey), utf8("halyard/drop/v1/device-key"));
  return unwrapContentKey(k, sid, wrapped);
}

export const MANIFEST_SIG_CONTEXT = "halyard/manifest/v1|";

export async function verifyManifest(senderKey: Uint8Array, encoded: Uint8Array, sig: Uint8Array): Promise<boolean> {
  return verify(senderKey, concat(utf8(MANIFEST_SIG_CONTEXT), encoded), sig);
}
