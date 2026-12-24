import { describe, expect, it, vi } from "vitest";
import * as v from "valibot";
import transfer from "../../../core/pkg/transfer/testdata/wire.json";
import secure from "../../../core/pkg/secure/testdata/wire.json";
import pairing from "../../../core/pkg/pairing/testdata/wire.json";
import proto from "../../../core/pkg/proto/testdata/wire.json";
import * as s from "../app/lib/schemas";
import { receive, respond, serve, type Manifest, type Progress } from "../app/lib/session";
import type { Conn } from "../app/lib/net";

// Which schemas each message Go writes must pass (core/pkg/*/testdata/wire.json).
const expected: Record<string, v.GenericSchema[]> = {
  manifest_files: [s.Manifest],
  manifest_text: [s.Manifest],
  manifest_link_drop: [s.Manifest],
  offer: [s.Control],
  offer_transport: [s.Control],
  accept: [s.Control],
  accept_text: [s.Control],
  accept_lanes: [s.Control],
  accept_chosen: [s.Control],
  offer_partial: [s.Control],
  partial: [s.Control],
  sent_lanes: [s.Control],
  need: [s.Control],
  decline: [s.Control],
  sent: [s.Control],
  complete: [s.Control],
  drop_header_link: [s.DropHeader],
  drop_header_sealed: [s.DropHeader],
  hs_hello: [s.Line, s.HsHello],
  hs_reply: [s.Line, s.HsReply],
  hs_confirm: [s.Line, s.HsConfirm],
  hs_error: [s.Line],
  code_offer: [s.Line, s.CodeOffer],
  code_reply: [s.Line, s.CodeReply],
  code_confirm: [s.Line, s.CodeConfirm],
  code_error: [s.Line],
  challenge: [s.ServerMsg, s.Challenge],
  challenge_token: [s.ServerMsg, s.Challenge],
  welcome: [s.ServerMsg, s.Welcome],
  welcome_no_stun: [s.ServerMsg, s.Welcome],
  error: [s.ServerMsg, s.ServerError],
  error_bare: [s.ServerMsg, s.ServerError],
  ticket: [s.ServerMsg, s.Ticket],
  peer: [s.ServerMsg, s.PeerReply],
  peer_minimal: [s.ServerMsg, s.PeerReply],
  drop_created: [s.ServerMsg, s.DropCreated],
  signal_offer: [s.ServerMsg, s.Signal],
  signal_answer: [s.ServerMsg, s.Signal],
};
// The message inside a control frame.
const inner: Record<string, v.GenericSchema> = { offer: s.Offer, offer_transport: s.Offer, accept: s.Accept, accept_text: s.Accept, accept_lanes: s.Accept, accept_chosen: s.Accept, offer_partial: s.Offer, need: s.Need };

const samples: Record<string, unknown> = { ...transfer, ...secure, ...pairing, ...proto };

/** A Conn that reads the given bytes and swallows writes. */
function fakeConn(...parts: Uint8Array[]): Conn {
  let buf = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let o = 0;
  for (const p of parts) buf.set(p, (o += p.length) - p.length);
  return {
    binding: new Uint8Array(32),
    read: async (n) => {
      if (buf.length < n) throw new Error("eof");
      const out = buf.slice(0, n);
      buf = buf.slice(n);
      return out;
    },
    write: async () => {},
    close: async () => {},
  };
}
const control = (json: string) => {
  const b = new TextEncoder().encode(json);
  const h = new Uint8Array(5);
  new DataView(h.buffer).setUint32(1, b.length);
  return [h, b];
};
const lengthPrefixed = (json: string) => {
  const b = new TextEncoder().encode(json);
  const h = new Uint8Array(4);
  new DataView(h.buffer).setUint32(0, b.length);
  return [h, b];
};

