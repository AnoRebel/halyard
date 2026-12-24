// The browser's side of the rendezvous protocol (core/pkg/proto) and of
// WebRTC transport (core/pkg/rendezvous/webrtc.go): a WebSocket control
// connection, non-trickle offer/answer through it, and a byte stream over
// the "halyard" data channel. The Go code is the reference.
import { b64, b64url, buf, concat, randomBytes, unb64, utf8 } from "./crypto/bytes";
import type { Identity } from "./crypto/webcrypto";
import * as v from "valibot";
import { Challenge, type PeerReply, SdpData, ServerError as ServerErrorMsg, ServerMsg, Signal as SignalMsg, Welcome, checkServer } from "./schemas";

const AUTH_LABEL = "halyard/rendezvous/v1";

/** A protocol error the server returned ({type: "error"}). */
export class ServerError extends Error {
  constructor(
    public code: string,
    message: string,
  ) {
    super(message);
  }
}

type Msg = Record<string, unknown> & { type: string; id?: string };

export type PeerInfo = v.InferOutput<typeof PeerReply>;

export interface Signal {
  from: string;
  kind: string;
  data: { session: string; sdp: string };
}

/** A signed-in control connection to halyard-server. */
export class Rendezvous {
  deviceId = "";
  stun = "";
  private ws!: WebSocket;
  private seq = 0;
  private pending = new Map<string, { ok: (m: Msg) => void; fail: (e: Error) => void }>();
  private signalWaiters: { match: (s: Signal) => boolean; ok: (s: Signal) => void; fail: (e: Error) => void }[] = [];
  private signals: Signal[] = [];
  private closed: Error | null = null;

  /** Connects and signs in with id (a throwaway identity for anonymous use). */
  static async connect(url: string, id: Identity, token = ""): Promise<Rendezvous> {
    const r = new Rendezvous();
    await r.open(url, id, token);
    return r;
  }

  private open(url: string, id: Identity, token: string): Promise<void> {
    return new Promise((resolve, reject) => {
      const ws = new WebSocket(url);
      this.ws = ws;
      let stage: "challenge" | "welcome" | "ready" = "challenge";
      const unreachable = new Error(`cannot reach the Halyard server (${url}). The browser needs it to find the other side: it cannot transfer over the local network alone. Try again later, or use the CLI or desktop app, which can.`);
      ws.onerror = () => reject(unreachable);
      ws.onclose = (ev) => {
        // Closed before the server said anything: as good as unreachable.
        this.closed = stage === "challenge" ? unreachable : new Error(ev.reason || "the server connection closed");
        if (stage !== "ready") reject(this.closed);
        for (const p of this.pending.values()) p.fail(this.closed);
        this.pending.clear();
        for (const w of this.signalWaiters.splice(0)) w.fail(this.closed);
      };
      const handle = async (data: string) => {
        const m = checkServer(ServerMsg, data, "server message");
        if (stage === "challenge") {
          if (m.type !== "challenge") return reject(new Error("unexpected first message"));
          const ch = checkServer(Challenge, m, "challenge");
          if (ch.token_required && !token) {
            ws.close();
            return reject(new ServerError("unauthorized", "this server requires an instance token"));
          }
          const sig = await id.sign(concat(utf8(AUTH_LABEL), unb64(ch.nonce)));
          this.raw({ type: "auth", key: b64(id.publicKey), sig: b64(sig), ...(token ? { token } : {}) });
          stage = "welcome";
          return;
        }
        if (stage === "welcome") {
          if (m.type === "error") {
            const e = checkServer(ServerErrorMsg, m, "error");
            return reject(new ServerError(e.code, e.message));
          }
          const w = checkServer(Welcome, m, "welcome");
          this.deviceId = w.device_id;
          this.stun = w.stun;
          stage = "ready";
          return resolve();
        }
        this.dispatch(m as Msg);
      };
      // A message that doesn't fit ends the connection (and what waits on it).
      ws.onmessage = (ev) =>
        handle(String(ev.data)).catch((e: Error) => {
          if (stage !== "ready") reject(e);
          ws.close(4000, e.message.slice(0, 120));
        });
    });
  }

  private raw(m: Msg) {
    this.ws.send(JSON.stringify({ v: 1, ...m }));
  }

