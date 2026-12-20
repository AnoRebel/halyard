// The browser's cryptography must match the Go core byte for byte; these
// are the core's published vectors.
import { describe, expect, it } from "vitest";
import secure from "../../../core/pkg/secure/testdata/vectors.json";
import spake from "../../../core/pkg/spake2/testdata/vectors.json";
import { hex, unhex, utf8 } from "../app/lib/crypto/bytes";
import * as spake2 from "../app/lib/crypto/spake2";
import * as wc from "../app/lib/crypto/webcrypto";

describe("core vectors", () => {
  it("derives the device ID", async () => {
    const id = await wc.identityFromSeed(unhex(secure.Identity.Seed));
    expect(hex(id.publicKey)).toBe(secure.Identity.Public);
    expect(await wc.deviceId(id.publicKey)).toBe(secure.Identity.ID);
  });

  it("runs the handshake", async () => {
    const v = secure.Handshake;
    const idI = await wc.identityFromSeed(unhex(v.SeedI));
    const idR = await wc.identityFromSeed(unhex(v.SeedR));
    const ephI = await wc.x25519FromPrivate(unhex(v.EphPrivI));
    const ephR = await wc.x25519FromPrivate(unhex(v.EphPrivR));
    expect(hex(ephI.publicKey)).toBe(v.EphPubI);
    expect(hex(ephR.publicKey)).toBe(v.EphPubR);
    const args = [unhex(v.Session), idI.publicKey, ephI.publicKey, idR.publicKey, ephR.publicKey, unhex(v.ChannelBinding)] as const;
    const tI = wc.hsTranscript("I", ...args);
    const tR = wc.hsTranscript("R", ...args);
    expect(hex(tI)).toBe(v.TranscriptI);
    expect(hex(tR)).toBe(v.TranscriptR);
    expect(hex(await idI.sign(tI))).toBe(v.SigI); // Ed25519 is deterministic
    expect(await wc.verify(idR.publicKey, tR, unhex(v.SigR))).toBe(true);
    expect(await wc.verify(idR.publicKey, tI, unhex(v.SigR))).toBe(false);
    const shared = await ephI.ecdh(ephR.publicKey);
    expect(hex(shared)).toBe(hex(await ephR.ecdh(ephI.publicKey)));
    expect(hex(await wc.pairKey(shared, unhex(v.Session), tI))).toBe(v.PairKey);
  });

  it("unwraps the content key and opens a chunk", async () => {
    const w = secure.ContentKeyWrap;
    expect(hex(await wc.unwrapContentKey(unhex(w.PairKey), unhex(w.Session), unhex(w.Wrapped)))).toBe(w.ContentKey);
    const c = secure.Chunk;
    const plain = await wc.openChunk(unhex(c.ContentKey), unhex(c.Session), c.Index, c.Flags, unhex(c.Sealed));
    expect(hex(plain)).toBe(c.Plain);
    // The AAD binds index and flags.
    await expect(wc.openChunk(unhex(c.ContentKey), unhex(c.Session), c.Index + 1, c.Flags, unhex(c.Sealed))).rejects.toThrow();
    await expect(wc.openChunk(unhex(c.ContentKey), unhex(c.Session), c.Index, 0, unhex(c.Sealed))).rejects.toThrow();
  });

  it("round-trips its own sealing", async () => {
    const key = crypto.getRandomValues(new Uint8Array(32));
    const sid = utf8("s");
    const sealed = await wc.sealChunk(key, sid, 7, 0, utf8("hello"));
    expect(new TextDecoder().decode(await wc.openChunk(key, sid, 7, 0, sealed))).toBe("hello");
    const wrapped = await wc.wrapContentKey(key, sid, utf8("k".repeat(32)));
    expect(hex(await wc.unwrapContentKey(key, sid, wrapped))).toBe(hex(utf8("k".repeat(32))));
  });

  it("opens a drop sealed to the device", async () => {
    const d = secure.DropSeal;
    expect(hex(await wc.openDropSeal(unhex(d.RecipientSeed), unhex(d.Session), unhex(d.EphPub), unhex(d.Wrapped)))).toBe(d.ContentKey);
    const other = crypto.getRandomValues(new Uint8Array(32));
    await expect(wc.openDropSeal(other, unhex(d.Session), unhex(d.EphPub), unhex(d.Wrapped))).rejects.toThrow();
  });

  it("verifies a manifest signature", async () => {
    const m = secure.ManifestSignature;
    const sender = await wc.identityFromSeed(unhex(m.SenderSeed));
    expect(await wc.verifyManifest(sender.publicKey, unhex(m.Manifest), unhex(m.Signature))).toBe(true);
    const bad = unhex(m.Manifest);
    bad[0]! ^= 1;
    expect(await wc.verifyManifest(sender.publicKey, bad, unhex(m.Signature))).toBe(false);
  });

  it("refuses a low-order X25519 key", async () => {
    const me = await wc.newX25519();
    await expect(me.ecdh(new Uint8Array(32))).rejects.toThrow();
  });
});

describe("SPAKE2 vectors", () => {
  for (const v of spake) {
    it(`matches for password "${v.Password}"`, async () => {
      const pw = utf8(v.Password);
      const w = await spake2.password(pw);
      expect(spake2.wBytes(w)).toBe(v.W);
      const a = spake2.start("A", w, spake2.scalarLE(unhex(v.X)));
      const b = spake2.start("B", w, spake2.scalarLE(unhex(v.Y)));
      expect(hex(a.message)).toBe(v.PA);
      expect(hex(b.message)).toBe(v.PB);
      const ka = await a.finish(b.message, unhex(v.IDA), unhex(v.IDB));
      const kb = await b.finish(a.message, unhex(v.IDA), unhex(v.IDB));
      expect(hex(ka.ke)).toBe(v.Ke);
      expect(hex(ka.confirmation)).toBe(v.ConfirmA);
      expect(hex(kb.confirmation)).toBe(v.ConfirmB);
      expect(ka.verify(kb.confirmation)).toBe(true);
      expect(kb.verify(ka.confirmation)).toBe(true);
    });
  }

  it("fails confirmation with the wrong password", async () => {
    const a = spake2.start("A", await spake2.password(utf8("1111-1111")));
    const b = spake2.start("B", await spake2.password(utf8("2222-2222")));
    const ka = await a.finish(b.message, utf8("a"), utf8("b"));
    const kb = await b.finish(a.message, utf8("a"), utf8("b"));
    expect(ka.verify(kb.confirmation)).toBe(false);
  });
});
