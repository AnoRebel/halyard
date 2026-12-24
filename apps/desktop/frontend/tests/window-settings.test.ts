import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import WindowSettings from "../app/components/WindowSettings.vue";

const shell = vi.hoisted(() => ({ Settings: vi.fn(), Window: vi.fn(), SetTranslucent: vi.fn(), SetBlur: vi.fn(), SetOpacity: vi.fn() }));
vi.mock("#bindings/shell", () => ({ Shell: shell }));

const global = { config: { globalProperties: { $t: (k: string) => k } } };
const pending = '[data-testid="translucent-pending"]';

beforeEach(() => {
  vi.clearAllMocks();
  shell.Settings.mockResolvedValue({ translucent: false, blur: true, opacity: 0 });
  shell.Window.mockResolvedValue({ translucent: false, blur: true, opacity: 0 });
  shell.SetBlur.mockResolvedValue(undefined);
  shell.SetOpacity.mockResolvedValue(undefined);
  document.documentElement.removeAttribute("style");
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

  it("offers blur and opacity only when translucent; blur needs a restart, opacity shows at once", async () => {
    vi.useFakeTimers();
    try {
      const w = mount(WindowSettings, { global });
      await flushPromises();
      expect(w.find('[data-testid="translucent-options"]').exists()).toBe(false);

      shell.Settings.mockResolvedValue({ translucent: true, blur: true, opacity: 0 });
      shell.Window.mockResolvedValue({ translucent: true, blur: true, opacity: 0 });
      const v = mount(WindowSettings, { global });
      await flushPromises();
      expect(v.get(pending).text()).toBe("");
      const range = v.get('[data-testid="window-settings"] input[type="range"]');
      const chosen = () => document.documentElement.style.getPropertyValue("--window-chosen");
      await range.setValue("90");
      expect(chosen()).toBe("90%");
      expect(v.get('[data-testid="window-opacity-low"]').text()).toBe("");
      await range.setValue("70");
      expect(chosen()).toBe("70%");
      expect(v.get('[data-testid="window-opacity-low"]').text()).toContain("opacityLow");
      expect(v.get(pending).text()).toBe("");
      await vi.advanceTimersByTimeAsync(300);
      expect(shell.SetOpacity.mock.calls).toEqual([[70]]); // once, where it came to rest
      await v.get('[data-testid="window-opacity-reset"]').trigger("click");
      expect(chosen()).toBe("");

      await v.get('[data-testid="window-blur"]').setValue(false);
      await flushPromises();
      expect(shell.SetBlur).toHaveBeenCalledWith(false);
      expect(v.get(pending).text()).toBe("desktop.window.restart");
    } finally {
      vi.useRealTimers();
    }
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
