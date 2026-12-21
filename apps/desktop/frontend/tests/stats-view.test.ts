import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { registerTour, startTour } from "@halyard/ui/app/utils/tour";
import StatsView from "../app/components/StatsView.vue";
import { desktopTours } from "../app/utils/tours";

const core = vi.hoisted(() => ({ Capabilities: vi.fn(), Stats: vi.fn(), SetStatsSettings: vi.fn(), ClearStats: vi.fn(), ExportStats: vi.fn() }));
vi.mock("#bindings/core", () => ({ Service: core }));

const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
const global = { config: { globalProperties: { $t } }, stubs: { Teleport: true } };
const row = (over = {}) => ({
  start: "2026-12-21T10:00:00Z", end: "2026-12-21T10:00:04Z", direction: "send", recipients: 1, bytes: 3_000_000, chunks: 1, duration_ms: 4000, path: "lan", mode: "e2e", result: "completed", ...over,
});
const stats = (over = {}) => ({
  settings: { enabled: true, include_anonymous: false },
  totals: { sessions: 2, completed: 1, failed: 1, bytes_sent: 3_000_000, bytes_received: 250 },
  rows: [row(), row({ end: "2026-12-21T11:00:00Z", direction: "receive", bytes: 250, path: "relay", anonymous: true, result: "failed" })],
  ...over,
});

beforeEach(() => {
  vi.clearAllMocks();
  core.Capabilities.mockResolvedValue(["send", "stats"]);
  core.Stats.mockResolvedValue(stats());
});
afterEach(() => {
  document.querySelector(".driver-popover")?.remove();
  document.body.innerHTML = "";
  localStorage.clear();
});

