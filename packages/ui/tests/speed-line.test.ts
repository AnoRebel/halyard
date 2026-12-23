// @vitest-environment happy-dom
import { flushPromises, mount } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";
import SpeedLine from "../app/components/SpeedLine.vue";
import { TRAIL, sampleTrails } from "../app/composables/useSpeedTrails";

describe("speed trails", () => {
  it("adds one sample per running transfer, keeps a minute, drops the rest", () => {
    let t: Record<string, number[]> = {};
    for (let i = 1; i <= TRAIL + 5; i++) t = sampleTrails(t, [{ id: "a", bytesPerSecond: i }, { id: 7 }]);
    expect(t.a).toHaveLength(TRAIL);
    expect(t.a?.[0]).toBe(6);
    expect(t.a?.at(-1)).toBe(TRAIL + 5);
    expect(t[7]?.every((n) => n === 0)).toBe(true); // no speed yet counts as 0
    t = sampleTrails(t, [{ id: 7, bytesPerSecond: 3 }]);
    expect(Object.keys(t)).toEqual(["7"]); // a finished one loses its trail
  });
});

describe("speed line", () => {
  it("draws only with two samples or more, hidden from screen readers", async () => {
    expect(mount(SpeedLine, { props: { samples: [5] } }).find('[data-testid="speed-line"]').exists()).toBe(false);
    const w = mount(SpeedLine, { props: { samples: [5, 9, 7] } });
    expect(w.get('[data-testid="speed-line"]').attributes("aria-hidden")).toBe("true");
    await flushPromises(); // the chart code loads on first use
    await vi.waitFor(() => expect(w.findAll('[data-testid="chart-table"] tbody tr')).toHaveLength(3), { timeout: 10_000 }); // a cold load can be slow in CI
  });
});
