import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Select } from "@crystal-neuo/vue";
import { registerTour, startTour } from "@halyard/ui/app/utils/tour";
import GrantManager from "../app/components/GrantManager.vue";
import SyncManager from "../app/components/SyncManager.vue";
import { desktopTours } from "../app/utils/tours";

const core = vi.hoisted(() => ({
  Capabilities: vi.fn(), SavedPeers: vi.fn(async () => []), Peers: vi.fn(), ChooseFolder: vi.fn(),
  Grants: vi.fn(), AddGrant: vi.fn(), EditGrant: vi.fn(), RevokeGrant: vi.fn(),
  Syncs: vi.fn(), AddSync: vi.fn(), EditSync: vi.fn(), RemoveSync: vi.fn(), RunSync: vi.fn(), SyncFolders: vi.fn(),
}));
vi.mock("#bindings/core", () => ({ Service: core }));

const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
const global = { config: { globalProperties: { $t } }, stubs: { Teleport: true } };
const laptop = { id: "LAPTOPID00", name: "laptop", paired: true, sources: [] };
const grant = (over = {}) => ({ id: "g1", peer: "LAPTOPID00", peer_name: "laptop", root: "/home/u/Shared", name: "Shared", write: false, created: "2026-12-21T10:00:00Z", state: "active", ...over });
const pair = (over = {}) => ({ id: "p1", peer: "LAPTOPID00", peer_name: "laptop", root: "/home/u/Notes", policy: "keep-both", enabled: true, created: "2026-12-21T10:00:00Z", chunking: {}, ...over });

beforeEach(() => {
  vi.clearAllMocks();
  core.Capabilities.mockResolvedValue(["send", "grants", "sync", "sync-folders"]);
  core.Peers.mockResolvedValue([laptop, { id: "STRANGER", paired: false, sources: ["lan"] }]);
  core.ChooseFolder.mockResolvedValue("/home/u/Pictures");
  core.Grants.mockResolvedValue([grant(), grant({ id: "g2", state: "revoked" }), grant({ id: "c1", code: true })]);
  core.Syncs.mockResolvedValue([pair(), pair({ id: "p2", root: "/home/u/Away", last: { at: "2026-12-21T10:05:00Z", paused: true, bytes: 0 } })]);
});
afterEach(() => {
  document.querySelector(".driver-popover")?.remove();
  document.body.innerHTML = "";
  localStorage.clear();
});

describe("grant manager", () => {
  it("lists grants with their state, hiding share-code grants", async () => {
    const w = mount(GrantManager, { global });
    await flushPromises();
    expect(w.find('[data-testid="grant-g1"]').text()).toContain("Shared");
    expect(w.get('[data-testid="grant-state-g1"]').text()).toBe("desktop.grants.state.active");
    expect(w.get('[data-testid="grant-state-g2"]').text()).toBe("desktop.grants.state.revoked");
    expect(w.find('[data-testid="grant-revoke-g2"]').exists()).toBe(false); // nothing to stop
    expect(w.find('[data-testid="grant-c1"]').exists()).toBe(false);
    expect(w.emitted("ready")).toHaveLength(1);
  });

  it("shares a folder with a paired device for a day, read-write", async () => {
    core.AddGrant.mockResolvedValue(grant());
    const w = mount(GrantManager, { global, attachTo: document.body }); // a form submits only in the document
    await flushPromises();
    await w.get('[data-testid="grant-folder"]').trigger("click");
    await w.get('[data-testid="grant-write"]').setValue(true);
    const lasts = w.findAllComponents(Select).find((c) => c.props("label") === "desktop.grants.lasts")!;
    lasts.vm.$emit("update:modelValue", "day");
    (w.get('[data-testid="grant-add"]').element as HTMLButtonElement).click(); // a real press: submits the form
    await flushPromises();
    const req = core.AddGrant.mock.calls[0]![0];
    expect(req).toMatchObject({ peer: "LAPTOPID00", root: "/home/u/Pictures", write: true });
    expect(new Date(req.expires).getTime() - Date.now()).toBeGreaterThan(86_000e3);
    w.unmount();
  });

  it("changes write and stops sharing after confirming", async () => {
    const w = mount(GrantManager, { global });
    await flushPromises();
    await w.get('[data-testid="grant-write-g1"]').setValue(true);
    await flushPromises(); // one action at a time
    expect(core.EditGrant).toHaveBeenCalledWith("g1", true, null);
    await w.get('[data-testid="grant-revoke-g1"]').trigger("click");
    expect(core.RevokeGrant).not.toHaveBeenCalled();
    w.getComponent({ name: "Dialog" }).vm.$emit("confirm");
    await flushPromises();
    expect(core.RevokeGrant).toHaveBeenCalledWith("g1");
  });

  it("says it's looking for devices until they're found, not that there are none", async () => {
    let found: (v: unknown) => void = () => {};
    core.Peers.mockReturnValue(new Promise((r) => (found = r)));
    const w = mount(GrantManager, { global });
    await flushPromises();
    expect(w.find('[data-testid="grants-looking"]').exists()).toBe(true);
    expect(w.find('[data-testid="grants-no-peers"]').exists()).toBe(false);
    found([laptop]);
    await flushPromises();
    expect(w.find('[data-testid="grants-looking"]').exists()).toBe(false);
    expect(w.find('[data-testid="grant-add"]').exists()).toBe(true);
  });

  it("shows empty and no-device states", async () => {
    core.Grants.mockResolvedValue([]);
    core.Peers.mockResolvedValue([]);
    const w = mount(GrantManager, { global });
    await flushPromises();
    expect(w.find('[data-testid="grants-empty"]').exists()).toBe(true);
    expect(w.find('[data-testid="grants-no-peers"]').exists()).toBe(true);
  });
});