describe("stats view", () => {
  it("shows the totals and the latest runs, newest first", async () => {
    const w = mount(StatsView, { global });
    await flushPromises();
    expect(w.get('[data-testid="stats-sessions"]').text()).toBe("2");
    expect(w.get('[data-testid="stats-failed"]').text()).toBe("1");
    expect(w.get('[data-testid="stats-sent"]').text()).toBe("3.0 MB");
    expect(w.get('[data-testid="stats-received"]').text()).toBe("250 B");
    expect(w.findAll('[data-testid="stats-rows"] th').map((h) => h.text())).toEqual(["when", "direction", "size", "duration", "path", "result"].map((c) => `desktop.stats.col.${c}`));
    const rows = w.findAll('[data-testid="stats-rows"] tbody tr');
    expect(rows).toHaveLength(2);
    expect(rows[0]!.text()).toContain('desktop.stats.anonDir {"dir":"desktop.stats.dir.receive"}');
    expect(rows[0]!.text()).toContain("desktop.stats.result.failed");
    expect(w.emitted("ready")).toHaveLength(1);
  });

  it("searches, filters and pages through every recorded transfer", async () => {
    const many = Array.from({ length: 23 }, (_, i) =>
      row({ end: `2026-12-${String(1 + (i % 20)).padStart(2, "0")}T10:00:04Z`, path: i % 2 ? "relay" : "lan", result: i === 5 ? "failed" : "completed" }),
    );
    core.Stats.mockResolvedValue(stats({ rows: many }));
    const w = mount(StatsView, { global });
    await flushPromises();
    const body = () => w.findAll('[data-testid="stats-rows"] tbody tr');
    expect(body()).toHaveLength(10); // 10 to a page
    expect(body()[0]!.find("td").text()).toContain("Dec 20"); // newest first, though the file isn't in time order
    expect(w.get('[data-testid="stats-showing"]').text()).toBe('desktop.stats.showing {"from":1,"to":10,"n":23}');
    w.getComponent({ name: "Pagination" }).vm.$emit("update:page", 3);
    await flushPromises();
    expect(body()).toHaveLength(3);
    // a filter narrows the rows and goes back to page 1
    w.findAllComponents({ name: "Select" })[2]!.vm.$emit("update:modelValue", "lan");
    await flushPromises();
    expect(w.get('[data-testid="stats-showing"]').text()).toBe('desktop.stats.showing {"from":1,"to":10,"n":12}');
    expect(body().every((r) => r.text().includes("lan"))).toBe(true);
    // the search matches the shown text
    await w.get('input[type="search"]').setValue("failed");
    await flushPromises();
    expect(body()).toHaveLength(0);
    expect(w.find('[data-testid="stats-no-match"]').exists()).toBe(true); // the one failure went by relay
    w.findAllComponents({ name: "Select" })[2]!.vm.$emit("update:modelValue", "all");
    await flushPromises();
    expect(body()).toHaveLength(1);
    expect(w.find('[data-testid="stats-pages"]').exists()).toBe(false); // one page needs no pager
  });

  it("exports every row as CSV or JSON, and says where it saved them", async () => {
    core.ExportStats.mockResolvedValueOnce("/home/u/halyard-statistics.csv").mockResolvedValueOnce("");
    const w = mount(StatsView, { global });
    await flushPromises();
    await w.get('[data-testid="stats-export-csv"]').trigger("click");
    await flushPromises();
    expect(core.ExportStats).toHaveBeenCalledWith("csv");
    expect(w.get('[data-testid="stats-saved"]').text()).toContain("/home/u/halyard-statistics.csv");
    await w.get('[data-testid="stats-export-json"]').trigger("click"); // cancelled in the dialog
    await flushPromises();
    expect(core.ExportStats).toHaveBeenLastCalledWith("json");
    expect(w.find('[data-testid="stats-saved"]').exists()).toBe(false);
  });

  it("clears every row only after confirming", async () => {
    core.ClearStats.mockResolvedValue(undefined);
    const w = mount(StatsView, { global });
    await flushPromises();
    core.Stats.mockResolvedValue(stats({ rows: [], totals: { sessions: 0, completed: 0, failed: 0, bytes_sent: 0, bytes_received: 0 } }));
    await w.get('[data-testid="stats-clear"]').trigger("click");
    expect(core.ClearStats).not.toHaveBeenCalled();
    w.getComponent({ name: "Dialog" }).vm.$emit("confirm");
    await flushPromises();
    expect(core.ClearStats).toHaveBeenCalledOnce();
    expect(w.get('[data-testid="stats-empty"]').text()).toBe("desktop.stats.emptyOn");
    expect(w.find('[data-testid="stats-clear"]').exists()).toBe(false);
  });

  it("turns statistics on and off, and anonymous runs only while on", async () => {
    core.Stats.mockResolvedValue(stats({ settings: { enabled: false, include_anonymous: false }, rows: [] }));
    core.SetStatsSettings.mockResolvedValue({});
    const w = mount(StatsView, { global });
    await flushPromises();
    expect(w.get('[data-testid="stats-empty"]').text()).toBe("desktop.stats.emptyOff");
    expect(w.get('[data-testid="stats-anonymous"]').attributes("disabled")).toBeDefined();
    await w.get('[data-testid="stats-on"]').setValue(true);
    await flushPromises();
    expect(core.SetStatsSettings).toHaveBeenCalledWith({ enabled: true, include_anonymous: false });
  });

  it("is hidden, with a note and no tour, when the core can't keep statistics", async () => {
    core.Capabilities.mockResolvedValue(["send"]);
    registerTour("desktop-stats", desktopTours["desktop-stats"]!);
    const w = mount(StatsView, { global });
    await flushPromises();
    expect(w.find('[data-testid="stats-unavailable"]').exists()).toBe(true);
    expect(w.find('[data-testid="stats-view"]').exists()).toBe(false);
    expect(core.Stats).not.toHaveBeenCalled();
    expect(w.emitted("ready")).toBeUndefined();
  });

  it("with them, the tour runs once on the first visit", async () => {
    registerTour("desktop-stats", desktopTours["desktop-stats"]!);
    mount(StatsView, { global, attachTo: document.body });
    await flushPromises();
    const d = startTour("desktop-stats", (k) => k);
    expect(d).not.toBeNull();
    expect(document.querySelector(".driver-popover")?.textContent).toContain("tours.desktop-stats-settings");
    d!.destroy();
    expect(startTour("desktop-stats", (k) => k)).toBeNull();
  });

  it("charts bytes sent and received per day, and runs by result, with the values in a table", async () => {
    const at = (day: string) => ({ start: `${day}T11:00:00Z`, end: `${day}T12:00:00Z` }); // midday: the same local day anywhere
    core.Stats.mockResolvedValue(
      stats({
        rows: [
          row({ ...at("2026-12-19"), bytes: 1000 }),
          row({ ...at("2026-12-20"), bytes: 2000 }),
          row({ ...at("2026-12-20"), direction: "receive", bytes: 500, result: "failed" }),
          row({ ...at("2026-12-21"), direction: "receive", bytes: 70 }),
        ],
      }),
    );
    const w = mount(StatsView, { global });
    await flushPromises();
    const table = (id: string) =>
      w.get(`[data-testid="${id}"] [data-testid="chart-table"]`).findAll("tbody tr").map((tr) => tr.findAll("th, td").map((c) => c.text()));
    expect(w.get('[data-testid="stats-per-day"] caption').text()).toBe("desktop.stats.perDay");
    expect(table("stats-per-day")).toEqual([
      ["Dec 19", "1.0 KB", "0 B"],
      ["Dec 20", "2.0 KB", "500 B"],
      ["Dec 21", "0 B", "70 B"],
    ]);
    expect(table("stats-by-result")).toEqual([
      ["desktop.stats.result.completed", "3"],
      ["desktop.stats.result.failed", "1"],
    ]);
  });

  it("shows no chart while nothing is recorded", async () => {
    core.Stats.mockResolvedValue(stats({ rows: [], totals: { sessions: 0, completed: 0, failed: 0, bytes_sent: 0, bytes_received: 0 } }));
    const w = mount(StatsView, { global });
    await flushPromises();
    expect(w.find('[data-testid="stats-empty"]').exists()).toBe(true);
    expect(w.find('[data-testid="stats-charts"]').exists()).toBe(false);
  });
});
