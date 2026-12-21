import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import DesktopTransfersPanel from "../app/components/DesktopTransfersPanel.vue";

const core = vi.hoisted(() => ({ Sessions: vi.fn(), Pause: vi.fn(), Resume: vi.fn(), Cancel: vi.fn() }));
vi.mock("#bindings/core", () => ({ Service: core }));

const paused = {
  id: "s1", direction: "send", state: "paused", mode: "e2e", total_bytes: 2048,
  peers: [{ id: "lab", name: "lab", state: "paused", bytes: 1024, chunks: 1, path: "lan" }],
  paths: ["/home/u/report.pdf"],
};
const done = { ...paused, id: "s2", state: "completed", peers: [{ ...paused.peers[0]!, state: "completed" }] };

function panel() {
  return mount(DesktopTransfersPanel, { global: { stubs: { DeviceMark: true, Teleport: true } }, attachTo: document.body });
}
const button = (label: string) => [...document.querySelectorAll("button")].find((b) => b.textContent?.includes(label));

beforeEach(() => {
  vi.clearAllMocks();
  core.Sessions.mockResolvedValue([paused, done]);
  core.Cancel.mockImplementation(async () => core.Sessions.mockResolvedValue([done]));
  document.body.innerHTML = "";
});
afterEach(() => vi.useRealTimers());

describe("desktop Transfers panel", () => {
  it("shows each transfer with its path, and no cancel once done", async () => {
    const w = panel();
    await flushPromises();
    const rows = w.findAll('[data-testid="session"]');
    expect(rows).toHaveLength(2);
    expect(rows[0]!.text()).toContain("report.pdf");
    expect(rows[0]!.get('[data-testid="path"]').text()).toContain("desktop.transfers.via");
    expect(rows[0]!.find('[data-testid="cancel"]').exists()).toBe(true);
    expect(rows[1]!.find('[data-testid="cancel"]').exists()).toBe(false);
    w.unmount();
  });

  it("asks before cancelling, keeps the transfer on 'Keep it'", async () => {
    const w = panel();
    await flushPromises();
    await w.get('[data-testid="cancel"]').trigger("click");
    expect(document.body.textContent).toContain("desktop.transfers.cancelSend");
    button("desktop.transfers.keep")!.click();
    await flushPromises();
    expect(core.Cancel).not.toHaveBeenCalled();
    w.unmount();
  });

  it("cancels after confirming and drops the row", async () => {
    const w = panel();
    await flushPromises();
    await w.get('[data-testid="cancel"]').trigger("click");
    button("desktop.transfers.cancelConfirm")!.click();
    await flushPromises();
    expect(core.Cancel).toHaveBeenCalledWith("s1");
    expect(w.findAll('[data-testid="session"]')).toHaveLength(1);
    w.unmount();
  });
});
