// One-shot code transfers in the browser (design decision 14): the waiting
// side reserves a code slot and shows SLOT-NNNN-NNNN; the joining side
// redeems the slot, connects over WebRTC, and both run the SPAKE2 code
// exchange with the last 8 digits. The session then runs on a second
// connection: the sender dials the receiver. The identity is throwaway.
import { equal, randomBytes, utf8 } from "./crypto/bytes";
import * as wc from "./crypto/webcrypto";
import { accept, dial, Rendezvous, ServerError, type PeerInfo } from "./net";
import { acceptWithCode, buildManifest, initiate, joinWithCode, receive, respond, serve, type Choose, type Outgoing, type Progress, type Received } from "./session";
import { PeerReply, Ticket, checkServer } from "./schemas";
import { loadZstd } from "./zstd";

export const CODE_TTL_MS = 10 * 60 * 1000;

/** The server's WebSocket URL: this page's origin, or ?server=URL. */
export function serverUrl(): string {
  const q = new URLSearchParams(location.search).get("server");
  if (q) return q;
  return `${location.protocol === "https:" ? "wss" : "ws"}://${location.host}/v1/ws`;
}

/** The server's HTTP base (for /v1/config), matching serverUrl(). */
export function serverBase(): string {
  return serverUrl().replace(/^ws/, "http").replace(/\/v1\/ws$/, "");
}

/** Splits a code into its slot and its secret (the last 8 digits). */
export function parseCode(code: string): { slot: string; secret: string } {
  const d = code.replace(/\D/g, "");
  if (d.length < 9 || d.length > 12) throw new Error("that is not a code (it looks like 17-4821-7703)");
  return { slot: String(parseInt(d.slice(0, -8), 10)), secret: d.slice(-8) };
}

function secretDigits(): string {
  for (;;) {
    const n = new DataView(randomBytes(4).buffer).getUint32(0);
    if (n < 4_000_000_000) return String(n % 100_000_000).padStart(8, "0"); // unbiased
  }
}

export type Stage = "connecting" | "waiting" | "exchanging" | "preparing" | "asking" | "transferring" | "done" | "partial" | "declined";

/** One recipient of a browser send; each has its own connection and progress. */
export interface Recipient {
  id: string;
  state: "transferring" | "done" | "partial" | "failed"; // partial: it left files out
  progress: Progress;
  error?: string;
}

/** A browser side of one code transfer. */
export class CodeTransfer {
  private constructor(
    private rv: Rendezvous,
    private id: wc.Identity,
  ) {}

  /** The parties of the code exchanges: one when showing a code, one per joined code. */
  peers: { key: Uint8Array; id: string }[] = [];

  static async open(): Promise<CodeTransfer> {
    const id = await wc.newIdentity();
    const rv = await Rendezvous.connect(serverUrl(), id);
    await rv.request({ type: "register", endpoints: [], transports: ["webrtc"] });
    return new CodeTransfer(rv, id);
  }

  /** Reserves a slot; returns the code to show and a promise for the exchange. */
  async showCode(): Promise<{ code: string; used: Promise<void> }> {
    const t = checkServer(Ticket, await this.rv.request({ type: "ticket_issue", code: true }), "ticket");
    const secret = secretDigits();
    const code = `${t.ticket}-${secret.slice(0, 4)}-${secret.slice(4)}`;
    const used = (async () => {
      const { conn, from } = await accept(this.rv, "", CODE_TTL_MS);
      try {
        this.peers = [{ key: await acceptWithCode(conn, this.id, secret), id: from }]; // one try: the code is burnt either way
      } finally {
        await conn.close();
      }
    })();
    return { code, used };
  }

  /** Runs the exchange with the side that shows code. */
  async joinCode(code: string): Promise<void> {
    const { slot, secret } = parseCode(code);
    let p: PeerInfo;
    try {
      p = checkServer(PeerReply, await this.rv.request({ type: "ticket_redeem", ticket: slot }), "device");
    } catch (e) {
      if (e instanceof ServerError && e.code === "not_found") throw new Error("code not found or expired (ask for a new one)", { cause: e });
      throw e;
    }
    if (p.transports?.length && !p.transports.includes("webrtc")) throw new Error("the other side cannot take WebRTC connections");
    const conn = await dial(this.rv, p.device_id);
    try {
      this.peers.push({ key: await joinWithCode(conn, this.id, secret), id: p.device_id });
    } finally {
      await conn.close();
    }
  }