describe("schemas against what Go sends", () => {
  it("every recorded sample has its schemas", () => {
    expect(Object.keys(samples).sort()).toEqual(Object.keys(expected).sort());
  });
  for (const [name, schemas] of Object.entries(expected)) {
    it(name, () => {
      for (const schema of schemas) {
        const r = v.safeParse(schema, samples[name]);
        expect(r.success, JSON.stringify(r.issues && v.flatten(r.issues))).toBe(true);
      }
      if (inner[name]) expect(v.safeParse(inner[name], (samples[name] as { m: unknown }).m).success).toBe(true);
      if (name === "offer") expect(v.safeParse(s.Manifest, (samples.offer as { m: { manifest: unknown } }).m.manifest).success).toBe(true);
      if (name.startsWith("signal_")) expect(v.safeParse(s.SdpData, (samples[name] as { data: unknown }).data).success).toBe(true);
    });
  }
});

describe("invalid messages", () => {
  const warn = vi.spyOn(console, "warn").mockImplementation(() => {});

  it("say only who sent them", () => {
    for (const bad of ["{", "[]", '{"pub":"not base64!","spake":"AA=="}', '{"pub":"AA=="}', '{"pub":1,"spake":"AA=="}']) {
      expect(() => s.check(s.CodeOffer, bad, "test"), bad).toThrowError(new s.InvalidMessage("the other side sent something invalid"));
    }
    expect(() => s.checkServer(s.Welcome, { type: "welcome" }, "test")).toThrowError("the server sent something invalid");
    expect(warn).toHaveBeenCalled();
  });

  it("a manifest that doesn't fit", () => {
    const m = structuredClone(transfer.manifest_files) as Record<string, unknown>;
    for (const [k, val] of [["chunks", [{ hash: "AA==", size: -1 }]], ["sender", { id: "x" }], ["total_size", "12"], ["files", [{ path: "a" }]]] as const) {
      expect(v.safeParse(s.Manifest, { ...m, [k]: val }).success, k).toBe(false);
    }
  });

  it("end a receive with a clear error", async () => {
    const c = fakeConn(...control('{"t":"offer","m":{"manifest":{"schema_version":1},"sig":"!!"}}'));
    const peer = { key: new Uint8Array(32), id: "x", pairKey: new Uint8Array(32) };
    await expect(receive(c, peer, null)).rejects.toThrowError(new s.InvalidMessage("the other side sent something invalid"));
  });

  it("end a handshake with a clear error", async () => {
    const c = fakeConn(...lengthPrefixed('{"v":1,"pub":"AA=="}'));
    const self = { publicKey: new Uint8Array(32), sign: async () => new Uint8Array(64) } as never;
    await expect(respond(c, self, () => true)).rejects.toThrowError("the other side sent something invalid");
  });
});

describe("server config", () => {
  const limits = { session_bytes: 1, day_bytes: 2, bandwidth_bytes_per_second: 0, concurrent_relays: 0, relay_ttl_seconds: 0, requests_per_minute: 60, drop_ttl_seconds: 3600, drop_storage_bytes: 0 };
  const config = { profile: "demo", version: "0.1.0", token_required: false, stun: true, limits };
  it("accepts what halyard-server sends", () => {
    expect(v.is(s.PublicConfig, config)).toBe(true);
  });
  it("rejects a config without its limits or with a damaged one", () => {
    expect(v.is(s.PublicConfig, { ...config, limits: undefined })).toBe(false);
    expect(v.is(s.PublicConfig, { ...config, limits: { ...limits, day_bytes: "2" } })).toBe(false);
  });
});

describe("sending", () => {
  it("counts a chunk sent again once, so progress never passes the total", async () => {
    const need = '{"need":"AQ=="}'; // chunk 0
    const c = fakeConn(...control(`{"t":"accept","m":${need}}`), ...control(`{"t":"need","m":${need}}`), ...control('{"t":"complete","m":{}}'));
    const m = { session_id: "s", total_size: 3, chunks: [{ size: 3 }], files: [{ first_chunk: 0, chunk_count: 1 }] } as unknown as Manifest;
    const seen: Progress[] = [];
    const peer = { key: new Uint8Array(32), id: "p", pairKey: new Uint8Array(32) };
    await serve(c, peer, m, "{}", new Uint8Array(64), { files: [{ path: "a", file: new File(["abc"], "a") }] }, new Uint8Array(32), (p) => seen.push(p));
    expect(seen.map((p) => p.bytes)).toEqual([3, 3]);
  });
});
