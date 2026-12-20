// One-shot code transfers in the browser (design decision 14): the waiting
// side reserves a code slot and shows SLOT-NNNN-NNNN; the joining side
// redeems the slot, connects over WebRTC, and both run the SPAKE2 code
// exchange with the last 8 digits. The session then runs on a second
// connection: the sender dials the receiver. The identity is throwaway.
import { randomBytes, utf8 } from "./crypto/bytes";
import * as wc from "./crypto/webcrypto";
import { accept, dial, Rendezvous, ServerError, type PeerInfo } from "./net";
import { acceptWithCode, buildManifest, initiate, joinWithCode, receive, respond, serve, type Outgoing, type Progress, type Received } from "./session";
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

export type Stage = "connecting" | "waiting" | "exchanging" | "preparing" | "transferring" | "done";

/** A browser side of one code transfer. */
export class CodeTransfer {
  private constructor(
    private rv: Rendezvous,
    private id: wc.Identity,
  ) {}

  peerKey: Uint8Array | null = null;
  peerId = "";

  static async open(): Promise<CodeTransfer> {
    const id = await wc.newIdentity();
    const rv = await Rendezvous.connect(serverUrl(), id);
    await rv.request({ type: "register", endpoints: [], transports: ["webrtc"] });
    return new CodeTransfer(rv, id);
  }

  /** Reserves a slot; returns the code to show and a promise for the exchange. */
  async showCode(): Promise<{ code: string; used: Promise<void> }> {
    const t = await this.rv.request({ type: "ticket_issue", code: true });
    const secret = secretDigits();
    const code = `${t.ticket}-${secret.slice(0, 4)}-${secret.slice(4)}`;
    const used = (async () => {
      const { conn, from } = await accept(this.rv, "", CODE_TTL_MS);
      try {
        this.peerKey = await acceptWithCode(conn, this.id, secret); // one try: the code is burnt either way
        this.peerId = from;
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
      p = (await this.rv.request({ type: "ticket_redeem", ticket: slot })) as unknown as PeerInfo;
    } catch (e) {
      if (e instanceof ServerError && e.code === "not_found") throw new Error("code not found or expired (ask for a new one)", { cause: e });
      throw e;
    }
    if (p.transports?.length && !p.transports.includes("webrtc")) throw new Error("the other side cannot take WebRTC connections");
    const conn = await dial(this.rv, p.device_id);
    try {
      this.peerKey = await joinWithCode(conn, this.id, secret);
      this.peerId = p.device_id;
    } finally {
      await conn.close();
    }
  }

  /** Sends to the peer of the exchange. */
  async send(out: Outgoing, onProgress: (stage: Stage, p?: Progress) => void): Promise<void> {
    onProgress("preparing");
    const m = await buildManifest(this.id, this.peerKey!, out, (bytes, total) => onProgress("preparing", { bytes, total }));
    const signed = JSON.stringify(m);
    const sig = await this.id.sign(utf8(wc.MANIFEST_SIG_CONTEXT + signed));
    const conn = await dial(this.rv, this.peerId);
    try {
      const peer = await initiate(conn, this.id, utf8(m.session_id), this.peerKey!);
      onProgress("transferring", { bytes: 0, total: m.total_size });
      await serve(conn, peer, m, signed, sig, out, (p) => onProgress("transferring", p));
    } finally {
      await conn.close();
    }
    onProgress("done");
  }

  /** Receives one session from the peer of the exchange. */
  async receive(onProgress: (stage: Stage, p?: Progress) => void): Promise<Received> {
    const zstd = await loadZstd();
    const { conn } = await accept(this.rv, this.peerId, CODE_TTL_MS);
    try {
      const { peer } = await respond(conn, this.id, (k) => k.length === this.peerKey!.length && k.every((b, i) => b === this.peerKey![i]));
      const r = await receive(conn, peer, zstd, (p) => onProgress("transferring", p));
      onProgress("done");
      return r;
    } finally {
      await conn.close();
    }
  }

  close() {
    this.rv.close();
  }
}
