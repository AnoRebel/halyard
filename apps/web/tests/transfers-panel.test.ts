// @vitest-environment happy-dom
import { mount } from "@vue/test-utils";
import { afterEach, describe, expect, it, vi } from "vitest";
import { nextTick, reactive, ref } from "vue";
import TransfersPanel from "../app/components/TransfersPanel.vue";

const tab = vi.hoisted(() => ({ list: null as unknown }));
vi.mock("~/composables/useCodeTransfer", () => {
  tab.list = ref([]);
  return { tabTransfers: tab.list, formatBytes: (n: number) => `${n} B` };
});
const list = () => tab.list as { value: unknown[] };
const transfer = (id: number, stage: string, bytesPerSecond?: number) =>
  reactive({ id, direction: "send", started: new Date(), stage, progress: { bytes: 10, total: 100 }, rate: { bytesPerSecond }, error: "" });

afterEach(() => vi.useRealTimers());

describe("web Transfers panel", () => {
  it("draws a moving transfer's speed over the last seconds, and none once it's done", async () => {
    vi.useFakeTimers();
    const moving = transfer(1, "transferring", 1_000_000);
    list().value = [moving, transfer(2, "done")];
    const $t = (k: string) => k;
    const w = mount(TransfersPanel, { global: { config: { globalProperties: { $t } } } });
    const line = (i: number) => w.findAll('[data-testid="tab-transfer"]')[i]!.find('[data-testid="speed-line"]');
    await vi.advanceTimersByTimeAsync(1000);
    expect(line(0).exists()).toBe(false); // one sample isn't a line
    await vi.advanceTimersByTimeAsync(1000);
    expect(line(0).exists()).toBe(true);
    expect(line(0).attributes("aria-hidden")).toBe("true");
    expect(line(1).exists()).toBe(false);
    moving.stage = "done";
    await nextTick();
    expect(line(0).exists()).toBe(false);
  });

  it("says how much is done of the total", () => {
    list().value = [transfer(1, "transferring"), transfer(2, "done")];
    const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
    const w = mount(TransfersPanel, { global: { config: { globalProperties: { $t } } } });
    const text = (i: number) => w.findAll('[data-testid="tab-transfer"]')[i]!.get('[data-testid="progress"]').text();
    expect(text(0)).toBe('rate.progress {"done":"10 B","total":"100 B","pct":"10"}');
    expect(text(1)).toContain('"pct":"100"');
  });
});
