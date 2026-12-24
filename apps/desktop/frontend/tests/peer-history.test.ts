import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import PeerHistory from "../app/components/PeerHistory.vue";

const core = vi.hoisted(() => ({ PeerHistory: vi.fn() }));
vi.mock("#bindings/core", () => ({ Service: core }));

const at = (min: number) => new Date(Date.UTC(2026, 11, 21, 10, min)).toISOString();
const history = [
  { at: at(0), connection: "lan", latencyMs: 1.2 },
  { at: at(1), connection: "lan", latencyMs: 1.4, bytesPerSecond: 80e6 },
  { at: at(2), connection: "relay", latencyMs: 40 },
];
const view = (props: Record<string, unknown> = {}) => mount(PeerHistory, { props: { peer: "lab1", name: "lab", ...props } });
const table = (w: ReturnType<typeof view>, id: string) =>
  w.get(`[data-testid="${id}"] [data-testid="chart-table"]`).findAll("tr").map((r) => r.findAll("th,td").map((c) => c.text()));

beforeEach(() => {
  vi.clearAllMocks();
  core.PeerHistory.mockResolvedValue(history);
});

describe("peer history", () => {
  it("charts latency and speed with one line per connection", async () => {
    const w = view();
    await flushPromises();
    expect(core.PeerHistory).toHaveBeenCalledWith("lab1");
    const lat = table(w, "history-latency");
    expect(lat[0]).toEqual(["desktop.devices.when", "lan", "relay"]);
    expect(lat).toHaveLength(4); // a row per time
    expect(lat[1]?.[1]).toBe("1.2 ms");
    expect(lat[3]?.[2]).toBe("40.0 ms");
    const spd = table(w, "history-speed");
    // Every connection in both, in the same order, so colours match; the relay had no speed test.
    expect(spd[0]).toEqual(["desktop.devices.when", "lan", "relay"]);
    expect(spd).toHaveLength(2);
    expect(spd[1]?.[2]).toBe("");
    expect(w.find('[data-testid="history-no-speed"]').exists()).toBe(false);
  });

  it("says when there are no speed tests yet", async () => {
    core.PeerHistory.mockResolvedValue([history[0]]);
    const w = view();
    await flushPromises();
    expect(w.find('[data-testid="history-latency"]').exists()).toBe(true);
    expect(w.find('[data-testid="history-speed"]').exists()).toBe(false);
    expect(w.find('[data-testid="history-no-speed"]').exists()).toBe(true);
  });

  it("says when nothing is kept yet", async () => {
    core.PeerHistory.mockResolvedValue([]);
    const w = view();
    await flushPromises();
    expect(w.find('[data-testid="history-empty"]').exists()).toBe(true);
    expect(w.find('[data-testid="history-latency"]').exists()).toBe(false);
  });

  it("reloads after a test and shows a failure", async () => {
    const w = view({ refresh: 0 });
    await flushPromises();
    core.PeerHistory.mockRejectedValue(new Error("not paired"));
    await w.setProps({ refresh: 1 });
    await flushPromises();
    expect(core.PeerHistory).toHaveBeenCalledTimes(2);
    expect(w.get('[role="alert"]').text()).toContain("not paired");
  });
});
