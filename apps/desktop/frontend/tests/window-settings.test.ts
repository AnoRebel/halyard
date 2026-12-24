import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import WindowSettings from "../app/components/WindowSettings.vue";

const shell = vi.hoisted(() => ({ Settings: vi.fn(), Translucent: vi.fn(), SetTranslucent: vi.fn() }));
vi.mock("#bindings/shell", () => ({ Shell: shell }));

const global = { config: { globalProperties: { $t: (k: string) => k } } };
const pending = '[data-testid="translucent-pending"]';

beforeEach(() => {
  vi.clearAllMocks();
  shell.Settings.mockResolvedValue({ translucent: false });
  shell.Translucent.mockResolvedValue(false);
  shell.SetTranslucent.mockResolvedValue(undefined);
});

describe("Translucent window", () => {
  it("is saved, and says it needs a restart until it matches the open window", async () => {
    const w = mount(WindowSettings, { global });
    await flushPromises();
    expect(w.get(pending).text()).toBe("");
    await w.get('[data-testid="translucent"]').setValue(true);
    await flushPromises();
    expect(shell.SetTranslucent).toHaveBeenCalledWith(true);
    expect(w.get(pending).text()).toBe("desktop.window.restart");
    await w.get('[data-testid="translucent"]').setValue(false);
    await flushPromises();
    expect(w.get(pending).text()).toBe("");
  });

  it("shows why it couldn't be saved", async () => {
    shell.SetTranslucent.mockRejectedValue(new Error("disk full"));
    const w = mount(WindowSettings, { global });
    await flushPromises();
    await w.get('[data-testid="translucent"]').setValue(true);
    await flushPromises();
    expect(w.get('[data-testid="window-error"]').text()).toContain("disk full");
    expect(w.get(pending).text()).toBe("");
  });
});
