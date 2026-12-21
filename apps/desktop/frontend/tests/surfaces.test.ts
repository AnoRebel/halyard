import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h } from "vue";
import SurfaceLinks from "../app/components/SurfaceLinks.vue";
import { NuxtLink } from "#components";
import { availableSurfaces, registerSurface } from "../app/utils/surfaces";

const core = vi.hoisted(() => ({ Capabilities: vi.fn() }));
vi.mock("#bindings/core", () => ({ Service: core }));

const Icon = defineComponent({ render: () => h("svg") });
registerSurface({ id: "test", capability: "test-cap", title: "test.title", icon: Icon, to: "/test" });

beforeEach(() => vi.clearAllMocks());

describe("capability-keyed surfaces", () => {
  it("links a registered surface when the core has its capability", async () => {
    core.Capabilities.mockResolvedValue(["send", "test-cap"]);
    const w = mount(SurfaceLinks);
    await flushPromises();
    expect(w.get('[data-testid="surface-test"]').text()).toContain("test.title");
    expect(w.findComponent(NuxtLink).props("href")).toBe("/test"); // in-app navigation, not a page load
  });

  it("hides it when the capability is absent, or the core can't be asked", async () => {
    core.Capabilities.mockResolvedValue(["send"]);
    const w = mount(SurfaceLinks);
    await flushPromises();
    expect(w.find('[data-testid="surface-test"]').exists()).toBe(false);
    expect(w.find("nav").exists()).toBe(false);

    core.Capabilities.mockRejectedValue(new Error("core not running"));
    const w2 = mount(SurfaceLinks);
    await flushPromises();
    expect(w2.find("nav").exists()).toBe(false);
  });

  it("replaces a surface registered twice under one id", () => {
    registerSurface({ id: "test", capability: "test-cap", title: "test.renamed", icon: Icon, to: "/test" });
    expect(availableSurfaces(["test-cap"]).map((s) => s.title)).toEqual(["test.renamed"]);
  });
});
