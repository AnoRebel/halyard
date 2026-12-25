import { beforeEach, describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";

import ShellDialogs from "../app/components/ShellDialogs.vue";
import DesktopTransfersPanel from "../app/components/DesktopTransfersPanel.vue";
import UpdateSettings from "../app/components/UpdateSettings.vue";
import { useAboutOpen, useChangelogOpen } from "../app/composables/useChangelogOpen";
import { useShellRequests } from "../app/composables/useShellRequests";

// What the tray and notifications ask for, as events from the Go side.
const handlers = new Map<string, (ev: { data?: unknown }) => void>();
const browser = vi.hoisted(() => ({ OpenURL: vi.fn() }));
vi.mock("@wailsio/runtime", () => ({
  Browser: browser,
  Events: { On: (name: string, f: (ev: { data?: unknown }) => void) => (handlers.set(name, f), () => handlers.delete(name)) },
}));
const router = vi.hoisted(() => ({ push: vi.fn(async () => {}), resolve: () => ({ matched: [{}] }), currentRoute: { value: { path: "/settings" } } }));
vi.mock("#imports", async (original) => ({ ...(await original<object>()), useRouter: () => router }));
const links = vi.hoisted(() => ({ TakeShared: vi.fn() }));
vi.mock("#bindings/links", () => ({ Service: links }));
vi.mock("#bindings/shell", () => ({ Shell: { AnswerClose: vi.fn(), Quit: vi.fn() } }));
vi.mock("#bindings/about", () => ({ Service: { Version: async () => "1.2.3" } }));
const core = vi.hoisted(() => ({ Status: vi.fn(), Sessions: vi.fn(), Files: vi.fn() }));
vi.mock("#bindings/core", () => ({ Service: core }));
const up = vi.hoisted(() => ({ UpdateState: vi.fn(), UpdateSettings: vi.fn(), CheckForUpdate: vi.fn() }));
vi.mock("#bindings/updater", () => ({ Service: up }));
vi.mock("../app/components/PairDialog.vue", () => ({ default: { render: () => null } }));
vi.mock("../app/components/RequestDialog.vue", () => ({ default: { render: () => null } }));

const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
const global = { stubs: { DeviceMark: true }, config: { globalProperties: { $t } } };
const fire = async (name: string, data?: unknown) => {
  handlers.get(name)!({ data });
  await flushPromises();
};
const about = () => document.body.querySelector<HTMLDialogElement>('[data-testid="about"]');

beforeEach(() => {
  vi.clearAllMocks();
  document.body.innerHTML = "";
  router.currentRoute.value.path = "/settings";
  useAboutOpen().value = useChangelogOpen().value = false;
  useShellRequests().session.value = "";
  useShellRequests().checkUpdates.value = false;
  core.Status.mockResolvedValue({ mode: "in-process" });
  links.TakeShared.mockResolvedValue({ files: null, text: "" });
  useShellRequests().shared.value = undefined;
});

describe("tray actions", () => {
  it("About shows the version, and leads to the changelog and the source", async () => {
    const w = mount(ShellDialogs, { attachTo: document.body, global });
    expect(about()?.open ?? false).toBe(false);
    await fire("halyard:about");
    expect(about()!.open).toBe(true);
    expect(about()!.textContent).toContain("1.2.3");
    about()!.querySelector<HTMLElement>('[data-testid="about-source"]')!.click();
    expect(browser.OpenURL).toHaveBeenCalledWith("https://github.com/AnoRebel/halyard");
    about()!.querySelector<HTMLElement>('[data-testid="about-changelog"]')!.click();
    await flushPromises();
    expect(useAboutOpen().value).toBe(false);
    expect(useChangelogOpen().value).toBe(true);
    w.unmount();
  });

  it("a link opened while another page shows leads to the start page, which shows it", async () => {
    const w = mount(ShellDialogs, { attachTo: document.body, global });
    await fire("halyard:link", { link: { kind: "pair" } });
    expect(router.push).toHaveBeenCalledWith("/");
    router.push.mockClear();
    router.currentRoute.value.path = "/";
    await fire("halyard:link", { link: { kind: "pair" } });
    expect(router.push).not.toHaveBeenCalled();
    w.unmount();
  });

  it("what another app shares goes to quick send, at the start and while running", async () => {
    links.TakeShared.mockResolvedValueOnce({ files: ["content://m/1#a.jpg"], text: "", to: "lab", quick: true });
    const w = mount(ShellDialogs, { attachTo: document.body, global });
    await flushPromises();
    expect(useShellRequests().shared.value).toEqual({ files: ["content://m/1#a.jpg"], text: "", to: "lab" });
    expect(router.push).toHaveBeenCalledWith("/quick");
    links.TakeShared.mockResolvedValueOnce({ files: null, text: "", to: "", quick: true }); // the widget: nothing in it yet
    useAboutOpen().value = true;
    await fire("halyard:shared");
    expect(useShellRequests().shared.value).toEqual({ files: [], text: "", to: "" });
    expect(useAboutOpen().value).toBe(false);
    router.push.mockClear();
    links.TakeShared.mockResolvedValueOnce({ files: null, text: "", to: "", quick: false });
    await fire("halyard:shared"); // already taken
    expect(router.push).not.toHaveBeenCalled();
    w.unmount();
  });

  it("choosing a transfer brings Transfers up and marks that transfer", async () => {
    const s = (id: string) => ({ id, direction: "send", state: "running", mode: "e2e", total_bytes: 10, peers: [] });
    core.Sessions.mockResolvedValue([s("a"), s("b")]);
    const w = mount(ShellDialogs, { attachTo: document.body, global });
    await fire("halyard:about");
    await fire("halyard:open-session", "b");
    expect(useAboutOpen().value).toBe(false); // not behind About
    expect(router.push).toHaveBeenCalledWith(expect.stringMatching(/^\/\?panel=transfers&at=\d+$/));
    const panel = mount(DesktopTransfersPanel, { attachTo: document.body, global });
    await flushPromises();
    expect(panel.findAll(".is-marked").map((e) => e.attributes("data-id"))).toEqual(["b"]);
    expect(document.activeElement?.getAttribute("data-id")).toBe("b");
    expect(useShellRequests().session.value).toBe("");
    panel.unmount();
    w.unmount();
  });

  it("Cancel on a notification asks first, in Transfers", async () => {
    core.Sessions.mockResolvedValue([{ id: "a", direction: "send", state: "running", mode: "e2e", total_bytes: 10, peers: [] }]);
    const w = mount(ShellDialogs, { attachTo: document.body, global });
    await fire("halyard:cancel-session", "a");
    const panel = mount(DesktopTransfersPanel, { attachTo: document.body, global });
    await flushPromises();
    expect(document.querySelector("dialog[open]")?.textContent).toContain("desktop.transfers.cancelTitle");
    expect(useShellRequests().cancel.value).toBe("");
    panel.unmount();
    w.unmount();
  });

  it("Choose files on a notification lists the files of that transfer", async () => {
    core.Files.mockResolvedValue([{ index: 0, path: "a", size: 1 }, { index: 1, path: "b", size: 1 }]);
    core.Sessions.mockResolvedValue(["x", "a"].map((id) => ({ id, direction: "receive", state: "asking", mode: "e2e", total_bytes: 2, files: 2, names: ["a", "b"], peers: [] })));
    const w = mount(ShellDialogs, { attachTo: document.body, global });
    await fire("halyard:choose-files", "a");
    const panel = mount(DesktopTransfersPanel, { attachTo: document.body, global });
    await flushPromises();
    expect(core.Files.mock.calls).toEqual([["a"]]);
    expect(document.querySelector('dialog[open] [data-testid="chooser-row"]')).not.toBeNull();
    expect(useShellRequests().choose.value).toBe("");
    panel.unmount();
    w.unmount();
  });

  const updates = async (settings: object, state: object = {}) => {
    up.UpdateState.mockResolvedValue({ enabled: true, selfUpdate: true, current: "1.0.0", ready: false, checking: false, ...state });
    up.UpdateSettings.mockResolvedValue({ every: "daily", channel: "stable", download: false, ...settings });
    up.CheckForUpdate.mockResolvedValue({ enabled: true, selfUpdate: true, current: "1.0.0", ready: false, checking: false, checked: true });
    const w = mount(ShellDialogs, { attachTo: document.body, global });
    await fire("halyard:updates");
    expect(router.push).toHaveBeenCalledWith("/settings#updates");
    const u = mount(UpdateSettings, { attachTo: document.body, global });
    await flushPromises();
    u.unmount();
    w.unmount();
  };
  it("Check for updates opens Updates and looks, once", async () => {
    await updates({});
    expect(up.CheckForUpdate).toHaveBeenCalledOnce();
  });
  it("Check for updates does not look when checking is off, or an update waits", async () => {
    await updates({ every: "off" });
    await updates({}, { ready: true, available: "1.1.0" });
    expect(up.CheckForUpdate).not.toHaveBeenCalled();
  });
});
