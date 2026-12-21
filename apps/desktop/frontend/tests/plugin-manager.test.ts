import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { registerTour, startTour } from "@halyard/ui/app/utils/tour";
import PluginManager from "../app/components/PluginManager.vue";
import { desktopTours } from "../app/utils/tours";

const core = vi.hoisted(() => ({
  Capabilities: vi.fn(), ChooseFolder: vi.fn(),
  Plugins: vi.fn(), InstallPlugin: vi.fn(), ApprovePlugin: vi.fn(), SetPlugin: vi.fn(), RemovePlugin: vi.fn(),
}));
vi.mock("#bindings/core", () => ({ Service: core }));

const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
const global = { config: { globalProperties: { $t } }, stubs: { Teleport: true } };
const plugin = (over = {}) => ({
  name: "peerlist", version: "1.0.0", abi: "halyard.plugin/v1", publisher: "cHVi", sha256: "ab", fingerprint: "F13B-D69E",
  capabilities: ["discovery:provide", "fs:read:/etc/halyard"], approved: ["discovery:provide", "fs:read:/etc/halyard"], enabled: true, ...over,
});

beforeEach(() => {
  vi.clearAllMocks();
  core.Capabilities.mockResolvedValue(["send", "plugins"]);
  core.Plugins.mockResolvedValue([
    plugin(),
    plugin({ name: "hook", enabled: false, approved: [], pending: ["session:hook:*"] }),
    plugin({ name: "crashy", enabled: false, error: "3 faults in a row" }),
  ]);
});
afterEach(() => {
  document.querySelector(".driver-popover")?.remove();
  document.body.innerHTML = "";
  localStorage.clear();
});

describe("plugin manager", () => {
  it("shows each plugin's state, what it may do, why it stopped, and its publisher", async () => {
    const w = mount(PluginManager, { global });
    await flushPromises();
    expect(w.get('[data-testid="plugin-state-peerlist"]').text()).toBe("desktop.plugins.state.on");
    expect(w.get('[data-testid="plugin-state-hook"]').text()).toBe("desktop.plugins.state.waiting");
    expect(w.get('[data-testid="plugin-state-crashy"]').text()).toBe("desktop.plugins.state.stopped");
    const peerlist = w.get('[data-testid="plugin-peerlist"]').text();
    expect(peerlist).toContain('desktop.plugins.cap.fs:read {"arg":"/etc/halyard"}');
    expect(peerlist).toContain("desktop.plugins.cap.discovery:provide");
    expect(peerlist).toContain("F13B-D69E");
    expect(w.get('[data-testid="plugin-error-crashy"]').text()).toContain("3 faults in a row");
    // Nothing to switch on before approval: only review.
    expect(w.find('[data-testid="plugin-on-hook"]').exists()).toBe(false);
    expect(w.find('[data-testid="plugin-approve-hook"]').exists()).toBe(true);
    expect(w.emitted("ready")).toHaveLength(1);
  });

  it("installs from a folder and asks for approval at once, listing what it wants", async () => {
    core.ChooseFolder.mockResolvedValue("/home/u/hook");
    core.InstallPlugin.mockResolvedValue(plugin({ name: "hook", enabled: false, approved: [], pending: ["session:hook:*", "net:dial:example.org:443"] }));
    core.ApprovePlugin.mockResolvedValue(plugin({ name: "hook" }));
    const w = mount(PluginManager, { global });
    await flushPromises();
    await w.get('[data-testid="plugin-install"]').trigger("click");
    await flushPromises();
    expect(core.InstallPlugin).toHaveBeenCalledWith("/home/u/hook");
    const asks = w.get('[data-testid="plugin-asks"]').text();
    expect(asks).toContain("desktop.plugins.cap.session:hook-any");
    expect(asks).toContain('desktop.plugins.cap.net:dial {"arg":"example.org:443"}');
    expect(core.ApprovePlugin).not.toHaveBeenCalled(); // nothing runs before you confirm
    w.getComponent({ name: "Dialog" }).vm.$emit("confirm");
    await flushPromises();
    expect(core.ApprovePlugin).toHaveBeenCalledWith("hook");
  });

  it("approves a waiting plugin, turns one off, and removes one after confirming", async () => {
    core.ApprovePlugin.mockResolvedValue(plugin({ name: "hook" }));
    core.SetPlugin.mockResolvedValue(plugin({ enabled: false }));
    const w = mount(PluginManager, { global });
    await flushPromises();
    await w.get('[data-testid="plugin-approve-hook"]').trigger("click");
    w.getComponent({ name: "Dialog" }).vm.$emit("confirm");
    await flushPromises();
    expect(core.ApprovePlugin).toHaveBeenCalledWith("hook");

    await w.get('[data-testid="plugin-on-peerlist"]').setValue(false);
    await flushPromises();
    expect(core.SetPlugin).toHaveBeenCalledWith("peerlist", false);

    await w.get('[data-testid="plugin-remove-crashy"]').trigger("click");
    expect(core.RemovePlugin).not.toHaveBeenCalled();
    w.findAllComponents({ name: "Dialog" }).at(-1)!.vm.$emit("confirm");
    await flushPromises();
    expect(core.RemovePlugin).toHaveBeenCalledWith("crashy");
    expect(core.Plugins).toHaveBeenCalledTimes(4); // reloaded after each change
  });

  it("shows an error from the core", async () => {
    core.SetPlugin.mockRejectedValue(new Error("no plugin named peerlist"));
    const w = mount(PluginManager, { global });
    await flushPromises();
    await w.get('[data-testid="plugin-on-peerlist"]').setValue(false);
    await flushPromises();
    expect(w.get('[role="alert"]').text()).toContain("no plugin named peerlist");
  });
});

describe("without plugins in the core", () => {
  it("shows a note instead, and never starts the tour", async () => {
    core.Capabilities.mockResolvedValue(["send"]);
    registerTour("desktop-plugins", desktopTours["desktop-plugins"]!);
    const w = mount(PluginManager, { global });
    await flushPromises();
    expect(w.find('[data-testid="plugins-unavailable"]').exists()).toBe(true);
    expect(w.find('[data-testid="plugin-manager"]').exists()).toBe(false);
    expect(w.emitted("ready")).toBeUndefined();
    expect(core.Plugins).not.toHaveBeenCalled();
  });

  it("with them, the tour runs once on the first visit and explains approval", async () => {
    registerTour("desktop-plugins", desktopTours["desktop-plugins"]!);
    const w = mount(PluginManager, { global, attachTo: document.body });
    await flushPromises();
    const d = startTour("desktop-plugins", (k) => k);
    expect(d).not.toBeNull();
    expect(document.querySelector(".driver-popover")?.textContent).toContain("tours.desktop-plugin-install");
    d!.destroy();
    expect(startTour("desktop-plugins", (k) => k)).toBeNull();
    expect(desktopTours["desktop-plugins"]!.map((s) => s.text)).toContain("tours.desktop-plugin-list.text");
    w.unmount();
  });
});
