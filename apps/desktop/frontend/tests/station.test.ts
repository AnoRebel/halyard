import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import DesktopStation from "../app/components/DesktopStation.vue";
import { usePairing } from "../app/composables/usePairing";

const core = vi.hoisted(() => ({ SavedPeers: vi.fn(async () => []), Peers: vi.fn(), Sessions: vi.fn(), PeerHistory: vi.fn(), Size: vi.fn(), Send: vi.fn(), PickFiles: vi.fn(), Requests: vi.fn(async (): Promise<unknown[]> => []) }));
vi.mock("#bindings/core", () => ({ Service: core }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));

const conn = (name: string, latencyMs?: number) => ({ name, measurement: latencyMs ? { latencyMs } : undefined });
const lab = { id: "labxxxxxxxxx", name: "lab", paired: true, sources: ["lan"], connections: [conn("relay", 80), conn("lan", 1.2)] };
const far = { id: "farxxxxxxxxx", name: "far", paired: true, sources: ["tailscale"], connections: [conn("tailscale")] };

function station() {
  return mount(DesktopStation, { global: { stubs: { DeviceMark: true, Teleport: true, ChartFrame: true } }, attachTo: document.body });
}

beforeEach(() => {
  vi.clearAllMocks();
  core.Peers.mockResolvedValue([lab, far]);
  core.Sessions.mockResolvedValue([]);
  core.PeerHistory.mockResolvedValue([]);
  core.Size.mockResolvedValue(0);
  document.body.innerHTML = "";
});

describe("Station", () => {
  it("lists devices with their quickest route, and aims the send pad at the one chosen", async () => {
    const w = station();
    await flushPromises();
    const tiles = w.findAll('[data-testid="device-tile"]');
    expect(tiles.map((t) => t.get('[data-testid="tile-route"]').text())).toEqual(['lan, desktop.devices.latency {"ms":"1.2"}', "tailscale"]);
    expect(tiles[0]!.attributes("aria-pressed")).toBe("true");
    expect(core.Peers.mock.calls).toContainEqual([false, false]); // listed at once, then measured
    expect(core.Peers.mock.calls).toContainEqual([true, false]);
    const pressed = () => w.findAll('[data-testid="peer"]').filter((p) => p.attributes("aria-pressed") === "true").map((p) => p.text());
    expect(pressed()).toEqual([expect.stringContaining("lab")]);
    await tiles[1]!.trigger("click");
    await flushPromises();
    expect(pressed()).toEqual([expect.stringContaining("far")]);
    expect(w.get('[data-testid="station-detail"]').findAll('[data-testid="station-connection"]').map((c) => c.text())).toEqual(["tailscaledesktop.devices.notMeasured"]);
    expect(core.PeerHistory).toHaveBeenLastCalledWith("farxxxxxxxxx");
    w.unmount();
  });

  it("shows a transfer waiting for an answer first, as it has no Receive panel", async () => {
    core.Requests.mockResolvedValueOnce([{ session: "s", peer: "labxxxxxxxxx", peer_name: "lab", paired: true, files: 1, names: ["a.pdf"], total_bytes: 5 }]);
    const w = station();
    await flushPromises();
    const [first] = w.get('[data-testid="layout-station"]').element.children;
    expect(first!.querySelector('[data-testid="request"]')?.textContent).toContain('desktop.receive.wants {"name":"lab"}');
    w.unmount();
  });

  it("aims at a reachable device first", async () => {
    core.Peers.mockResolvedValue([{ ...far, connections: [] }, lab]);
    const w = station();
    await flushPromises();
    expect(w.findAll('[data-testid="device-tile"]')[1]!.attributes("aria-pressed")).toBe("true");
    w.unmount();
  });

  it("a failed latency check keeps the devices on screen and says so; ready comes once", async () => {
    core.Peers.mockImplementation(async (measure: boolean) => {
      if (measure) throw new Error("probe timed out");
      return [lab, far];
    });
    const w = station();
    await flushPromises();
    expect(w.findAll('[data-testid="device-tile"]')).toHaveLength(2);
    expect(w.get('[data-testid="measure-error"]').text()).toContain("problem.lost");
    expect(w.emitted("ready")).toHaveLength(1);
    w.unmount();
  });

  it("without paired devices, explains pairing and opens it", async () => {
    core.Peers.mockResolvedValue([]);
    const w = station();
    await flushPromises();
    expect(w.find('[data-testid="device-tile"]').exists()).toBe(false);
    expect(w.get('[data-testid="station-empty"]').text()).toContain("desktop.station.emptyHint");
    await w.get('[data-testid="station-pair"]').trigger("click");
    expect(usePairing().open.value).toBe(true);
    w.unmount();
  });
});
