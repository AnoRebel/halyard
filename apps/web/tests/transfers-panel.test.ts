// @vitest-environment happy-dom
import { mount } from "@vue/test-utils";
import { afterEach, describe, expect, it, vi } from "vitest";
import { nextTick, reactive, ref } from "vue";
import TransfersPanel from "../app/components/TransfersPanel.vue";

const tab = vi.hoisted(() => ({ list: null as unknown }));
vi.mock("~/composables/useCodeTransfer", () => {
  tab.list = ref([]);
  const list = tab.list as { value: { id: number; stage: string }[] };
  return {
    tabTransfers: list,
    formatBytes: (n: number) => `${n} B`,
    ended: (t: { stage: string }) => ["done", "partial", "declined", "error"].includes(t.stage),
    forget: (ids: number[]) => (list.value = list.value.filter((t) => !ids.includes(t.id))),
  };
});
const list = () => tab.list as { value: unknown[] };
const transfer = (id: number, stage: string, bytesPerSecond?: number) =>
  reactive({ id, direction: "send", names: [`report-${id}.pdf`], started: new Date(), stage, progress: { bytes: 10, total: 100 }, rate: { bytesPerSecond }, error: "", recipients: [] as unknown[] });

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

  it("shows WebRTC end to end, and each recipient of a send to several", () => {
    const several = transfer(3, "transferring");
    several.recipients = [
      { id: "aaaaaaaaaaaa", state: "transferring", progress: { bytes: 25, total: 100 } },
      { id: "bbbbbbbbbbbb", state: "done", progress: { bytes: 100, total: 100 } },
    ];
    list().value = [several, transfer(1, "transferring")];
    const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
    const w = mount(TransfersPanel, { global: { config: { globalProperties: { $t } } } });
    const rows = (i: number) => w.findAll('[data-testid="tab-transfer"]')[i]!.findAll('[data-testid="recipient-row"]');
    expect(rows(0)).toHaveLength(2);
    expect(rows(0).map((r) => r.get('[data-testid="path"]').text())).toEqual(["webrtc", "webrtc"]);
    expect(rows(0).map((r) => r.get('[data-testid="mode"]').text())).toEqual(["encryption.e2e", "encryption.e2e"]);
    expect(rows(0)[0]!.text()).toContain("aaaaaaaaa");
    expect(rows(0)[1]!.get('[data-testid="progress"]').text()).toContain('"pct":"100"');
    expect(rows(1)).toHaveLength(1);
  });

  it("a failed recipient says why; a failed transfer still shows how it travelled", () => {
    const several = transfer(4, "transferring");
    several.recipients = [
      { id: "aaaaaaaaaaaa", state: "failed", error: "the connection closed", progress: { bytes: 0, total: 100 } },
      { id: "bbbbbbbbbbbb", state: "transferring", progress: { bytes: 50, total: 100 } },
    ];
    const failed = Object.assign(transfer(5, "error"), { error: "timed out" });
    list().value = [several, failed];
    const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
    const w = mount(TransfersPanel, { global: { config: { globalProperties: { $t } } } });
    const rows = (i: number) => w.findAll('[data-testid="tab-transfer"]')[i]!.findAll('[data-testid="recipient-row"]');
    expect(rows(0)[0]!.get('[data-testid="recipient-state"]').text()).toBe('home.failed {"error":"problem.lost"}');
    expect(rows(0)[1]!.find('[data-testid="recipient-state"]').exists()).toBe(false);
    expect(rows(1)).toHaveLength(1);
    expect(rows(1)[0]!.get('[data-testid="path"]').text()).toBe("webrtc");
  });

  it("a long list can be searched, and cleared of what is over", async () => {
    list().value = [...Array.from({ length: 6 }, (_, i) => transfer(i + 1, "done")), transfer(7, "transferring")];
    const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
    const w = mount(TransfersPanel, { global: { config: { globalProperties: { $t } } } });
    const rows = () => w.findAll('[data-testid="tab-transfer"]').map((r) => r.text().match(/report-\d/)![0]);
    expect(rows()).toHaveLength(7);
    await w.get('[data-testid="list-search"] input, input[data-testid="list-search"]').setValue("report-3");
    expect(rows()).toEqual(["report-3"]);
    await w.get('[data-testid="forget"]').trigger("click");
    await w.get('[data-testid="list-reset"]').trigger("click");
    expect(rows()).toHaveLength(6);
    await w.get('[data-testid="list-clear"]').trigger("click");
    expect(rows()).toEqual(["report-7"]);
    expect(w.find('[data-testid="transfer-tools"]').exists()).toBe(false); // a short list needs none
    expect(w.find('[data-testid="forget"]').exists()).toBe(false); // it still runs
  });
});
