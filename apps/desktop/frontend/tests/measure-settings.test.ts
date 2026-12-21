import { beforeEach, describe, expect, it, vi } from "vitest";

beforeEach(() => {
  localStorage.clear();
  vi.resetModules(); // the settings are read once, when the module loads
});
const load = async () => (await import("../app/composables/useMeasureSettings")).useMeasureSettings();

describe("measure settings", () => {
  it("defaults: latency on, speed test off", async () => {
    const m = await load();
    expect([m.latency.value, m.speed.value]).toEqual([true, false]);
  });
  it("reads saved choices; damaged or odd values fall back to the defaults", async () => {
    localStorage.setItem("halyard.measure", '{"latency":false,"speed":true}');
    let m = await load();
    expect([m.latency.value, m.speed.value]).toEqual([false, true]);
    for (const raw of ["{", "[]", '{"latency":"no","speed":true}']) {
      localStorage.setItem("halyard.measure", raw);
      vi.resetModules();
      m = await load();
      expect([m.latency.value, m.speed.value], raw).toEqual([true, false]);
    }
  });
});
