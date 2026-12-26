import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import UpdateSettings from "../app/components/UpdateSettings.vue";
import { useShellRequests } from "../app/composables/useShellRequests";

const up = vi.hoisted(() => ({
  UpdateState: vi.fn(),
  UpdateSettings: vi.fn(),
  SetUpdateSettings: vi.fn(),
  CheckForUpdate: vi.fn(),
  DownloadUpdate: vi.fn(),
  InstallUpdate: vi.fn(),
  DiscardUpdate: vi.fn(),
  UpdateChanges: vi.fn(),
}));
const browser = vi.hoisted(() => ({ OpenURL: vi.fn() }));
vi.mock("#bindings/updater", () => ({ Service: up }));
vi.mock("@wailsio/runtime", () => ({ Browser: browser }));

const base = { enabled: true, selfUpdate: true, current: "1.0.0", ready: false, checking: false };
const settings = { every: "daily", channel: "stable", download: false };

async function panel(state: object, s: object = settings) {
  up.UpdateState.mockResolvedValue({ ...base, ...state });
  up.UpdateSettings.mockResolvedValue(s);
  const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
  const w = mount(UpdateSettings, { attachTo: document.body, global: { config: { globalProperties: { $t } } } });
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
  it("downloads at once when asked for from the update notice", async () => {
    useShellRequests().downloadUpdate.value = true;
    up.DownloadUpdate.mockResolvedValue({ ...base, available: "1.1.0", ready: true });
    const w = await panel({ available: "1.1.0" });
    expect(up.DownloadUpdate).toHaveBeenCalledOnce();
    expect(step(w)).toBe("ready");
    expect(useShellRequests().downloadUpdate.value).toBe(false);
  });

  it("tells Settings it's ready for the tour only when updates are on", async () => {
    const on = await panel({});
    expect(on.emitted("ready")).toHaveLength(1);
    const off = await panel({ enabled: false });
    expect(off.emitted("ready")).toBeUndefined();
  });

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

  const changelog = {
    versions: [
      { version: "1.1.0", actions: [{ type: "action", text: "Update your server first." }], entries: [{ type: "added", text: "Drops." }] },
      { version: "1.0.0", entries: [{ type: "added", text: "First." }] },
    ],
  };
  const q = (id: string) => document.body.querySelector<HTMLElement>(`[data-testid="${id}"]`);

  it("ready: shows the update's verified changes, and installs only after required actions are acknowledged", async () => {
    const w = await panel({ available: "1.1.0", ready: true });
    expect(has(w, "check")).toBe(false);
    up.UpdateChanges.mockResolvedValue({ verified: true, changelog });
    up.InstallUpdate.mockResolvedValue(undefined);
    await w.get('[data-testid="install"]').trigger("click");
    await flushPromises();
    expect(up.InstallUpdate).not.toHaveBeenCalled();
    expect(q("changelog-actions")?.textContent).toContain("Update your server first.");
    expect(document.body.textContent).not.toContain("First."); // only versions after 1.0.0
    expect(q("changelog-apply")?.hasAttribute("disabled")).toBe(true);
    q("changelog-ack")!.click();
    await flushPromises();
    q("changelog-apply")!.click();
    await flushPromises();
    expect(up.InstallUpdate).toHaveBeenCalledOnce();
    expect(w.get('[data-testid="discard"]').attributes("disabled")).toBeDefined(); // it's restarting
  });

  it("never shows a changelog that couldn't be verified, and says so", async () => {
    const w = await panel({ available: "1.1.0", ready: true });
    up.UpdateChanges.mockResolvedValue({ verified: false, problem: "update: the download does not match the signed release" });
    await w.get('[data-testid="install"]').trigger("click");
    await flushPromises();
    expect(q("changelog-modal")).toBeNull();
    expect(w.get('[data-testid="unverified"]').text()).toContain("desktop.updates.unverified");
    expect(up.InstallUpdate).not.toHaveBeenCalled();
    await w.get('[data-testid="install-anyway"]').trigger("click");
    expect(up.InstallUpdate).toHaveBeenCalledOnce();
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

  it("on Android: installs through Android's installer, and leaves updating to a store", async () => {
    const agent = vi.spyOn(navigator, "userAgent", "get").mockReturnValue("Mozilla/5.0 (Linux; Android 15; Pixel)");
    try {
      const w = await panel({ available: "1.1.0", ready: true });
      expect(w.get('[data-testid="update-status"]').text()).toContain("desktop.updates.readyPhone");
      expect(has(w, "install-note")).toBe(true);
      up.UpdateChanges.mockResolvedValue({ verified: false, problem: "none" });
      await w.get('[data-testid="install"]').trigger("click");
      await flushPromises();
      await w.get('[data-testid="install-anyway"]').trigger("click");
      await flushPromises();
      expect(up.InstallUpdate).toHaveBeenCalledOnce();
      expect(w.get('[data-testid="install"]').attributes("disabled")).toBeUndefined(); // the user may have said no

      const store = await panel({ available: "1.1.0", selfUpdate: false, notSelf: "installed with F-Droid, which updates it", releaseUrl: "https://example.invalid/r" });
      expect(store.get('[data-testid="not-self"]').text()).toContain("F-Droid");
      expect(has(store, "download") || has(store, "release-page") || has(store, "auto-download")).toBe(false);
    } finally {
      agent.mockRestore();
    }
  });

  it("shows what a background check found while it is open", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    try {
      const w = await panel({});
      expect(step(w)).toBe("current");
      up.UpdateState.mockResolvedValue({ ...base, available: "1.1.0" });
      vi.advanceTimersByTime(5000);
      await flushPromises();
      expect(step(w)).toBe("available");
      w.unmount();
    } finally {
      vi.useRealTimers();
    }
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

  it("a channel that fails to save goes back to the saved one, with the reason", async () => {
    const w = await panel({});
    up.SetUpdateSettings.mockRejectedValueOnce(new Error("settings are read-only"));
    const channel = w.get<HTMLSelectElement>('[data-testid="update-channel"]');
    await channel.setValue("beta");
    await flushPromises();
    expect(up.SetUpdateSettings).toHaveBeenCalledWith({ ...settings, channel: "beta" });
    expect(channel.element.value).toBe(settings.channel);
    expect(w.get('[data-testid="update-problem"]').text()).toContain("read-only");
  });
});
