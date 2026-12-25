import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import QuickSettings from "../app/components/QuickSettings.vue";
import { shortcutOf } from "../app/utils/shortcut";

const shell = vi.hoisted(() => ({ QuickSettings: vi.fn(), SetFileMenu: vi.fn(), SetShortcut: vi.fn() }));
vi.mock("#bindings/shell", () => ({ Shell: shell }));

const press = (code: string, key: string, mods: KeyboardEventInit = {}) => window.dispatchEvent(new KeyboardEvent("keydown", { code, key, cancelable: true, ...mods }));

beforeEach(() => {
  vi.clearAllMocks();
  shell.QuickSettings.mockResolvedValue({ menuOffered: true, menu: false, shortcut: "", suggested: false });
  shell.SetShortcut.mockResolvedValue(undefined);
});

describe("quick send settings", () => {
  it("names keys by their place, and refuses plain typing", () => {
    const e = { ctrlKey: false, altKey: false, shiftKey: false, metaKey: false };
    expect(shortcutOf({ ...e, code: "KeyS", ctrlKey: true, altKey: true }, false)).toBe("Ctrl+Alt+S");
    expect(shortcutOf({ ...e, code: "Digit2", metaKey: true, altKey: true }, true)).toBe("Option+Cmd+2");
    expect(shortcutOf({ ...e, code: "KeyS", shiftKey: true }, false)).toBe("");
    expect(shortcutOf({ ...e, code: "ControlLeft", ctrlKey: true }, false)).toBe("");
  });

  it("records a shortcut only while asked to, and Esc cancels", async () => {
    const w = mount(QuickSettings);
    await flushPromises();
    press("KeyS", "s", { ctrlKey: true, altKey: true });
    await w.get('[data-testid="shortcut-set"]').trigger("click");
    press("KeyA", "a");
    await flushPromises();
    expect(w.get('[data-testid="shortcut-press"]').text()).toBe("desktop.quick.shortcutNeeds");
    press("Escape", "Escape");
    await flushPromises();
    expect(shell.SetShortcut).not.toHaveBeenCalled();
    await w.get('[data-testid="shortcut-set"]').trigger("click");
    press("KeyS", "s", { ctrlKey: true, altKey: true });
    await flushPromises();
    expect(shell.SetShortcut).toHaveBeenCalledExactlyOnceWith("Ctrl+Alt+S");
    w.unmount();
  });

  it("says when the shortcut is refused, and has no menu setting where there is none", async () => {
    shell.QuickSettings.mockResolvedValue({ menuOffered: false, menu: false, shortcut: "Ctrl+Alt+S", suggested: false });
    shell.SetShortcut.mockRejectedValue(new Error("taken"));
    const w = mount(QuickSettings);
    await flushPromises();
    expect(w.find('[data-testid="file-menu"]').exists()).toBe(false);
    await w.get('[data-testid="shortcut-set"]').trigger("click");
    press("F9", "F9", { ctrlKey: true });
    await flushPromises();
    expect(w.find('[data-testid="quick-error"]').exists()).toBe(true);
    expect(w.get('[data-testid="shortcut"]').text()).toMatch(/Ctrl.*Alt.*S/s);
    w.unmount();
  });
});