  private dispatch(m: Msg) {
    if (m.id && this.pending.has(m.id)) {
      const p = this.pending.get(m.id)!;
      this.pending.delete(m.id);
      if (m.type !== "error") return p.ok(m);
      const e = checkServer(ServerErrorMsg, m, "error");
      p.fail(new ServerError(e.code, e.message));
      return;
    }
    if (m.type === "signal") {
      // Anyone may signal this device: one that doesn't fit is dropped, not fatal.
      const r = v.safeParse(v.intersect([SignalMsg, v.looseObject({ data: SdpData })]), m);
      if (!r.success) return console.warn("ignored an invalid signal");
      const s: Signal = { from: r.output.from, kind: r.output.kind, data: r.output.data };
      const i = this.signalWaiters.findIndex((w) => w.match(s));
      if (i >= 0) this.signalWaiters.splice(i, 1)[0]!.ok(s);
      else this.signals.push(s);
    }
  }

  /** Sends a request and waits for its reply. */
  request(m: Msg): Promise<Msg> {
    if (this.closed) return Promise.reject(this.closed);
    const id = String(++this.seq);
    return new Promise((ok, fail) => {
      this.pending.set(id, { ok, fail });
      this.raw({ ...m, id });
    });
  }

  signal(to: string, kind: string, data: unknown) {
    this.raw({ type: "signal", to, kind, data });
  }

  /** The next signal matching match (queued ones first). */
  nextSignal(match: (s: Signal) => boolean, timeoutMs: number): Promise<Signal> {
    const i = this.signals.findIndex(match);
    if (i >= 0) return Promise.resolve(this.signals.splice(i, 1)[0]!);
    if (this.closed) return Promise.reject(this.closed);
    return new Promise((ok, fail) => {
      const w = { match, ok: (s: Signal) => (clearTimeout(t), ok(s)), fail: (e: Error) => (clearTimeout(t), fail(e)) };
      const t = setTimeout(() => {
        this.signalWaiters.splice(this.signalWaiters.indexOf(w), 1);
        fail(new Error("the other side did not connect in time"));
      }, timeoutMs);
      this.signalWaiters.push(w);
    });
  }

  close() {
    this.ws.close();
  }
}

/** A reliable byte stream (what the session protocol runs on). */
export interface Conn {
  /** The channel binding the session handshake signs. */
  binding: Uint8Array;
  read(n: number): Promise<Uint8Array>;
  write(b: Uint8Array): Promise<void>;
  close(): Promise<void>;
}

// Data-channel framing as in the Go transport: messages of at most 16 KiB;
// writes wait while more than 1 MiB is queued, until below 256 KiB.
const DC_MESSAGE = 16 << 10;
const DC_HIGH = 1 << 20;
const DC_LOW = 256 << 10;
const DC_LABEL = "halyard";

class DataChannelConn implements Conn {
  private queue: Uint8Array[] = [];
  private queued = 0;
  private wake: (() => void) | null = null;
  private eof = false;

  constructor(
    private pc: RTCPeerConnection,
    private dc: RTCDataChannel,
    public binding: Uint8Array,
  ) {
    dc.binaryType = "arraybuffer";
    dc.bufferedAmountLowThreshold = DC_LOW;
    dc.onmessage = (ev) => {
      const b = new Uint8Array(ev.data as ArrayBuffer);
      this.queue.push(b);
      this.queued += b.length;
      this.wake?.();
    };
    dc.onclose = this.ended;
    // The channel itself doesn't close when the other side is just gone.
    pc.addEventListener("connectionstatechange", () => pc.connectionState === "failed" && this.ended());
    globalThis.addEventListener?.("pagehide", this.leave);
  }
  private ended = () => {
    this.eof = true;
    this.wake?.();
  };
  /** This tab closes: tell the other side now, instead of letting it find out. */
  private leave = () => this.pc.close();

  async read(n: number): Promise<Uint8Array> {
    while (this.queued < n) {
      if (this.eof) throw new Error("the connection closed");
      await new Promise<void>((r) => (this.wake = r));
      this.wake = null;
    }
    const out = new Uint8Array(n);
    let o = 0;
    while (o < n) {
      const head = this.queue[0]!;
      const take = Math.min(head.length, n - o);
      out.set(head.subarray(0, take), o);
      o += take;
      if (take === head.length) this.queue.shift();
      else this.queue[0] = head.subarray(take);
    }
    this.queued -= n;
    return out;
  }

  async write(b: Uint8Array): Promise<void> {
    for (let o = 0; o < b.length; o += DC_MESSAGE) {
      while (this.dc.bufferedAmount > DC_HIGH) {
        if (this.dc.readyState !== "open") throw new Error("the connection closed");
        await new Promise<void>((r) => {
          const t = setTimeout(r, 100); // the low event can race the check
          this.dc.onbufferedamountlow = () => (clearTimeout(t), r());
        });
      }
      if (this.dc.readyState !== "open") throw new Error("the connection closed");
      this.dc.send(buf(b.subarray(o, o + DC_MESSAGE)));
    }
  }

