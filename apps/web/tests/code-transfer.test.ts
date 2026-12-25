// @vitest-environment happy-dom
import { mount } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";
import { defineComponent, h, nextTick } from "vue";
import { tabTransfers, useCodeTransfer } from "../app/composables/useCodeTransfer";
import { useSending } from "../app/composables/useSending";

vi.mock("~/lib/transfer", () => ({ CodeTransfer: { open: () => new Promise(() => {}) } }));

describe("code transfer", () => {
  it("goes on when its panel is rebuilt, as on a change of width or start page", async () => {
    let t!: ReturnType<typeof useSending>;
    const Panel = defineComponent({ setup: () => ((t = useSending()), () => h("div")) });
    const w = mount(Panel);
    t.files.value = [new File(["x"], "a.txt")];
    void t.start("show");
    await nextTick();
    w.unmount();
    expect(tabTransfers.value[0]!.stage).toBe("connecting");
    mount(Panel);
    expect([t.busy.value, t.files.value[0]!.name, t.t.stage.value]).toEqual([true, "a.txt", "connecting"]);
  });

  it("shows nothing of the last transfer once the next starts", () => {
    let t!: ReturnType<typeof useCodeTransfer>;
    mount(defineComponent({ setup: () => ((t = useCodeTransfer("send")), () => h("div")) }));
    t.code.value = "17-4821-7703";
    t.onProgress("done");
    t.reset();
    expect(t.stage.value).toBe("idle");
    expect(t.link.value).toBe("");
  });

  it("leaves the last transfer's entry as it ended", async () => {
    let t!: ReturnType<typeof useCodeTransfer>;
    mount(defineComponent({ setup: () => ((t = useCodeTransfer("send")), () => h("div")) }));
    void t.pair("show", "", ["first.txt"]);
    t.onProgress("transferring", { bytes: 5, total: 5 });
    t.onProgress("done");
    void t.pair("show", "", ["second.txt"]);
    await nextTick();
    const [now, before] = tabTransfers.value;
    expect([now!.names, now!.stage]).toEqual([["second.txt"], "connecting"]);
    expect([before!.names, before!.stage, before!.progress?.bytes]).toEqual([["first.txt"], "done", 5]);
  });
});
