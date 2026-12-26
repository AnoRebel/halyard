import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import DesktopDevicesPanel from "../app/components/DesktopDevicesPanel.vue";
import MeasureSettings from "../app/components/MeasureSettings.vue";
import { useMeasureSettings } from "../app/composables/useMeasureSettings";

const core = vi.hoisted(() => ({ SavedPeers: vi.fn(async () => []), Peers: vi.fn(), TestPeer: vi.fn(), RemovePeer: vi.fn(), PeerHistory: vi.fn(), Capabilities: vi.fn(async () => ["grants", "sync"]), Grants: vi.fn(async () => []), Syncs: vi.fn(async () => []) }));
vi.mock("#bindings/mobile", () => ({ Background: { Targets: async () => {} } }));
vi.mock("#bindings/core", () => ({ Service: core }));

const lab = {
  id: "lab1", name: "lab", paired: true, sources: ["lan", "tailscale"],
  connections: [
    { name: "lan", endpoints: [], measurement: { path: "lan", latencyMs: 1.23, at: "" } },
    { name: "tailscale", endpoints: [], error: "timeout" },
    { name: "relay", endpoints: [] },
  ],
};
const stranger = { id: "x", paired: false, sources: ["lan"] };

const panel = () => mount(DesktopDevicesPanel, { global: { stubs: { DeviceMark: true, PeerHistory: true } } });
const conn = (w: ReturnType<typeof panel>, name: string) => w.get(`[data-testid="connection"][data-name="${name}"]`);

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  const s = useMeasureSettings();
  s.latency.value = true;
  s.speed.value = false;
  core.Peers.mockResolvedValue([lab, stranger]);
});

