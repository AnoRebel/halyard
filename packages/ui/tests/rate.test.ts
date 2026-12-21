import { mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import TransferRate from "../app/components/TransferRate.vue";
import { formatClock, RateMeter } from "../app/utils/rate";

describe("rate meter", () => {
  it("warms up, then reports rolling and average speed and the time left", () => {
    const m = new RateMeter();
    m.add(0, 0);
    m.add(1000, 10_000);
    expect(m.read(1000, 100_000)).toEqual({});
    for (let s = 2; s <= 4; s++) m.add(s * 1000, s * 10_000);
    expect(m.read(4000, 100_000)).toEqual({ bytesPerSecond: 10_000, averageBytesPerSecond: 10_000, etaSeconds: 6 });
  });

  it("starts over after a reset (a pause)", () => {
    const m = new RateMeter();
    for (let s = 0; s <= 3; s++) m.add(s * 1000, s * 1000);
    m.reset();
    m.add(10_000, 3000);
    expect(m.read(11_000, 10_000)).toEqual({});
    m.add(12_000, 7000);
    expect(m.average(12_000)).toBe(2000);
  });

  it("formats the time left", () => {
    expect(formatClock(42)).toBe("0:42");
    expect(formatClock(3725)).toBe("1:02:05");
  });
});

// $t returns the key and its parameters, so assertions don't depend on English.
const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
const show = (props: Record<string, unknown>) => mount(TransferRate, { props: props as never, global: { config: { globalProperties: { $t } } } });

describe("transfer rate", () => {
  it("shows speed and time left while running", () => {
    expect(show({ state: "running", rate: { bytesPerSecond: 2_500_000, etaSeconds: 42 } }).text()).toBe('rate.running {"speed":"2.5 MB","eta":"0:42"}');
  });

  it("shows nothing before the speed is known", () => {
    expect(show({ state: "running", rate: {} }).find('[data-testid="rate"]').exists()).toBe(false);
  });

  it("shows nothing while paused or waiting, even with a stale speed", () => {
    for (const state of ["paused", "waiting"]) expect(show({ state, rate: { bytesPerSecond: 1000, etaSeconds: 5 } }).text()).toBe("");
  });

  it("shows the average once done", () => {
    expect(show({ state: "completed", rate: { averageBytesPerSecond: 1_000_000 } }).text()).toBe('rate.average {"speed":"1.0 MB"}');
  });
});
