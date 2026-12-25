import { mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import ErrorMessage from "../app/components/ErrorMessage.vue";
import InfoTip from "../app/components/InfoTip.vue";
import { PROBLEMS, problemOf } from "../app/utils/problem";
import en from "../locales/en.json";

describe("what an error tells people", () => {
  // As the engine, the server and the browser word them.
  it.each([
    ["pairing: wrong code", "code"],
    ["code not found or expired (ask for a new one)", "code"],
    ["pairing: code or ticket already used", "code"],
    ['"12" is not a code (it looks like 17-4821-7703)', "codeFormat"],
    ["pairing: not a Halyard ticket", "linkBad"],
    ["pairing: unsupported or invalid ticket", "linkBad"],
    ["not a halyard:// link", "linkBad"],
    ["this drop does not exist or has expired", "linkGone"],
    ["the drop link's key (after #) is missing or damaged", "linkBroken"],
    ["chunk 3 does not decrypt (wrong link key or damaged drop)", "linkBroken"],
    ["transfer: recipient declined", "declined"],
    ["no transport path reached the peer", "unreachable"],
    ["cannot reach adptdfprn (lan: timeout: no recent network activity; relay: rendezvous: dial tcp: connection refused): no transport path reached the peer", "unreachable"],
    ["could not reach the device at any address in the ticket: timeout: no recent network activity", "unreachable"],
    ["WebRTC: no connection (a firewall may block it)", "unreachable"],
    ["the connection closed", "lost"],
    ["timeout: no recent network activity", "lost"],
    ["cannot reach the Halyard server (wss://x/v1/ws). The browser needs it", "server"],
    ["rendezvous: websocket: EOF; https: dial tcp: connection refused", "server"],
    ["rendezvous: unauthorized", "serverRefused"],
    ["codes need a server: use --server (or HALYARD_SERVER)", "noServer"],
    ["the peer allows one speed test every 30s: try again in 12s", "tooMany"],
    ["write /x: no space left on device", "space"],
    ["open /x: permission denied", "denied"],
    ["open /x: no such file or directory", "missing"],
    ["transfer: source file changed since the session was prepared", "changed"],
    ["session authentication failed", "identity"],
    ["chunk failed authentication", "damaged"],
    ["update: the release signature is not valid for this key", "updateUnsafe"],
    ["the two devices' conflict policies disagree (prefer-local on one side needs prefer-remote on the other)", "syncPolicy"],
    ["cannot receive on port 47777: listen udp :47777: bind: address already in use", "busy"],
    ["flux capacitor", "unknown"],
  ])("%s", (error, kind) => expect(problemOf(error)).toBe(kind));

  it("has words for every kind", () => expect(Object.keys(en.problem).sort()).toEqual([...PROBLEMS].sort()));

  it("keeps the original under Details, closed", () => {
    const w = mount(ErrorMessage, { props: { error: "pairing: wrong code", title: "Couldn't pair" } });
    expect(w.get('[data-testid="problem"]').text()).toContain("code");
    expect(w.get('[data-testid="problem"]').text()).not.toContain("pairing:");
    const details = w.get("details");
    expect(details.attributes("open")).toBeUndefined();
    expect(details.text()).toContain("pairing: wrong code");
    expect(w.text()).toContain("Couldn't pair");
  });
});

it("an info icon says what it is about, and holds the detail", () => {
  const w = mount(InfoTip, { props: { about: "Privacy", text: "Locked with keys only the two devices have." }, attachTo: document.body });
  expect(w.get("button").text()).toContain("Privacy");
  expect(document.body.textContent).toContain("Locked with keys");
  w.unmount();
});
