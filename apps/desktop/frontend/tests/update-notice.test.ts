import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import UpdateNotice from "../app/components/UpdateNotice.vue";
import { useShellRequests } from "../app/composables/useShellRequests";
import { useUpdateSeen } from "../app/composables/useUpdateSeen";

const up = vi.hoisted(() => ({ UpdateState: vi.fn(), UpdateSettings: vi.fn(), UpdateChanges: vi.fn() }));
const device = vi.hoisted(() => ({ android: false }));
vi.mock("#bindings/links", () => ({ Service: {} }));
vi.mock("#bindings/updater", () => ({ Service: up }));
vi.mock("../app/utils/platform", () => ({ onAndroid: () => device.android }));

const entry = (component: string, text: string) => ({ type: "added", component, text });
const changes = {
  verified: true,
  changelog: {
    versions: [
      { version: "1.1.0", date: "", actions: [{ type: "action", component: "server", text: "Update your server." }], entries: [entry("desktop", "Choose folders"), entry("cli", "A flag")] },
      { version: "1.0.0", date: "", actions: [], entries: [entry("desktop", "Old news")] },
    ],
  },
};
const state = { enabled: true, selfUpdate: true, current: "1.0.0", available: "1.1.0", ready: false };
const dialog = () => document.body.querySelector<HTMLDialogElement>('[data-testid="changelog-modal"]');
const isOpen = () => dialog()?.open ?? false;
let w: ReturnType<typeof mount> | undefined;
async function start(s: object = {}, every = "daily") {
  up.UpdateState.mockResolvedValue({ ...state, ...s });
  up.UpdateSettings.mockResolvedValue({ every, channel: "stable", download: false });
  const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
  w = mount(UpdateNotice, { attachTo: document.body, global: { config: { globalProperties: { $t } } } });
  await flushPromises();
  return w;
}
const width = (wide: boolean) => (globalThis.matchMedia = ((q: string) => ({ matches: wide, media: q, addEventListener() {}, removeEventListener() {} })) as unknown as typeof matchMedia);
const button = () => w!.find('[data-testid="update-notice"]');

beforeEach(() => {
  vi.clearAllMocks();
  document.body.innerHTML = "";
  localStorage.clear();
  device.android = false;
  width(true);
  useShellRequests().downloadUpdate.value = false;
  up.UpdateChanges.mockResolvedValue(changes);
});
afterEach(() => w?.unmount());

describe("update notice", () => {
  it("opens once per version with what's new for this app, required steps kept, and keeps a button", async () => {
    await start();
    expect(isOpen()).toBe(true);
    const text = dialog()!.textContent!;
    expect(text).toContain("Update your server.");
    expect(text).toContain("Choose folders");
    expect(text).not.toContain("A flag");
    expect(text).not.toContain("Old news");
    w!.unmount();
    await start();
    expect(isOpen()).toBe(false);
    expect(button().exists()).toBe(true);
    await button().trigger("click");
    await flushPromises();
    expect(isOpen()).toBe(true);
  });

  it("downloads from there without asking to confirm the steps yet", async () => {
    await start();
    expect(dialog()!.querySelector('[data-testid="changelog-ack"]')).toBeNull();
    const go = dialog()!.querySelector<HTMLButtonElement>('[data-testid="changelog-apply"]')!;
    expect(go.textContent).toContain("desktop.updates.download");
    go.click();
    await flushPromises();
    expect(useShellRequests().downloadUpdate.value).toBe(true);
  });

  it("stays closed when the user looks only by hand, or has seen the version in Settings", async () => {
    await start({}, "manual");
    expect(isOpen()).toBe(false);
    w!.unmount();
    useUpdateSeen().value = "1.1.0";
    await flushPromises();
    await start();
    expect(isOpen()).toBe(false);
  });

  it("shows nothing without an update, or for a store's copy on a phone", async () => {
    await start({ available: "" });
    expect(button().exists()).toBe(false);
    w!.unmount();
    device.android = true;
    await start({ selfUpdate: false });
    expect(button().exists()).toBe(false);
    expect(isOpen()).toBe(false);
  });

  it("never shows changes that didn't verify", async () => {
    up.UpdateChanges.mockResolvedValue({ verified: false, problem: "bad signature" });
    await start();
    expect(isOpen()).toBe(false);
    expect(button().exists()).toBe(true);
  });

  // Older web views place fixed elements in the header, over its buttons.
  it("keeps its button out of the header on a phone", async () => {
    width(false);
    await start();
    const b = document.body.querySelector('[data-testid="update-notice"]');
    expect(b).not.toBeNull();
    expect(b!.closest(".fixed, .max-sm\\:fixed")!.parentElement).toBe(document.body);
  });
});
