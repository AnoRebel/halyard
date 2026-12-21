import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import UpdateSettings from "../app/components/UpdateSettings.vue";

const up = vi.hoisted(() => ({
  UpdateState: vi.fn(),
  UpdateSettings: vi.fn(),
  SetUpdateSettings: vi.fn(),
  CheckForUpdate: vi.fn(),
  DownloadUpdate: vi.fn(),
  InstallUpdate: vi.fn(),
  DiscardUpdate: vi.fn(),
}));
const browser = vi.hoisted(() => ({ OpenURL: vi.fn() }));
vi.mock("#bindings/updater", () => ({ Service: up }));
vi.mock("@wailsio/runtime", () => ({ Browser: browser }));

const base = { enabled: true, selfUpdate: true, current: "1.0.0", ready: false, checking: false };
const settings = { every: "daily", channel: "stable", download: false };

async function panel(state: object, s: object = settings) {
  up.UpdateState.mockResolvedValue({ ...base, ...state });
  up.UpdateSettings.mockResolvedValue(s);
  const w = mount(UpdateSettings, { attachTo: document.body });
  await flushPromises();
  return w;
}
const step = (w: Awaited<ReturnType<typeof panel>>) => w.get('[data-testid="update-settings"]').attributes("data-step");
const has = (w: Awaited<ReturnType<typeof panel>>, id: string) => w.find(`[data-testid="${id}"]`).exists();

beforeEach(() => {
  vi.clearAllMocks();
  document.body.innerHTML = "";
});

describe("desktop update settings", () => {
  it("a build without an update source says so and offers nothing to press", async () => {
    const w = await panel({ enabled: false });
    expect(step(w)).toBe("unavailable");
    expect(w.get('[data-testid="update-status"]').text()).toContain("desktop.updates.unavailable");
    expect(has(w, "check") || has(w, "update-every")).toBe(false);
  });

  it("says it hasn't looked yet rather than claiming up to date, and when it last looked after", async () => {
    const w = await panel({});
    expect(w.get('[data-testid="update-status"]').text()).toContain("desktop.updates.notChecked");
    up.CheckForUpdate.mockResolvedValue({ ...base, checked: true });
    up.UpdateSettings.mockResolvedValue({ ...settings, lastChecked: "2026-12-21T01:00:00Z" });
    await w.get('[data-testid="check"]').trigger("click");
    await flushPromises();
    expect(w.get('[data-testid="update-status"]').text()).toContain("desktop.updates.current");
  });

  it("after a restart, says when it last looked, not that it's up to date", async () => {
    const w = await panel({}, { ...settings, lastChecked: "2026-12-21T01:00:00Z" });
    expect(w.get('[data-testid="update-status"]').text()).toContain("desktop.updates.lastLooked");
  });

  it("up to date: checking is the one action, and a found update offers Download", async () => {
    const w = await panel({});
    expect(step(w)).toBe("current");
    expect(has(w, "download")).toBe(false);
    up.CheckForUpdate.mockResolvedValue({ ...base, available: "1.1.0" });
    await w.get('[data-testid="check"]').trigger("click");
    await flushPromises();
    expect(step(w)).toBe("available");
    expect(w.get('[data-testid="update-status"]').text()).toContain('"version":"1.1.0"');
    up.DownloadUpdate.mockResolvedValue({ ...base, available: "1.1.0", ready: true });
    await w.get('[data-testid="download"]').trigger("click");
    await flushPromises();
    expect(step(w)).toBe("ready");
  });

  it("ready: Restart and install, and nothing else can be pressed while it restarts", async () => {
    const w = await panel({ available: "1.1.0", ready: true });
    expect(has(w, "check")).toBe(false);
    up.InstallUpdate.mockResolvedValue(undefined);
    await w.get('[data-testid="install"]').trigger("click");
    expect(up.InstallUpdate).toHaveBeenCalledOnce();
    expect(w.get('[data-testid="discard"]').attributes("disabled")).toBeDefined();
  });

  it("ready: Not now deletes the download", async () => {
    const w = await panel({ available: "1.1.0", ready: true });
    up.UpdateState.mockResolvedValue({ ...base, available: "1.1.0", ready: false });
    await w.get('[data-testid="discard"]').trigger("click");
    await flushPromises();
    expect(up.DiscardUpdate).toHaveBeenCalledOnce();
    expect(step(w)).toBe("available");
  });

  it("a copy that can't replace itself is pointed at the release page, never offered Download", async () => {
    const w = await panel({ available: "1.1.0", selfUpdate: false, notSelf: "not running from an AppImage", releaseUrl: "https://example.invalid/r" });
    expect(step(w)).toBe("manual");
    expect(has(w, "download")).toBe(false);
    expect(w.get('[data-testid="not-self"]').text()).toContain("AppImage");
    await w.get('[data-testid="release-page"]').trigger("click");
    expect(browser.OpenURL).toHaveBeenCalledWith("https://example.invalid/r");
  });

  it("shows why a check or download failed", async () => {
    const w = await panel({ problem: "https://u/stable/latest.json: not found" });
    expect(w.get('[data-testid="update-problem"]').text()).toContain("not found");
    up.CheckForUpdate.mockRejectedValue(new Error("network is down"));
    await w.get('[data-testid="check"]').trigger("click");
    await flushPromises();
    expect(w.get('[data-testid="update-problem"]').text()).toContain("network is down");
  });

  it("Never turns off checking and automatic downloads, and says no requests are made", async () => {
    const w = await panel({}, { ...settings, every: "off" });
    expect(w.get('[data-testid="check"]').attributes("disabled")).toBeDefined();
    expect(has(w, "off-note")).toBe(true);
    expect(w.get('[data-testid="auto-download"]').attributes("disabled")).toBeDefined();
  });

  it("saves a new channel and shows what the server now reports", async () => {
    const w = await panel({ available: "1.1.0" });
    up.SetUpdateSettings.mockResolvedValue(undefined);
    up.UpdateState.mockResolvedValue({ ...base });
    await w.get('[data-testid="update-channel"]').setValue("beta");
    await flushPromises();
    expect(up.SetUpdateSettings).toHaveBeenCalledWith({ ...settings, channel: "beta" });
    expect(step(w)).toBe("current");
  });
});
