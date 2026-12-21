import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import VisibilitySettings from "../app/components/VisibilitySettings.vue";
import { useReceiveSettings } from "../app/composables/useReceiveSettings";

const core = vi.hoisted(() => ({ ReceiveSettings: vi.fn(), SetReceiveSettings: vi.fn(), Visibility: vi.fn(), ShowFor: vi.fn() }));
const shell = vi.hoisted(() => ({ VisibilityChanged: vi.fn() }));
vi.mock("#bindings/core", () => ({ Service: core }));
vi.mock("#bindings/shell", () => ({ Shell: shell }));
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} } }));

const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
const global = { config: { globalProperties: { $t } } };
let saved = { dest: "/dl", ask_paired: true, hidden: false };

beforeEach(() => {
  vi.clearAllMocks();
  saved = { dest: "/dl", ask_paired: true, hidden: false };
  core.ReceiveSettings.mockImplementation(async () => ({ ...saved }));
  core.SetReceiveSettings.mockImplementation(async (s) => (saved = { ...s }));
  core.Visibility.mockImplementation(async () => ({ hidden: saved.hidden, visible: !saved.hidden }));
  shell.VisibilityChanged.mockResolvedValue(undefined);
});

describe("Visibility settings", () => {
  it("hide the device, keeping the other receive settings, and tell the tray", async () => {
    const w = mount(VisibilitySettings, { global });
    await flushPromises();
    expect(w.find('[data-testid="show-for"]').exists()).toBe(false);
    await w.get('[data-testid="visible"]').setValue(false);
    await flushPromises();
    expect(core.SetReceiveSettings).toHaveBeenCalledWith({ dest: "/dl", ask_paired: true, hidden: true });
    expect(shell.VisibilityChanged).toHaveBeenCalled();
    expect(w.find('[data-testid="show-for"]').exists()).toBe(true);
  });

  it("show a hidden device for ten minutes, then hide it again", async () => {
    saved.hidden = true;
    const until = new Date(Date.now() + 10 * 60_000).toISOString();
    const w = mount(VisibilitySettings, { global });
    await flushPromises();
    core.ShowFor.mockResolvedValue({});
    core.Visibility.mockResolvedValueOnce({ hidden: true, visible: true, until });
    await w.get('[data-testid="show-for"]').trigger("click");
    await flushPromises();
    expect(core.ShowFor).toHaveBeenCalledWith(10);
    expect(w.find('[data-testid="visible-until"]').exists()).toBe(true);
    await w.get('[data-testid="hide-again"]').trigger("click");
    await flushPromises();
    expect(core.ShowFor).toHaveBeenLastCalledWith(0);
    expect(w.find('[data-testid="show-for"]').exists()).toBe(true);
  });

  it("other receive settings keep the device hidden", async () => {
    saved.hidden = true;
    const r = useReceiveSettings();
    await r.load();
    await r.setAskPaired(false);
    expect(core.SetReceiveSettings).toHaveBeenLastCalledWith({ dest: "/dl", ask_paired: false, hidden: true });
  });
});
