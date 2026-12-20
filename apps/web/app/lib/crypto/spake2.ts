// SPAKE2 (RFC 9382) over edwards25519 with SHA-256, HKDF and HMAC, as in
// core/pkg/spake2 (read its package comment for Halyard's choices).
// Verified against core/pkg/spake2/testdata/vectors.json.
import { ed25519 } from "@noble/curves/ed25519.js";
import { buf, concat, equal, unhex, utf8 } from "./bytes";
import { hkdf } from "./webcrypto";

const { Point } = ed25519;
type P = InstanceType<typeof Point>;
const n = Point.Fn.ORDER;
const M = Point.fromHex("d048032c6ea0b6d697ddc2e86bda85a33adac920f1bf18e1b0c6d166a5cecdaf");
const N = Point.fromHex("d3bfb518f44f3430f29d0c92af503865a1ed3281dc69b35dd868ba85f886c4ab");

const subtle = globalThis.crypto.subtle;

/** A little-endian byte string as a scalar mod n. */
export function scalarLE(b: Uint8Array): bigint {
  let x = 0n;
  for (let i = b.length - 1; i >= 0; i--) x = (x << 8n) | BigInt(b[i]!);
  return x % n;
}

/** w = SHA-512("halyard/spake2/v1/w" || password) mod n. */
export async function password(pw: Uint8Array): Promise<bigint> {
  return scalarLE(new Uint8Array(await subtle.digest("SHA-512", buf(concat(utf8("halyard/spake2/v1/w"), pw)))));
}

/** w big-endian, 32 bytes, as hex (its transcript encoding). */
export function wBytes(w: bigint): string {
  return w.toString(16).padStart(64, "0");
}

function transcript(...parts: Uint8Array[]): Uint8Array {
  const out: Uint8Array[] = [];
  for (const p of parts) {
    const len = new DataView(new ArrayBuffer(8));
    len.setBigUint64(0, BigInt(p.length), true);
    out.push(new Uint8Array(len.buffer), p);
  }
  return concat(...out);
}

async function hmac(key: Uint8Array, msg: Uint8Array): Promise<Uint8Array> {
  const k = await subtle.importKey("raw", buf(key), { name: "HMAC", hash: "SHA-256" }, false, ["sign"]);
  return new Uint8Array(await subtle.sign("HMAC", k, buf(msg)));
}

export interface Keys {
  /** The shared secret; use only after verify() succeeds. */
  ke: Uint8Array;
  confirmation: Uint8Array;
  verify(peerConfirmation: Uint8Array): boolean;
}

export interface State {
  message: Uint8Array;
  finish(peer: Uint8Array, idA: Uint8Array, idB: Uint8Array): Promise<Keys>;
}

function randomScalar(): bigint {
  return scalarLE(globalThis.crypto.getRandomValues(new Uint8Array(64)));
}

/** Starts an exchange as party A (blinds with M) or B (with N). x is for tests. */
export function start(role: "A" | "B", w: bigint, x: bigint = randomScalar()): State {
  const [blind, unblind] = role === "A" ? [M, N] : [N, M];
  const message = Point.BASE.multiply(x).add(blind.multiply(w)).toBytes();
  return {
    message,
    async finish(peer, idA, idB) {
      let pp: P;
      try {
        pp = Point.fromBytes(peer);
      } catch {
        throw new Error("spake2: invalid peer message");
      }
      const k = pp.subtract(unblind.multiply(w)).clearCofactor().multiply(x);
      if (k.is0()) throw new Error("spake2: invalid peer message");
      const [pA, pB] = role === "A" ? [message, peer] : [peer, message];
      const tt = transcript(idA, idB, pA, pB, k.toBytes(), unhex(wBytes(w)));
      const sum = new Uint8Array(await subtle.digest("SHA-256", buf(tt)));
      const kc = await hkdf(sum.slice(16), new Uint8Array(0), utf8("ConfirmationKeys"));
      const cA = await hmac(kc.slice(0, 16), tt);
      const cB = await hmac(kc.slice(16), tt);
      const [mine, theirs] = role === "A" ? [cA, cB] : [cB, cA];
      return { ke: sum.slice(0, 16), confirmation: mine, verify: (c) => equal(c, theirs) };
    },
  };
}

