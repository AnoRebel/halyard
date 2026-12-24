// What the web app accepts from the other device and from halyard-server,
// written from the Go types (core/pkg/{pairing,secure,transfer,proto}; each
// records real samples in its testdata/wire.json, which tests/schemas.test.ts
// runs through these). Objects are loose: a newer peer may add fields. A
// message that doesn't fit ends what it belongs to with InvalidMessage,
// whose text says only who sent it; the details go to the console, never
// to the page (they come from untrusted input).
import * as v from "valibot";
import type * as T from "@halyard/types";

export class InvalidMessage extends Error {}

const PEER = "the other side sent something invalid";
const SERVER = "the server sent something invalid";

/** Parses value (or JSON text) with schema; on failure throws InvalidMessage(message). */
export function check<S extends v.GenericSchema>(schema: S, value: unknown, what: string, message = PEER): v.InferOutput<S> {
  let input = value;
  if (typeof value === "string") {
    try {
      input = JSON.parse(value);
    } catch {
      console.warn(`invalid ${what}: not JSON`);
      throw new InvalidMessage(message);
    }
  }
  const r = v.safeParse(schema, input);
  if (!r.success) {
    console.warn(`invalid ${what}:`, v.flatten(r.issues).nested ?? v.flatten(r.issues).root);
    throw new InvalidMessage(message);
  }
  return r.output;
}
export const checkServer = <S extends v.GenericSchema>(schema: S, value: unknown, what: string) => check(schema, value, what, SERVER);

const B64 = v.pipe(v.string(), v.regex(/^[A-Za-z0-9+/]*={0,2}$/, "base64"));
const Count = v.pipe(v.number(), v.integer(), v.minValue(0));

// ---- One-shot code exchange and session handshake (one JSON object per message) ----

/** Every line: its version and an error the other side may report. */
export const Line = v.looseObject({ v: v.number(), error: v.optional(v.string()) });
export const CodeOffer = v.looseObject({ pub: B64, spake: B64 });
export const CodeReply = v.looseObject({ pub: B64, spake: B64, confirm: B64, sig: B64 });
export const CodeConfirm = v.looseObject({ confirm: B64, sig: B64 });
export const HsHello = v.looseObject({ sid: B64, pub: B64, eph: B64 });
export const HsReply = v.looseObject({ pub: B64, eph: B64, sig: B64 });
export const HsConfirm = v.looseObject({ sig: B64 });

// ---- Session: control frames {"t": kind, "m": message} ----

export const Control = v.looseObject({ t: v.pipe(v.string(), v.minLength(1)), m: v.optional(v.unknown()) });
export const Offer = v.looseObject({ manifest: v.looseObject({}), sig: B64, key: v.optional(B64), zstd: v.optional(v.boolean(), false), more: v.optional(v.boolean(), false) });
export const Accept = v.looseObject({ zstd: v.optional(v.boolean(), false), need: v.nullable(B64), size: v.optional(Count) });
export const Need = v.looseObject({ need: v.nullable(B64), size: v.optional(Count) });

const Party = v.looseObject({ id: v.string(), key: B64 });
export const Manifest = v.looseObject({
  schema_version: v.number(),
  session_id: v.pipe(v.string(), v.minLength(1)),
  sender: Party,
  recipients: v.nullable(v.array(Party)), // Go writes null for none (a link drop)
  mode: v.string(),
  compression: v.boolean(),
  seeding: v.optional(v.boolean()),
  drop: v.optional(v.boolean()),
  chunking: v.looseObject({ algorithm: v.string(), polynomial: v.number(), min: Count, avg: Count, max: Count }),
  files: v.optional(
    v.array(v.looseObject({ path: v.string(), type: v.string(), size: Count, mode: Count, mtime: v.number(), first_chunk: Count, chunk_count: Count })),
  ),
  chunks: v.optional(v.array(v.looseObject({ hash: B64, size: Count }))),
  text: v.optional(v.looseObject({ content_type: v.string(), data: v.string() })),
  total_size: Count,
  merkle_root: v.optional(B64),
});
export type Manifest = v.InferOutput<typeof Manifest>;

// ---- Drops: the header frame ----

export const DropHeader = v.looseObject({ v: v.number(), seal: v.optional(v.looseObject({ eph: B64, key: B64 })) });

// ---- halyard-server (core/pkg/proto): {"v":1,"type":…,"id":…, fields} ----

export const ServerMsg = v.looseObject({ v: v.literal(1), type: v.string(), id: v.optional(v.string()) });
export const Challenge = v.looseObject({ type: v.literal("challenge"), nonce: B64, token_required: v.optional(v.boolean(), false) });
export const Welcome = v.looseObject({ type: v.literal("welcome"), device_id: v.string(), stun: v.optional(v.string(), "") });
export const ServerError = v.looseObject({ type: v.literal("error"), code: v.string(), message: v.optional(v.string(), "") });
export const Ticket = v.looseObject({ ticket: v.pipe(v.string(), v.minLength(1)), expires: v.string() });
export const PeerReply = v.looseObject({ device_id: v.pipe(v.string(), v.minLength(1)), key: B64, online: v.optional(v.boolean(), false), transports: v.optional(v.array(v.string())) });
export const DropCreated = v.looseObject({ drop: v.pipe(v.string(), v.minLength(1)), url: v.string(), token: v.string(), expires: v.string() });
export const Signal = v.looseObject({ from: v.string(), kind: v.string(), data: v.optional(v.unknown()) });
/** The data of a WebRTC offer or answer signal. */
export const SdpData = v.looseObject({ session: v.string(), sdp: v.string() });

// ---- GET /v1/config ----

const Limits = v.looseObject({
  session_bytes: Count,
  day_bytes: Count,
  bandwidth_bytes_per_second: Count,
  concurrent_relays: Count,
  relay_ttl_seconds: Count,
  requests_per_minute: Count,
  drop_ttl_seconds: Count,
  drop_storage_bytes: Count,
}) satisfies v.GenericSchema<unknown, T.Limits>;
export const PublicConfig = v.looseObject({
  profile: v.picklist(["self-host", "demo"]),
  version: v.string(),
  token_required: v.boolean(),
  stun: v.boolean(),
  limits: Limits,
}) satisfies v.GenericSchema<unknown, T.PublicConfig>;
