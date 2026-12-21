import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, describe, expect, it, vi } from "vitest";
import ChartFrame from "../app/components/ChartFrame.vue";
import { buildChart, chartTable, type ChartSpec } from "../app/utils/charts";

const perDay: ChartSpec = {
  kind: "bar",
  series: [
    { name: "Sent", points: [{ x: "2026-12-20", y: 3_000_000 }, { x: "2026-12-21", y: 0 }] },
    { name: "Received", tone: "success", points: [{ x: "2026-12-21", y: 250 }] },
  ],
  x: { label: "Day" },
  y: { label: "Bytes", format: (n) => `${n} B` },
};
// The charts code loads lazily: the first chart waits for it.
const rendered = (w: { find: (s: string) => { exists: () => boolean } }) => vi.waitFor(() => expect(w.find("svg").exists()).toBe(true), { timeout: 10_000 });
const settle = async () => {
  await new Promise((r) => setTimeout(r, 100));
  await flushPromises();
};
afterEach(() => (document.body.innerHTML = ""));

describe("chart frame", () => {
  it("names the chart and gives the same values as a table", async () => {
    const w = mount(ChartFrame, { props: { spec: perDay, label: "Bytes per day" }, attachTo: document.body });
    await rendered(w);
    expect(w.find('[aria-label="Bytes per day"]').exists()).toBe(true);
    const t = w.get('[data-testid="chart-table"]');
    expect(t.classes()).toContain("sr-only");
    expect(t.get("caption").text()).toBe("Bytes per day");
    expect(t.findAll("thead th").map((th) => th.text())).toEqual(["Day", "Sent", "Received"]);
    expect(t.findAll("tbody tr").map((tr) => tr.findAll("th, td").map((c) => c.text()))).toEqual([
      ["2026-12-20", "3000000 B", ""],
      ["2026-12-21", "0 B", "250 B"],
    ]);
  });

  it("shows nothing without data", async () => {
    const empty = { ...perDay, series: [{ name: "Sent", points: [] }] };
    const w = mount(ChartFrame, { props: { spec: empty, label: "Bytes per day" } });
    await settle();
    expect(w.find('[data-testid="chart"]').exists()).toBe(false);
  });

  it("paints series with the look's variables, so a look or mode change needs no rebuild", async () => {
    const w = mount(ChartFrame, { props: { spec: perDay, label: "x" }, attachTo: document.body });
    await rendered(w);
    const html = w.html();
    expect(html).toContain("var(--ts-chart-1)"); // first series, no tone
    expect(html).toContain("var(--state-success-content)"); // toned series
  });

  it("orders numeric x in the table and builds lines too", async () => {
    const line: ChartSpec = { kind: "line", bare: true, series: [{ name: "Speed", points: [{ x: 2, y: 5 }, { x: 1, y: 4 }] }], x: { label: "s" }, y: { label: "B/s" } };
    expect(chartTable(line).rows.map((r) => r[0])).toEqual(["1", "2"]);
    await expect(buildChart(line)).resolves.toBeTruthy();
  });
});
