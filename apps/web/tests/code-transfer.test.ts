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
});
