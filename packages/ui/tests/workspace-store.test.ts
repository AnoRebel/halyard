import { beforeEach, describe, expect, it } from "vitest";
import { nextTick } from "vue";
import { useWorkspaceChoices, workspaceKey } from "../app/composables/useWorkspace";

const key = workspaceKey("test");
beforeEach(() => localStorage.clear());

describe("workspace choices (Settings)", () => {
  it("reads the saved mode and first page, and changes them without touching the layout", async () => {
    localStorage.setItem(key, JSON.stringify({ v: 1, mode: "free", openTo: "send", grid: [{ id: "send", x: 0, y: 0, w: 4, h: 3 }] }));
    const c = useWorkspaceChoices("test");
    expect([c.mode.value, c.openTo.value]).toEqual(["free", "send"]);
    c.mode.value = "grid";
    await nextTick();
    const s = JSON.parse(localStorage.getItem(key)!);
    expect(s.mode).toBe("grid");
    expect(s.grid).toEqual([{ id: "send", x: 0, y: 0, w: 4, h: 3 }]);
  });
  it("saves the start layout without touching the panels", async () => {
    localStorage.setItem(key, JSON.stringify({ v: 1, grid: [{ id: "send", x: 0, y: 0, w: 4, h: 3 }] }));
    const c = useWorkspaceChoices("test");
    expect(c.layout.value).toBe("panels");
    c.layout.value = "log";
    await nextTick();
    const s = JSON.parse(localStorage.getItem(key)!);
    expect(s.layout).toBe("log");
    expect(s.grid).toEqual([{ id: "send", x: 0, y: 0, w: 4, h: 3 }]);
    expect(useWorkspaceChoices("test").layout.value).toBe("log"); // after a restart
  });
  it("treats a damaged value as the defaults and repairs it", async () => {
    localStorage.setItem(key, "[broken");
    const c = useWorkspaceChoices("test");
    expect([c.mode.value, c.openTo.value]).toEqual(["grid", "workspace"]);
    await nextTick();
    expect(localStorage.getItem(key)).toBe("{}"); // replaced, so it doesn't come back
    c.openTo.value = "receive";
    await nextTick();
    expect(JSON.parse(localStorage.getItem(key)!)).toEqual({ v: 1, openTo: "receive" });
  });
  it("reads odd field values as the defaults without dropping the layout", async () => {
    localStorage.setItem(key, JSON.stringify({ v: 1, mode: 7, openTo: { x: 1 }, grid: [] }));
    const d = useWorkspaceChoices("test");
    expect([d.mode.value, d.openTo.value]).toEqual(["grid", "workspace"]);
    d.openTo.value = "receive";
    await nextTick();
    expect(JSON.parse(localStorage.getItem(key)!)).toEqual({ v: 1, mode: 7, openTo: "receive", grid: [] });
  });
});
