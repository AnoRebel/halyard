import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { defineComponent, h, markRaw } from "vue";
import StartLayout from "../app/components/StartLayout.vue";
import Workspace from "../app/components/Workspace.vue";
import { workspaceKey } from "../app/composables/useWorkspace";

class FakeResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
const body = (id: string) => markRaw(defineComponent({ render: () => h("p", { "data-body": id }, id) }));
const icon = markRaw(defineComponent({ render: () => h("i") }));
const panels = ["send", "receive", "transfers"].map((id) => ({ id, title: id, icon, component: body(id), w: 6, h: 4, minW: 3, minH: 2 }));
const status = [{ key: "running", label: "Running", value: "2" }];
const global = { config: { globalProperties: { $t: (k: string) => k } as never } };

function workspace(layouts: ("hoist" | "log" | "station")[], show?: { id: string }, realTransition = false, onLayout?: (l: string) => void) {
  return mount(Workspace, {
    props: { app: "t", panels, layouts, show, onLayout },
    slots: { layout: (p: { layout: string }) => h("div", { "data-testid": "slot" }, p.layout) },
    attachTo: document.body,
    global: realTransition ? { ...global, stubs: { transition: false } } : global,
  });
}

beforeEach(() => {
  localStorage.clear();
  vi.stubGlobal("ResizeObserver", FakeResizeObserver);
});
afterEach(() => {
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});

describe("start layouts", () => {
  it("draws the saved layout instead of the panels, and says which", async () => {
    localStorage.setItem(workspaceKey("t"), JSON.stringify({ v: 1, layout: "log" }));
    const w = workspace(["hoist", "log"]);
    await flushPromises();
    expect(w.get('[data-testid="start-layout"]').attributes("data-layout")).toBe("log");
    expect(w.get('[data-testid="slot"]').text()).toBe("log");
    expect(w.find("[data-panel]").exists()).toBe(false);
    expect(w.emitted("layout")?.at(-1)).toEqual(["log"]);
  });

  it("shows Panels for a saved layout this app doesn't offer", async () => {
    localStorage.setItem(workspaceKey("t"), JSON.stringify({ v: 1, layout: "station" }));
    const w = workspace(["hoist", "log"]);
    await flushPromises();
    expect(w.find('[data-testid="start-layout"]').exists()).toBe(false);
    expect(w.emitted("layout")?.at(-1)).toEqual(["panels"]);
  });

  it("switches from Arrange → Start page, keeps the choice, and announces it", async () => {
    const w = workspace(["hoist", "log"]);
    await flushPromises();
    await w.get('[data-testid="arrange"] button').trigger("click");
    await flushPromises();
    const item = (label: string) => [...document.querySelectorAll<HTMLElement>("[role=menuitem],[role=menuitemradio]")].find((e) => e.textContent?.includes(label));
    item("workspace.start")!.click();
    await flushPromises();
    expect(item("workspace.layouts.hoist")).toBeTruthy();
    item("workspace.layouts.hoist")!.click();
    await flushPromises();
    expect(JSON.parse(localStorage.getItem(workspaceKey("t"))!).layout).toBe("hoist");
    expect(w.get('[data-testid="workspace-live"]').text()).toContain("workspace.layoutChanged");
  });
});

describe("tours on a start page", () => {
  it("a start page other than Panels doesn't start the panels' tour", async () => {
    localStorage.setItem(workspaceKey("t"), JSON.stringify({ v: 1, layout: "hoist" }));
    const w = workspace(["hoist", "log"]);
    await flushPromises();
    expect(w.emitted("ready")).toBeUndefined();
    expect(w.emitted("layout")?.at(-1)).toEqual(["hoist"]);
  });
});

describe("quick actions on a start page", () => {
  it("opens a panel the layout doesn't show (Receive on Station) full size", async () => {
    localStorage.setItem(workspaceKey("t"), JSON.stringify({ v: 1, layout: "station" }));
    const w = workspace(["hoist", "log", "station"], { id: "receive" });
    await flushPromises();
    expect(w.get('[data-testid="workspace-full"] [data-panel="receive"]').text()).toContain("receive");
  });

  it("names the new layout only once it is drawn (after its switch animation)", async () => {
    const drawn: [string, boolean][] = [];
    const w = workspace(["hoist", "log"], undefined, true, (l) => drawn.push([l, !!document.querySelector(`[data-layout="${l}"]`)]));
    await flushPromises();
    await w.get('[data-testid="arrange"] button').trigger("click");
    await flushPromises();
    const item = (label: string) => [...document.querySelectorAll<HTMLElement>("[role=menuitem],[role=menuitemradio]")].find((e) => e.textContent?.includes(label));
    item("workspace.start")!.click();
    await flushPromises();
    item("workspace.layouts.log")!.click();
    await flushPromises();
    await new Promise((r) => setTimeout(r, 400)); // the switch animation
    await flushPromises();
    expect(drawn.filter(([l]) => l === "log")).toEqual([["log", true]]); // once, with the layout on the page
  });
});

describe("Hoist and Signal log", () => {
  it("Hoist: Send first and large, Receive and the status beside it, Transfers below", () => {
    const w = mount(StartLayout, { props: { layout: "hoist", panels, status }, global });
    expect(w.findAll("[data-panel]").map((p) => p.attributes("data-panel"))).toEqual(["send", "receive", "transfers"]);
    expect(w.get('[data-panel="send"]').classes()).toContain("lg:col-span-8");
    expect(w.get('[data-testid="status-running"]').text()).toContain("2");
    expect(w.find('[data-testid="panel-handle"]').exists()).toBe(false); // nothing to drag
  });

  it("Signal log: Send and Receive over a full-width ledger", () => {
    const w = mount(StartLayout, { props: { layout: "log", panels, status }, global });
    expect(w.get('[data-panel="send"]').classes().filter((c) => c.includes("h-["))).toEqual([]); // its Send button is never cut off
    expect(w.get('[data-panel="receive"]').classes()).toContain("lg:max-h-[32rem]");
    expect(w.get('[data-panel="transfers"]').classes()).toContain("min-h-[50dvh]");
    const order = [...w.element.querySelectorAll("[data-panel], [data-testid=status-strip]")].map((e) => e.getAttribute("data-panel") ?? "status");
    expect(order).toEqual(["send", "receive", "status", "transfers"]);
  });
});