describe("sync manager", () => {
  it("lists pairs with their last run", async () => {
    const w = mount(SyncManager, { global });
    await flushPromises();
    expect(w.get('[data-testid="sync-last-p1"]').text()).toBe("desktop.sync.never");
    expect(w.get('[data-testid="sync-last-p2"]').text()).toContain("desktop.sync.waiting");
  });

  it("adds a pair and says how to join it on the other device", async () => {
    core.AddSync.mockResolvedValue(pair({ id: "newpair" }));
    const w = mount(SyncManager, { global, attachTo: document.body }); // a form submits only in the document
    await flushPromises();
    await w.get('[data-testid="sync-folder"]').trigger("click");
    w.findAllComponents(Select).find((c) => c.props("label") === "desktop.sync.policyLabel")!.vm.$emit("update:modelValue", "newest");
    await flushPromises();
    (w.get('[data-testid="sync-add"]').element as HTMLButtonElement).click();
    await flushPromises();
    expect(core.AddSync).toHaveBeenCalledWith({ id: "", peer: "LAPTOPID00", root: "/home/u/Pictures", policy: "newest" });
    expect(w.get('[data-testid="sync-added"]').text()).toContain("newpair");
    w.unmount();
  });

  it("explains a pair ID the engine wouldn't take, and joins with a good one", async () => {
    core.AddSync.mockResolvedValue(pair({ id: "ab12-cd" }));
    const w = mount(SyncManager, { global, attachTo: document.body });
    await flushPromises();
    await w.get('[data-testid="sync-folder"]').trigger("click");
    const join = w.get<HTMLInputElement>('input[data-testid="sync-join"], [data-testid="sync-join"] input');
    const add = () => w.get('[data-testid="sync-add"]');
    for (const bad of ["AB12", "ab 12", "x".repeat(65)]) {
      await join.setValue(bad);
      await join.trigger("blur");
      await flushPromises();
      expect(join.attributes("aria-invalid"), bad).toBe("true");
      expect(document.getElementById(join.attributes("aria-describedby")!)!.textContent).toBe("desktop.sync.badJoin");
      expect(add().attributes("disabled"), bad).toBeDefined();
    }
    await join.setValue(" ab12-cd ");
    await flushPromises();
    expect(join.attributes("aria-invalid")).toBeUndefined();
    (add().element as HTMLButtonElement).click();
    await flushPromises();
    expect(core.AddSync).toHaveBeenCalledWith({ id: "ab12-cd", peer: "LAPTOPID00", root: "/home/u/Pictures", policy: "keep-both" });
    expect(w.find('[data-testid="sync-added"]').exists()).toBe(false); // joined, nothing to pass on
    w.unmount();
  });

  it("previews, then syncs, showing what changed", async () => {
    core.RunSync.mockResolvedValueOnce({ at: "2026-12-21T10:06:00Z", dry_run: true, pulled: ["a.txt"], bytes: 0 });
    core.RunSync.mockResolvedValueOnce({ at: "2026-12-21T10:07:00Z", pulled: ["a.txt"], resolved: ["b.txt: kept both"], conflicts: ["b.txt"], bytes: 2048 });
    const w = mount(SyncManager, { global });
    await flushPromises();
    await w.get('[data-testid="sync-preview-p1"]').trigger("click");
    await flushPromises();
    expect(core.RunSync).toHaveBeenLastCalledWith("p1", true);
    expect(w.get('[data-testid="sync-result-p1"]').text()).toContain("desktop.sync.result.would.pulled");
    await w.get('[data-testid="sync-run-p1"]').trigger("click");
    await flushPromises();
    const text = w.get('[data-testid="sync-result-p1"]').text();
    expect(text).toContain("desktop.sync.result.did.resolved");
    expect(text).toContain("b.txt: kept both");
    expect(text).toContain("desktop.sync.moved");
  });

  it("pauses a pair and removes one after confirming", async () => {
    const w = mount(SyncManager, { global });
    await flushPromises();
    await w.get('[data-testid="sync-on-p1"]').setValue(false);
    await flushPromises(); // one action at a time
    expect(core.EditSync).toHaveBeenCalledWith("p1", { enabled: false });
    await w.get('[data-testid="sync-remove-p2"]').trigger("click");
    w.getComponent({ name: "Dialog" }).vm.$emit("confirm");
    await flushPromises();
    expect(core.RemoveSync).toHaveBeenCalledWith("p2");
  });
});