  /**
   * Sends one session to every peer of the exchanges: one signed manifest
   * and content key, one connection per recipient. A recipient that fails
   * does not stop the others; the call fails if any did.
   */
  async send(out: Outgoing, onProgress: (stage: Stage, p?: Progress) => void, onRecipient?: (r: Recipient) => void): Promise<void> {
    onProgress("preparing");
    const m = await buildManifest(this.id, this.peers.map((p) => p.key), out, (bytes, total) => onProgress("preparing", { bytes, total }));
    const signed = JSON.stringify(m);
    const sig = await this.id.sign(utf8(wc.MANIFEST_SIG_CONTEXT + signed));
    const ck = randomBytes(32);
    const sent = new Map<string, number>();
    const totals = new Map(this.peers.map((p) => [p.id, m.total_size])); // less for one that leaves files out
    const sum = (x: Map<string, number>) => [...x.values()].reduce((a, b) => a + b, 0);
    onProgress("transferring", { bytes: 0, total: sum(totals) });
    const results = await Promise.allSettled(
      this.peers.map(async ({ key, id }) => {
        const report = (r: Omit<Recipient, "id">) => onRecipient?.({ id, ...r });
        const conn = await dial(this.rv, id);
        let partial = false;
        try {
          const peer = await initiate(conn, this.id, utf8(m.session_id), key);
          report({ state: "transferring", progress: { bytes: 0, total: m.total_size } });
          await new Promise<void>((ok, fail) => {
            const each = (p: Progress) => {
              if (partial) return; // more of what it left out: this transfer is over for the user
              sent.set(id, p.bytes);
              totals.set(id, p.total);
              report({ state: "transferring", progress: p });
              onProgress("transferring", { bytes: sum(sent), total: sum(totals) });
            };
            // It may ask for the rest while this tab is open, so the connection stays.
            const rest = () => {
              partial = true;
              ok();
            };
            serve(conn, peer, m, signed, sig, out, ck, each, rest)
              .finally(() => partial && conn.close())
              .then(ok, fail);
          });
          const bytes = partial ? (sent.get(id) ?? 0) : m.total_size;
          report({ state: partial ? "partial" : "done", progress: { bytes, total: bytes } });
          return partial;
        } catch (e) {
          report({ state: "failed", progress: { bytes: sent.get(id) ?? 0, total: m.total_size }, error: e instanceof Error ? e.message : String(e) });
          throw e;
        } finally {
          if (!partial) await conn.close();
        }
      }),
    );
    const failed = results.filter((r) => r.status === "rejected").length;
    if (failed) throw new Error(failed === results.length ? (results[0] as PromiseRejectedResult).reason?.message : `${failed} of ${results.length} recipients did not receive it`);
    onProgress(results.some((r) => r.status === "fulfilled" && r.value) ? "partial" : "done");
  }

  /**
   * Receives one session from the peer of the exchange; null if choose
   * declined it. While the result has more, the caller closes that.
   */
  async receive(onProgress: (stage: Stage, p?: Progress) => void, choose?: Choose): Promise<Received | null> {
    const zstd = await loadZstd();
    const from = this.peers[0]!;
    const { conn } = await accept(this.rv, from.id, CODE_TTL_MS);
    let r: Received | null = null;
    try {
      const { peer } = await respond(conn, this.id, (k) => equal(k, from.key));
      const asked: Choose | undefined = choose && ((o) => (onProgress("asking"), choose(o)));
      r = await receive(conn, peer, zstd, (p) => onProgress("transferring", p), asked);
      onProgress(!r ? "declined" : r.left ? "partial" : "done");
      return r;
    } finally {
      if (!r?.more) await conn.close();
    }
  }

  close() {
    this.rv.close();
  }
}
