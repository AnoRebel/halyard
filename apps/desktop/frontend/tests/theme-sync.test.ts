import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { compile, customLooks, duplicate, exportLook, type CustomLook } from "@halyard/ui/app/utils/custom-looks";
import { readAppearance, saveLook } from "@halyard/ui/app/utils/appearance";
import { pull, startThemeSync, type ThemeCore } from "../app/utils/theme-sync";
import ThemeSyncSettings from "../app/components/ThemeSyncSettings.vue";

const core = vi.hoisted(() => ({ Capabilities: vi.fn(), Themes: vi.fn(), SetThemeSettings: vi.fn(), PutTheme: vi.fn(), DeleteTheme: vi.fn(), SetActiveTheme: vi.fn() }));
vi.mock("#bindings/core", () => ({ Service: core }));

type Store = Awaited<ReturnType<ThemeCore["Themes"]>>;
let store: Store;
const make = async (label: string): Promise<CustomLook> => {
  const d = duplicate("harbor", label);
  return { ...d, css: (await compile(d)).css };
};
const def = (l: CustomLook) => JSON.parse(exportLook(l));

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  store = { settings: { sync: true, sync_active: false }, themes: {}, active: null };
  core.Capabilities.mockResolvedValue(["send", "themes"]);
  core.Themes.mockImplementation(async () => store);
  core.PutTheme.mockResolvedValue(undefined);
  core.DeleteTheme.mockResolvedValue(undefined);
  core.SetActiveTheme.mockResolvedValue(undefined);
  core.SetThemeSettings.mockImplementation(async (s) => (store.settings = s));
});

describe("theme sync", () => {
  it("takes other devices' looks and deletions, and uploads its own", async () => {
    const theirs = await make("Tide");
    const gone = await make("Old");
    const mine = await make("Mine");
    for (const l of [gone, mine]) saveLook(l);
    store.themes = { [theirs.id]: { data: def(theirs) }, [gone.id]: { deleted: true }, "custom-bad": { data: { format: "halyard-look", version: 1, label: "x", base: "refraction", light: { canvas: "red;}" }, dark: {} } } };
    await pull(core);
    const ids = customLooks().map((l) => l.id);
    expect(ids).toContain(theirs.id);
    expect(ids).not.toContain(gone.id);
    expect(ids).not.toContain("custom-bad"); // fails the checks: skipped
    expect(core.PutTheme).toHaveBeenCalledTimes(1); // only the look the store didn't have
    expect(core.PutTheme).toHaveBeenCalledWith(mine.id, def(mine));
  });

  it("does nothing while sync is off", async () => {
    store.settings.sync = false;
    store.themes = { "custom-x1": { data: def(await make("X")) } };
    await pull(core);
    expect(customLooks()).toEqual([]);
  });

  it("sends the user's edits, but not ones it applied from another device", async () => {
    const stop = await startThemeSync(core, () => () => {});
    await flushPromises();
    const look = await make("Edited here");
    saveLook(look);
    expect(core.PutTheme).toHaveBeenCalledWith(look.id, def(look));
    core.PutTheme.mockClear();
    const theirs = await make("From the laptop");
    store.themes = { [look.id]: { data: def(look) }, [theirs.id]: { data: def(theirs) } };
    await pull(core);
    expect(core.PutTheme).not.toHaveBeenCalled(); // no echo back
    stop();
  });

  it("follows the look in use only where opted in", async () => {
    const theirs = await make("Tide");
    store.themes = { [theirs.id]: { data: def(theirs) } };
    store.active = { id: theirs.id };
    await pull(core);
    expect(readAppearance().look).not.toBe(theirs.id);
    store.settings.sync_active = true;
    await pull(core);
    expect(readAppearance().look).toBe(theirs.id);
  });

  it("stays off without the capability", async () => {
    core.Capabilities.mockResolvedValue(["send"]);
    await startThemeSync(core, () => () => {});
    saveLook(await make("Y"));
    expect(core.PutTheme).not.toHaveBeenCalled();
    const w = mount(ThemeSyncSettings);
    await flushPromises();
    expect(w.find('[data-testid="theme-sync"]').exists()).toBe(false);
  });

  it("the settings turn sync on, then the look choice", async () => {
    store.settings.sync = false;
    const w = mount(ThemeSyncSettings);
    await flushPromises();
    await w.get('[data-testid="theme-sync-on"]').setValue(true);
    await flushPromises();
    expect(core.SetThemeSettings).toHaveBeenLastCalledWith({ sync: true, sync_active: false });
    await w.get('[data-testid="theme-sync-active"]').setValue(true);
    await flushPromises();
    expect(core.SetThemeSettings).toHaveBeenLastCalledWith({ sync: true, sync_active: true });
  });
});
