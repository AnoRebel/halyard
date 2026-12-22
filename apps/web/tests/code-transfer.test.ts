// @vitest-environment happy-dom
import { mount } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";
import { defineComponent, h, nextTick } from "vue";
import { tabTransfers, useCodeTransfer } from "../app/composables/useCodeTransfer";

vi.mock("~/lib/transfer", () => ({ CodeTransfer: { open: () => new Promise(() => {}) } }));

describe("code transfer", () => {
  it("marks its Transfers entry as ended when its panel closes mid-transfer", async () => {
    let t!: ReturnType<typeof useCodeTransfer>;
    const w = mount(defineComponent({ setup: () => ((t = useCodeTransfer("send")), () => h("div")) }));
    void t.pair("show");
    await nextTick();
    expect(tabTransfers.value[0]!.stage).toBe("connecting");
    w.unmount();
    expect(tabTransfers.value[0]!.stage).toBe("error");
    expect(tabTransfers.value[0]!.error).toBe("home.left");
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
});
