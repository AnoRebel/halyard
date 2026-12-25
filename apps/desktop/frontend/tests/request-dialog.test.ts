import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import RequestDialog from "../app/components/RequestDialog.vue";

const core = vi.hoisted(() => ({ Requests: vi.fn(), Answer: vi.fn(), Capabilities: vi.fn(), Files: vi.fn() }));
vi.mock("#bindings/links", () => ({ Service: {} }));
vi.mock("#bindings/core", () => ({ Service: core }));

const req = (session: string) => ({ session, peer: "abcdefghijkl", peer_name: "lab", paired: true, names: ["a", "b"], files: 2, total_bytes: 2048, time: "" });
const dialog = () => document.body.querySelector<HTMLDialogElement>('[data-testid="request-dialog"]');
const press = async (id: string) => {
  dialog()!.querySelector<HTMLElement>(`[data-testid="${id}"]`)!.click();
  await flushPromises();
};
const poll = async () => {
  await vi.advanceTimersByTimeAsync(1000);
  await flushPromises();
};

beforeEach(() => {
  vi.useFakeTimers();
  vi.clearAllMocks();
  document.body.innerHTML = "";
  core.Capabilities.mockResolvedValue(["choose"]);
  core.Requests.mockResolvedValue([]);
  core.Answer.mockImplementation(async () => void core.Requests.mockResolvedValue([]));
});
afterEach(() => vi.useRealTimers());

describe("incoming transfer popup", () => {
  it("opens when a device wants to send, without the focus on Accept, and closes once answered", async () => {
    const w = mount(RequestDialog, { attachTo: document.body, global: { stubs: { DeviceMark: true } } });
    await flushPromises();
    expect(dialog()?.open ?? false).toBe(false);
    core.Requests.mockResolvedValue([req("s1")]);
    await poll();
    expect(dialog()!.open).toBe(true);
    expect(dialog()!.textContent).toContain('desktop.receive.wants {"name":"lab"}');
    expect(dialog()!.querySelector("[autofocus]")!.getAttribute("data-testid")).toBe("request-later");
    await press("accept");
    expect(core.Answer).toHaveBeenCalledWith("s1", true);
    expect(dialog()!.open).toBe(false);
    w.unmount();
  });

  it("stays closed for one put off, and opens again for another", async () => {
    core.Requests.mockResolvedValue([req("s1")]);
    const w = mount(RequestDialog, { attachTo: document.body, global: { stubs: { DeviceMark: true } } });
    await flushPromises();
    await press("request-later");
    await poll();
    expect(core.Answer).not.toHaveBeenCalled();
    expect(dialog()!.open).toBe(false);
    core.Requests.mockResolvedValue([req("s1"), req("s2")]);
    await poll();
    expect(dialog()!.open).toBe(true);
    w.unmount();
  });

  it("waits while another window is open", async () => {
    const other = document.body.appendChild(document.createElement("dialog"));
    other.setAttribute("open", "");
    core.Requests.mockResolvedValue([req("s1")]);
    const w = mount(RequestDialog, { attachTo: document.body, global: { stubs: { DeviceMark: true } } });
    await flushPromises();
    expect(dialog()?.open ?? false).toBe(false);
    other.remove();
    await poll();
    expect(dialog()!.open).toBe(true);
    w.unmount();
  });
});
