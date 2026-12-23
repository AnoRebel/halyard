// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";
import { reactive, ref } from "vue";
import { nuxtApp } from "./stubs/imports";
import UpdatePrompt from "../app/components/UpdatePrompt.vue";

vi.mock("~/composables/useBuildVersion", () => ({
  useBuildVersion: () => ref("0.1.0"),
  loadBuildVersion: () => Promise.resolve("0.1.0"),
  fetchBuildVersion: () => Promise.reject(new Error("offline")),
}));

afterEach(() => {
  vi.unstubAllGlobals();
  delete nuxtApp.$pwa;
});

describe("update prompt", () => {
  it("still opens, naming the version as unknown, when the new build's files can't be read", async () => {
    nuxtApp.$pwa = reactive({ needRefresh: true, updateServiceWorker: vi.fn() });
    vi.stubGlobal("fetch", () => Promise.reject(new Error("offline")));
    const w = mount(UpdatePrompt, { global: { stubs: { ChangelogModal: true } } });
    await flushPromises();
    const modal = w.findComponent({ name: "ChangelogModal" });
    expect(modal.props("open")).toBe(true);
    expect(modal.props("current")).toBe("0.1.0");
    expect(modal.props("next")).toBe("update.unknown");
    expect(modal.props("changelog")).toEqual({ versions: [] });
    modal.vm.$emit("apply");
    expect((nuxtApp.$pwa as { updateServiceWorker: ReturnType<typeof vi.fn> }).updateServiceWorker).toHaveBeenCalledWith(true);
  });
});