describe("desktop Devices panel", () => {
  it("lists paired devices' connections: latency, unreachable, not measured", async () => {
    const w = panel();
    await flushPromises();
    expect(core.Peers).toHaveBeenCalledWith(true, false);
    expect(w.findAll('[data-testid="device"]')).toHaveLength(1);
    expect(conn(w, "lan").get('[data-testid="latency"]').text()).toContain('"ms":"1.2"');
    expect(conn(w, "tailscale").get('[data-testid="conn-error"]').attributes("title")).toBe("problem.lost");
    expect(conn(w, "relay").text()).toContain("desktop.devices.notMeasured");
  });

  it("tests one connection's speed and shows it", async () => {
    core.TestPeer.mockResolvedValue([{ connection: "relay", measurement: { path: "relay", latencyMs: 40, bytesPerSecond: 2_500_000, at: "" } }]);
    const w = panel();
    await flushPromises();
    await conn(w, "relay").get('[data-testid="test-one"]').trigger("click");
    await flushPromises();
    expect(core.TestPeer).toHaveBeenCalledWith("lab1", "relay");
    expect(conn(w, "relay").get('[data-testid="speed"]').text()).toContain("2.5 MB");
    expect(conn(w, "lan").find('[data-testid="speed"]').exists()).toBe(false);
  });

  it("tests all of a device's connections; a refusal shows on its connection", async () => {
    core.TestPeer.mockResolvedValue([
      { connection: "lan", measurement: { path: "lan", latencyMs: 1, bytesPerSecond: 90_000_000, at: "" } },
      { connection: "tailscale", error: "the peer allows one speed test every 30s: try again in 20s" },
    ]);
    const w = panel();
    await flushPromises();
    await w.get('[data-testid="test-all"]').trigger("click");
    await flushPromises();
    expect(core.TestPeer).toHaveBeenCalledWith("lab1", "");
    expect(conn(w, "lan").get('[data-testid="speed"]').text()).toContain("90.0 MB");
    expect(conn(w, "tailscale").get('[data-testid="conn-error"]').attributes("title")).toBe("problem.tooMany");
  });

  it("a refused test keeps the earlier result and says why", async () => {
    core.TestPeer.mockResolvedValue([{ connection: "lan", error: "the peer allows one speed test every 30s: try again in 20s" }]);
    const w = panel();
    await flushPromises();
    await conn(w, "lan").get('[data-testid="test-one"]').trigger("click");
    await flushPromises();
    expect(conn(w, "lan").get('[data-testid="latency"]').text()).toContain('"ms":"1.2"');
    expect(conn(w, "lan").get('[data-testid="conn-error"]').text()).toBe("problem.tooMany");
  });

  it("lists with the user's settings, kept on this device", async () => {
    const s = mount(MeasureSettings, { global: { config: { globalProperties: { $t: (k: string) => k } } } });
    await s.get('[data-testid="auto-latency"]').setValue(false);
    await s.get('[data-testid="auto-speed"]').setValue(true);
    await flushPromises();
    expect(JSON.parse(localStorage.getItem("halyard.measure")!)).toEqual({ latency: false, speed: true });
    panel();
    await flushPromises();
    expect(core.Peers).toHaveBeenCalledWith(false, true);
  });

  it("unpairs a device only after confirming, then drops it from the list", async () => {
    core.RemovePeer.mockResolvedValue(undefined);
    const w = panel();
    await flushPromises();
    const dialog = w.getComponent({ name: "Dialog" });
    expect(dialog.props("open")).toBe(false);
    await w.get('[data-testid="unpair"]').trigger("click");
    expect(dialog.props("open")).toBe(true);
    expect(dialog.props("title")).toContain('"name":"lab"');

    dialog.vm.$emit("update:open", false); // cancelled
    await flushPromises();
    expect(core.RemovePeer).not.toHaveBeenCalled();
    expect(w.findAll('[data-testid="device"]')).toHaveLength(1);

    await w.get('[data-testid="unpair"]').trigger("click");
    dialog.vm.$emit("confirm");
    await flushPromises();
    expect(core.RemovePeer).toHaveBeenCalledWith("lab1");
    expect(w.findAll('[data-testid="device"]')).toHaveLength(0);
  });

  it("shows a placeholder while the list loads", async () => {
    let answer = (_: unknown) => {};
    core.Peers.mockImplementationOnce(() => new Promise((r) => (answer = r)));
    const w = panel();
    await flushPromises();
    expect(w.find('[data-testid="devices-loading"]').exists()).toBe(true);
    expect(w.find('[data-testid="devices-empty"]').exists()).toBe(false);
    answer([]);
    await flushPromises();
    expect(w.find('[data-testid="devices-loading"]').exists()).toBe(false);
    expect(w.find('[data-testid="devices-empty"]').exists()).toBe(true);
  });

  it("says why when unpairing fails", async () => {
    core.RemovePeer.mockRejectedValue(new Error("disk full"));
    const w = panel();
    await flushPromises();
    await w.get('[data-testid="unpair"]').trigger("click");
    w.getComponent({ name: "Dialog" }).vm.$emit("confirm");
    await flushPromises();
    expect(w.get('[data-testid="devices-failed"]').text()).toContain("problem.space");
    expect(w.find('[data-testid="unpair"]').exists()).toBe(true); // the list stays
  });

  it("shows a device's history on demand and reloads it after a test", async () => {
    core.TestPeer.mockResolvedValue([]);
    const w = panel();
    await flushPromises();
    expect(w.find("peer-history-stub").exists()).toBe(false);
    await w.get('[data-testid="history-toggle"]').trigger("click");
    const h = w.get("peer-history-stub");
    expect(h.attributes("peer")).toBe("lab1");
    expect(w.get('[data-testid="history-toggle"]').attributes("aria-expanded")).toBe("true");
    const before = h.attributes("refresh");
    await w.get('[data-testid="test-all"]').trigger("click");
    await flushPromises();
    expect(w.get("peer-history-stub").attributes("refresh")).not.toBe(before);
    await w.get('[data-testid="history-toggle"]').trigger("click");
    expect(w.find("peer-history-stub").exists()).toBe(false);
  });
});

describe("Devices page", () => {
  it("shows what is shared and synced with each device, and leads to where it's changed", async () => {
    core.Grants.mockResolvedValue([
      { id: "g1", peer: "lab1", name: "Photos", root: "/home/u/Photos", write: false, state: "active" },
      { id: "g2", peer: "lab1", name: "Old", root: "/home/u/Old", state: "revoked" },
      { id: "g3", peer: "other", name: "Private", root: "/home/u/Private", state: "active" },
    ] as never);
    core.Syncs.mockResolvedValue([{ id: "p1", peer: "lab1", root: "/home/u/Notes", enabled: true, skip: ["Big"] }] as never);
    const w = mount(DesktopDevicesPanel, { props: { folders: true }, global: { stubs: { DeviceMark: true, PeerHistory: true } } });
    await flushPromises();
    const shared = w.get('[data-testid="device-grants"]').text();
    expect(shared).toContain("Photos");
    expect(shared).not.toMatch(/Old|Private/);
    expect(w.get('[data-testid="device-sync"]').text()).toMatch(/Notes.*choose\.some/);
    await w.get('[data-testid="device-sync-manage"]').trigger("click");
    expect(w.emitted("manage")).toEqual([["sync"]]);
    expect(w.emitted("ready")).toHaveLength(1);
  });

  it("the start page's panel stays as it was", async () => {
    const w = panel();
    await flushPromises();
    expect(w.find('[data-testid="device-grants"]').exists()).toBe(false);
    expect(core.Grants).not.toHaveBeenCalled();
  });
});
