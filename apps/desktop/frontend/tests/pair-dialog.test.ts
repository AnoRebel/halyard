import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import PairDialog from "../app/components/PairDialog.vue";
import { usePairing } from "../app/composables/usePairing";

const core = vi.hoisted(() => ({ IssueTicket: vi.fn(), WaitPaired: vi.fn(), PairTicket: vi.fn() }));
const clip = vi.hoisted(() => ({ SetText: vi.fn() }));
const CancelError = vi.hoisted(() => class CancelError extends Error {});
vi.mock("#bindings/links", () => ({ Service: {} }));
vi.mock("#bindings/core", () => ({ Service: core }));
vi.mock("@wailsio/runtime", () => ({ Clipboard: clip, CancelError }));

// A cancellable promise the test settles.
function pending<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const p = new Promise<T>((res, rej) => ((resolve = res), (reject = rej))) as Promise<T> & { cancel: () => void };
  p.cancel = vi.fn(() => reject(new CancelError("cancelled")));
  return Object.assign(p, { resolve, reject });
}

const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
const mountDialog = () => mount(PairDialog, { attachTo: document.body, global: { config: { globalProperties: { $t } }, stubs: { Teleport: true } } });
const q = (id: string) => document.querySelector<HTMLElement>(`[data-testid="${id}"]`);
const input = async (id: string, v: string) => {
  const el = q(id)!.matches("input, textarea") ? q(id)! : q(id)!.querySelector("input, textarea")!;
  (el as HTMLInputElement).value = v;
  el.dispatchEvent(new Event("input"));
  await flushPromises();
};

beforeEach(() => vi.clearAllMocks());
afterEach(() => {
  usePairing().open.value = false;
  document.body.innerHTML = "";
});

describe("Pair a device", () => {
  it("shows this device's link, copies it, and says who paired", async () => {
    const wait = pending<string>();
    core.WaitPaired.mockReturnValue(wait);
    core.IssueTicket.mockResolvedValue({ ticket: "halyard1:x", link: "halyard://pair?t=halyard1%3Ax", expires: "2026-12-21T12:30:00Z" });
    const pairing = usePairing();
    const w = mountDialog();
    pairing.show("show");
    await flushPromises();
    await input("pair-name", " phone ");
    q("pair-create")!.click();
    await flushPromises();
    expect(core.WaitPaired).toHaveBeenCalledBefore(core.IssueTicket);
    expect(core.IssueTicket).toHaveBeenCalledWith("phone");
    expect(q("pair-link")!.textContent).toBe("halyard://pair?t=halyard1%3Ax");
    q("pair-copy")!.click();
    await flushPromises();
    expect(clip.SetText).toHaveBeenCalledWith("halyard://pair?t=halyard1%3Ax");
    const before = pairing.paired.value;
    wait.resolve("abcdefghijklmnop");
    await flushPromises();
    expect(q("pair-done")!.textContent).toContain('"name":"phone"');
    expect(pairing.paired.value).toBe(before + 1);
    w.unmount();
  });

  it("stops waiting when closed", async () => {
    const wait = pending<string>();
    core.WaitPaired.mockReturnValue(wait);
    core.IssueTicket.mockResolvedValue({ ticket: "t", link: "l", expires: "2026-12-21T12:30:00Z" });
    const pairing = usePairing();
    const w = mountDialog();
    pairing.show("show");
    await flushPromises();
    q("pair-create")!.click();
    await flushPromises();
    pairing.open.value = false;
    await flushPromises();
    expect(wait.cancel).toHaveBeenCalled();
    w.unmount();
  });

  it("says so when the wait ends without a pairing", async () => {
    const wait = pending<string>();
    core.WaitPaired.mockReturnValue(wait);
    core.IssueTicket.mockResolvedValue({ ticket: "t", link: "l", expires: "2026-12-21T12:30:00Z" });
    const pairing = usePairing();
    const w = mountDialog();
    pairing.show("show");
    await flushPromises();
    q("pair-create")!.click();
    await flushPromises();
    wait.reject(new Error("the engine stopped before the other device paired"));
    await flushPromises();
    expect(q("pair-done")).toBeNull();
    expect(q("pair-error")!.textContent).toContain("engine stopped");
    w.unmount();
  });

  it("uses a link from the other device, filled in from a halyard:// link", async () => {
    core.PairTicket.mockRejectedValueOnce(new Error("pairing failed: could not reach the device"));
    core.PairTicket.mockResolvedValueOnce({ id: "zyxwvutsrqpo", name: "laptop" });
    const pairing = usePairing();
    const w = mountDialog();
    pairing.show("use", "halyard1:abc");
    await flushPromises();
    await input("pair-name", "laptop");
    q("pair-join")!.click();
    await flushPromises();
    expect(core.PairTicket).toHaveBeenCalledWith("halyard1:abc", "laptop");
    expect(q("pair-error")!.textContent).toContain("could not reach");
    q("pair-join")!.click();
    await flushPromises();
    expect(q("pair-done")!.textContent).toContain('"name":"laptop"');
    w.unmount();
  });

  it("asks about a link that was opened, without its text, and pairs only once confirmed", async () => {
    core.PairTicket.mockResolvedValue({ id: "abcdefghijklmnop", name: "" });
    const w = mountDialog();
    usePairing().show("use", "halyard1:abc");
    await flushPromises();
    expect(q("pair-ask")).not.toBeNull();
    for (const id of ["pair-ticket", "pair-mode"]) expect(q(id)).toBeNull();
    expect(core.PairTicket).not.toHaveBeenCalled();
    q("pair-dismiss")!.click();
    await flushPromises();
    expect(q("pair-ask")).toBeNull();
    usePairing().show("use", "halyard1:abc"); // the same link again
    await flushPromises();
    q("pair-join-form")!.dispatchEvent(new Event("submit", { cancelable: true }));
    await flushPromises();
    expect(core.PairTicket).toHaveBeenCalledWith("halyard1:abc", "");
    expect(q("pair-done")!.textContent).toContain('"name":"abcdefghi"');
    usePairing().show("use", "halyard1:def"); // another link, with the dialog still open
    await flushPromises();
    expect(q("pair-ask")).not.toBeNull();
    w.unmount();
  });

  it("explains a ticket that isn't one, under the field, and joins only with one", async () => {
    core.PairTicket.mockResolvedValue({ id: "zyxwvutsrqpo", name: "" });
    const pairing = usePairing();
    const w = mountDialog();
    pairing.show("use");
    await flushPromises();
    expect(q("pair-join")!.hasAttribute("disabled")).toBe(true); // empty
    const field = () => (q("pair-ticket")!.matches("textarea") ? q("pair-ticket")! : q("pair-ticket")!.querySelector("textarea")!);
    for (const bad of ["hello", "halyard1:", "https://example.com/pair?t=halyard1:abc", "halyard://other?t=halyard1:abc"]) {
      await input("pair-ticket", bad);
      field().dispatchEvent(new Event("blur"));
      await flushPromises();
      expect(field().getAttribute("aria-invalid"), bad).toBe("true");
      expect(document.getElementById(field().getAttribute("aria-describedby")!)!.textContent).toBe("desktop.pair.badTicket");
      expect(q("pair-join")!.hasAttribute("disabled"), bad).toBe(true);
    }
    await input("pair-ticket", " halyard://pair?t=halyard1:ab-c_9 ");
    expect(field().getAttribute("aria-invalid")).toBeNull();
    q("pair-join")!.click();
    await flushPromises();
    expect(core.PairTicket).toHaveBeenCalledWith("halyard://pair?t=halyard1:ab-c_9", "");
    w.unmount();
  });
});