  /** Waits (≤ 3 s) for queued data to leave, then closes. */
  async close(): Promise<void> {
    globalThis.removeEventListener?.("pagehide", this.leave);
    const until = Date.now() + 3000;
    while (this.dc.bufferedAmount > 0 && this.dc.readyState === "open" && Date.now() < until) {
      await new Promise((r) => setTimeout(r, 5));
    }
    this.dc.close(); // the peer reads EOF and closes its side too
    const closing = Date.now() + 3000;
    while (!this.eof && Date.now() < closing) await new Promise((r) => setTimeout(r, 10));
    this.pc.close();
  }
}

/** The first a=fingerprint of an SDP, normalized like the Go side. */
export function sdpFingerprint(sdp: string): string {
  for (const line of sdp.split("\n")) {
    const t = line.trim();
    if (t.startsWith("a=fingerprint:")) {
      const [alg = "", hex = ""] = t.slice("a=fingerprint:".length).trim().split(" ");
      return alg.toLowerCase() + " " + hex.toUpperCase();
    }
  }
  return "";
}

/** SHA-256 over both DTLS fingerprints: the channel binding of a WebRTC connection. */
export async function fingerprintBinding(offerSdp: string, answerSdp: string): Promise<Uint8Array> {
  const fo = sdpFingerprint(offerSdp);
  const fa = sdpFingerprint(answerSdp);
  if (!fo || !fa) throw new Error("WebRTC: SDP without a DTLS fingerprint");
  return new Uint8Array(await crypto.subtle.digest("SHA-256", buf(utf8(`halyard/webrtc/v1\n${fo}\n${fa}`))));
}

function newPC(rv: Rendezvous): RTCPeerConnection {
  return new RTCPeerConnection({ iceServers: rv.stun ? [{ urls: "stun:" + rv.stun }] : [] });
}

/** Sets d as the local description and waits for every ICE candidate (non-trickle). */
async function gathered(pc: RTCPeerConnection, d: RTCSessionDescriptionInit): Promise<string> {
  await pc.setLocalDescription(d);
  if (pc.iceGatheringState !== "complete") {
    await new Promise<void>((r) => {
      const t = setTimeout(r, 10000);
      pc.addEventListener("icegatheringstatechange", () => {
        if (pc.iceGatheringState === "complete") {
          clearTimeout(t);
          r();
        }
      });
    });
  }
  return pc.localDescription!.sdp;
}

function opened(dc: RTCDataChannel, pc: RTCPeerConnection): Promise<void> {
  if (dc.readyState === "open") return Promise.resolve();
  return new Promise((ok, fail) => {
    const t = setTimeout(() => fail(new Error("WebRTC: no connection (a firewall may block it)")), 30000);
    dc.onopen = () => (clearTimeout(t), ok());
    pc.addEventListener("connectionstatechange", () => {
      if (pc.connectionState === "failed") {
        clearTimeout(t);
        fail(new Error("WebRTC: the connection failed"));
      }
    });
  });
}

/** Opens a data channel to device peerId. */
export async function dial(rv: Rendezvous, peerId: string): Promise<Conn> {
  const pc = newPC(rv);
  try {
    const dc = pc.createDataChannel(DC_LABEL); // ordered, reliable
    const offer = await gathered(pc, await pc.createOffer());
    const session = b64url(randomBytes(12));
    const reply = rv.nextSignal((s) => s.kind === "answer" && s.from === peerId && s.data?.session === session, 30000);
    rv.signal(peerId, "offer", { session, sdp: offer });
    const ans = await reply;
    await pc.setRemoteDescription({ type: "answer", sdp: ans.data.sdp });
    await opened(dc, pc);
    return new DataChannelConn(pc, dc, await fingerprintBinding(offer, ans.data.sdp));
  } catch (e) {
    pc.close();
    throw e;
  }
}

/** Waits for a data channel opened by from (any device when from is ""). */
export async function accept(rv: Rendezvous, from: string, timeoutMs: number): Promise<{ conn: Conn; from: string }> {
  const s = await rv.nextSignal((s) => s.kind === "offer" && (!from || s.from === from), timeoutMs);
  const pc = newPC(rv);
  try {
    const channel = new Promise<RTCDataChannel>((r) => {
      pc.ondatachannel = (ev) => ev.channel.label === DC_LABEL && r(ev.channel);
    });
    await pc.setRemoteDescription({ type: "offer", sdp: s.data.sdp });
    const answer = await gathered(pc, await pc.createAnswer());
    rv.signal(s.from, "answer", { session: s.data.session, sdp: answer });
    const dc = await channel;
    await opened(dc, pc);
    return { conn: new DataChannelConn(pc, dc, await fingerprintBinding(s.data.sdp, answer)), from: s.from };
  } catch (e) {
    pc.close();
    throw e;
  }
}