describe("without the capability", () => {
  it("both managers show a note instead, and never start their tours", async () => {
    core.Capabilities.mockResolvedValue(["send"]);
    for (const tour of ["desktop-grants", "desktop-sync"]) registerTour(tour, desktopTours[tour]!);
    const g = mount(GrantManager, { attachTo: document.body, global });
    const s = mount(SyncManager, { attachTo: document.body, global });
    await flushPromises();
    expect(g.find('[data-testid="grants-unavailable"]').exists()).toBe(true);
    expect(s.find('[data-testid="sync-unavailable"]').exists()).toBe(true);
    expect(core.Grants).not.toHaveBeenCalled();
    expect(g.emitted("ready")).toBeUndefined();
    expect(startTour("desktop-grants", (k) => k)).toBeNull(); // nothing to point at
    expect(startTour("desktop-sync", (k) => k)).toBeNull();
  });

  it("with it, each tour runs once on the first visit", async () => {
    for (const tour of ["desktop-grants", "desktop-sync"]) registerTour(tour, desktopTours[tour]!);
    mount(GrantManager, { attachTo: document.body, global });
    mount(SyncManager, { attachTo: document.body, global });
    await flushPromises();
    for (const tour of ["desktop-grants", "desktop-sync"]) {
      const d = startTour(tour, (k) => k);
      expect(d).not.toBeNull();
      d!.destroy();
      expect(startTour(tour, (k) => k)).toBeNull();
    }
  });
});

describe("choose what to sync", () => {
  const folder = (path: string, over = {}) => ({ path, files: 2, bytes: 2048, here: true, ...over });
  beforeEach(() => {
    HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) { this.open = true; };
    HTMLDialogElement.prototype.close ??= function (this: HTMLDialogElement) { this.open = false; };
    core.SyncFolders.mockResolvedValue([folder("Photos"), folder("Photos/Raw"), folder("Photos/Trip"), folder("Videos", { here: false })]);
  });
  const box = (w: ReturnType<typeof mount>, path: string) => w.get<HTMLInputElement>(`[data-folder="${path}"] input[type=checkbox]`);

  it("leaves out a folder inside another, and saves only that", async () => {
    core.EditSync.mockResolvedValue(pair());
    const w = mount(SyncManager, { global, attachTo: document.body });
    await flushPromises();
    await w.get('[data-testid="sync-choose-p1"]').trigger("click");
    await flushPromises();
    expect(w.find('[data-folder="Photos/Raw"]').exists()).toBe(false); // folded
    await w.get('[data-folder="Photos"] button').trigger("click");
    await box(w, "Photos/Raw").setValue(false);
    expect(box(w, "Photos").element.indeterminate).toBe(true);
    expect(w.find('[data-testid="sync-choose-left"]').exists()).toBe(true); // it stays here until deleted
    await w.get('[data-testid="sync-chooser"] form').trigger("submit");
    await flushPromises();
    expect(core.EditSync).toHaveBeenCalledWith("p1", { skip: ["Photos/Raw"] });
    expect(w.find('[data-testid="sync-chooser"] form').exists()).toBe(false);
    w.unmount();
  });

  it("joins without copying anything until the folders are chosen", async () => {
    const joined = pair({ id: "ab12", enabled: false });
    core.AddSync.mockResolvedValue(joined);
    core.RunSync.mockResolvedValue({ at: "2026-12-26T10:06:00Z", dry_run: true, bytes: 0 });
    const w = mount(SyncManager, { global, attachTo: document.body });
    await flushPromises();
    await w.get('[data-testid="sync-folder"]').trigger("click");
    expect(w.find('[data-testid="sync-pick"]').exists()).toBe(false);
    await w.get<HTMLInputElement>('input[data-testid="sync-join"], [data-testid="sync-join"] input').setValue("ab12");
    await flushPromises();
    await w.get<HTMLInputElement>('input[data-testid="sync-pick"], [data-testid="sync-pick"] input').setValue(true);
    (w.get('[data-testid="sync-add"]').element as HTMLButtonElement).click();
    await flushPromises();
    expect(core.AddSync).toHaveBeenCalledWith(expect.objectContaining({ id: "ab12", paused: true }));
    expect(core.RunSync).toHaveBeenCalledWith("ab12", true);
    await box(w, "Videos").setValue(false);
    await w.get('[data-testid="sync-chooser"] form').trigger("submit");
    await flushPromises();
    expect(core.EditSync).toHaveBeenCalledWith("ab12", { skip: ["Videos"], enabled: true });
    w.unmount();
  });

  it("isn't offered by an older core", async () => {
    core.Capabilities.mockResolvedValue(["sync"]);
    const w = mount(SyncManager, { global });
    await flushPromises();
    expect(w.find('[data-testid="sync-choose-p1"]').exists()).toBe(false);
  });
});
