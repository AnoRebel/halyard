import { describe, expect, it, vi } from "vitest";
import { flushPromises, mount } from "@vue/test-utils";

import ShellDialogs from "../app/components/ShellDialogs.vue";
import HelpMenu from "../app/components/HelpMenu.vue";
import ChangelogButton from "../app/components/ChangelogButton.vue";
import { useChangelogOpen } from "../app/composables/useChangelogOpen";

// The native Help menu sends "halyard:changelog"; keep the handler to fire it.
const handlers = new Map<string, (ev: { data?: unknown }) => void>();
vi.mock("@wailsio/runtime", () => ({
  Events: { On: (name: string, f: (ev: { data?: unknown }) => void) => (handlers.set(name, f), () => handlers.delete(name)) },
}));
vi.mock("#bindings/links", () => ({ Service: { TakeShared: async () => ({ files: null, text: "" }) } }));
vi.mock("#bindings/shell", () => ({ Shell: { AnswerClose: vi.fn(), Quit: vi.fn() } }));
const help = vi.hoisted(() => ({ Available: vi.fn(async () => true), Open: vi.fn(async () => {}) }));
vi.mock("#bindings/help", () => ({ Service: help }));
// About has its own tests (tray-actions); here it would pull in the engine bindings.
vi.mock("../app/components/AboutDialog.vue", () => ({ default: { render: () => null } }));
// Pairing has its own tests; here it would only pull in the engine bindings.
vi.mock("../app/components/PairDialog.vue", () => ({ default: { render: () => null } }));
vi.mock("../app/components/RequestDialog.vue", () => ({ default: { render: () => null } }));

const $t = (k: string, p?: Record<string, unknown>) => (p ? `${k} ${JSON.stringify(p)}` : k);
const global = { config: { globalProperties: { $t } } };
const shown = () => document.body.querySelector<HTMLDialogElement>('[data-testid="changelog-modal"]')?.open === true;
const entries = () => document.body.querySelectorAll('[data-testid="changelog-entry"]').length;

async function setup() {
  useChangelogOpen().value = false;
  const dialogs = mount(ShellDialogs, { attachTo: document.body, global });
  const help = mount(HelpMenu, { attachTo: document.body, global });
  await flushPromises();
  return { dialogs, help };
}

describe("the full changelog in the desktop app", () => {
  it("opens from the in-app Help menu, with the bundled history (no network)", async () => {
    const fetchSpy = vi.spyOn(globalThis, "fetch");
    const { dialogs, help } = await setup();
    expect(shown()).toBe(false);
    await help.get('[data-testid="help-menu"] button').trigger("click");
    await flushPromises();
    const item = [...document.body.querySelectorAll<HTMLElement>('[role="menuitem"]')].find((e) => e.textContent?.includes("menu.changelog"));
    item!.click();
    await flushPromises();
    expect(shown()).toBe(true);
    expect(entries()).toBeGreaterThan(10); // the repository's CHANGELOG.md, built in
    expect(fetchSpy).not.toHaveBeenCalled();
    // Where focus returns on closing (the Help button, as the menu item is hidden)
    // is Crystal Neuo's, judged by layout: checked in the real app, not here.
    dialogs.unmount();
    help.unmount();
  });

  it("opens from the native Help menu's event", async () => {
    const { dialogs, help } = await setup();
    handlers.get("halyard:changelog")!({});
    await flushPromises();
    expect(shown()).toBe(true);
    dialogs.unmount();
    help.unmount();
  });

  it("opens from Settings", async () => {
    const { dialogs, help } = await setup();
    const button = mount(ChangelogButton, { attachTo: document.body, global });
    await button.get('[data-testid="open-changelog"]').trigger("click");
    await flushPromises();
    expect(shown()).toBe(true);
    button.unmount();
    dialogs.unmount();
    help.unmount();
  });

  it("opens the built-in documentation, offered only when this build has it", async () => {
    const pick = async (w: ReturnType<typeof mount>, label: string) => {
      await w.get('[data-testid="help-menu"] button').trigger("click");
      await flushPromises();
      return [...document.body.querySelectorAll<HTMLElement>('[role="menuitem"]')].find((e) => e.textContent?.includes(label));
    };
    const { dialogs, help: menu } = await setup();
    (await pick(menu, "menu.docs"))!.click();
    expect(help.Open).toHaveBeenCalledOnce();
    menu.unmount();
    help.Available.mockResolvedValueOnce(false);
    const without = mount(HelpMenu, { attachTo: document.body, global });
    await flushPromises();
    expect(await pick(without, "menu.docs")).toBeUndefined();
    without.unmount();
    dialogs.unmount();
  });
});
