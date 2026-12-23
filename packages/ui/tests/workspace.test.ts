import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h, markRaw } from "vue";
import Workspace from "../app/components/Workspace.vue";
import { workspaceKey } from "../app/composables/useWorkspace";

// The canvas measures itself through ResizeObserver: these tests set its width.
let resize: (() => void) | null = null;
class FakeResizeObserver {
  constructor(private cb: ResizeObserverCallback) {}
  observe() {
    resize = () => this.cb([{ contentRect: { width: 1200 } } as ResizeObserverEntry], this as never);
  }
  unobserve() {}
  disconnect() {}
}

const body = markRaw(defineComponent({ render: () => h("p", "content") }));
const icon = markRaw(defineComponent({ render: () => h("i") }));
const panels = ["send", "receive"].map((id) => ({ id, title: id, icon, component: body, w: 6, h: 4, minW: 3, minH: 2 }));
const frames = () => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(r))));

async function mountIt() {
  const w = mount(Workspace, { props: { app: "t", panels }, attachTo: document.body, global: { config: { globalProperties: { $t: (k: string) => k } as never } } });
  await flushPromises();
  resize!();
  await flushPromises();
  const handle = (id: string) => w.get(`[data-panel="${id}"] [data-testid="panel-handle"]`);
  return { w, handle };
}

beforeEach(() => {
  localStorage.clear();
  vi.stubGlobal("ResizeObserver", FakeResizeObserver);
});
afterEach(() => {
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});

describe("workspace", () => {
  it("says it is ready once, however often it is measured first", async () => {
    const { w } = await mountIt();
    resize!();
    resize!();
    await frames();
    expect(w.emitted("ready")).toHaveLength(1);
  });

  it("starts the panels' tour when someone who began on another start page switches to Panels", async () => {
    localStorage.setItem(workspaceKey("t"), JSON.stringify({ v: 1, layout: "hoist" }));
    resize = null;
    const w = mount(Workspace, {
      props: { app: "t", panels, layouts: ["hoist"] },
      slots: { layout: () => h("div", "hoist") },
      attachTo: document.body,
      global: { config: { globalProperties: { $t: (k: string) => k } as never } },
    });
    await frames();
    expect(w.emitted("ready")).toBeUndefined();
    await w.get('[data-testid="arrange"]').trigger("click");
    await flushPromises();
    [...document.querySelectorAll<HTMLElement>("[role=menuitemradio]")].find((e) => e.textContent?.includes("workspace.layouts.panels"))!.click();
    await new Promise((r) => setTimeout(r, 400)); // the switch animation
    await flushPromises();
    resize!();
    await frames();
    expect(w.emitted("ready")).toHaveLength(1);
  });

  it("puts panels in the page in the order they are on screen", async () => {
    localStorage.setItem(workspaceKey("t"), JSON.stringify({ v: 1, mode: "grid", openTo: "workspace", free: [], grid: [{ id: "send", x: 6, y: 0, w: 6, h: 4 }, { id: "receive", x: 0, y: 0, w: 6, h: 4 }] }));
    const { w } = await mountIt();
    expect(w.findAll("[data-panel]").map((p) => p.attributes("data-panel"))).toEqual(["receive", "send"]);
  });

  it("keeps a picked-up panel when another panel's handle is pressed", async () => {
    const { handle } = await mountIt();
    await handle("send").trigger("keydown", { key: " " });
    await handle("receive").trigger("keydown", { key: " " });
    expect(handle("send").attributes("aria-pressed")).toBe("true");
    expect(handle("receive").attributes("aria-pressed")).toBe("false");
  });

  it("moves focus to Back when a panel opens full size, and back to its menu after", async () => {
    const { w } = await mountIt();
    const item = w.findAll('[data-panel="send"] [role="menu"] [role="menuitem"]').find((i) => i.text() === "workspace.full")!;
    await item.trigger("click");
    await flushPromises();
    expect(document.activeElement).toBe(w.get('[data-testid="back-to-workspace"]').element);
    await w.get('[data-testid="back-to-workspace"]').trigger("click");
    await flushPromises();
    expect(document.activeElement).toBe(w.get('[data-panel="send"] [data-testid="panel-menu"] button').element);
  });
});
