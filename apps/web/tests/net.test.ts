import { afterEach, describe, expect, it, vi } from "vitest";
import { Rendezvous } from "../app/lib/net";
import type { Identity } from "../app/lib/crypto/webcrypto";

class FakeSocket {
  static last: FakeSocket;
  onclose: ((ev: { reason: string }) => void) | null = null;
  onerror: (() => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  constructor() {
    FakeSocket.last = this;
  }
  send() {}
  close() {}
}

afterEach(() => vi.unstubAllGlobals());

describe("rendezvous connection", () => {
  it("fails what waits for a signal when the connection closes", async () => {
    vi.stubGlobal("WebSocket", FakeSocket);
    const rv = new Rendezvous();
    const opening = (rv as unknown as { open: (u: string, id: Identity, t: string) => Promise<void> }).open("ws://s", {} as Identity, "");
    opening.catch(() => {});
    const waiting = rv.nextSignal(() => true, 600_000);
    FakeSocket.last.onclose!({ reason: "bye" });
    await expect(waiting).rejects.toThrow();
    await expect(rv.nextSignal(() => true, 600_000)).rejects.toThrow();
  });
});
