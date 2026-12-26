import { flushPromises, mount } from "@vue/test-utils";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import FolderAccess from "../app/components/FolderAccess.vue";
import { chooseFolder } from "../app/composables/useFolder";

const bg = vi.hoisted(() => ({ FilesAllowed: vi.fn(), AskFiles: vi.fn() }));
const core = vi.hoisted(() => ({ ChooseFolder: vi.fn() }));
vi.mock("#bindings/mobile", () => ({ Background: bg }));
vi.mock("#bindings/core", () => ({ Service: core }));
const agent = (a: string) => vi.spyOn(navigator, "userAgent", "get").mockReturnValue(a);
const get = (id: string) => document.querySelector<HTMLElement>(`[data-testid="${id}"]`);
const show = () => mount(FolderAccess, { attachTo: document.body, global: { config: { globalProperties: { $t: (k: string) => k } } } });
let w: ReturnType<typeof show>;

beforeEach(() => {
  vi.clearAllMocks();
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  agent("Mozilla/5.0 (Linux; Android 11)");
  bg.FilesAllowed.mockResolvedValue(false);
  bg.AskFiles.mockResolvedValue(undefined);
  core.ChooseFolder.mockResolvedValue("/storage/emulated/0/Pictures");
  w = show();
});
afterEach(() => {
  w.unmount();
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("choosing a folder", () => {
  it("on Android explains first, and goes on once access is given", async () => {
    const chosen = chooseFolder("");
    await flushPromises();
    get("folder-allow")!.click();
    await flushPromises();
    expect(bg.AskFiles).toHaveBeenCalled();
    expect(core.ChooseFolder).not.toHaveBeenCalled();
    bg.FilesAllowed.mockResolvedValue(true);
    vi.advanceTimersByTime(1000);
    expect(await chosen).toBe("/storage/emulated/0/Pictures");
  });

  it("chooses nothing when access is refused", async () => {
    const chosen = chooseFolder("");
    await flushPromises();
    get("folder-later")!.click();
    expect(await chosen).toBe("");
    expect(core.ChooseFolder).not.toHaveBeenCalled();
  });

  it("says why a cloud folder can't be used", async () => {
    bg.FilesAllowed.mockResolvedValue(true);
    core.ChooseFolder.mockRejectedValue(new Error("this folder isn't stored on the phone"));
    expect(await chooseFolder("")).toBe("");
    await flushPromises();
    expect(document.body.textContent).toContain("desktop.folder.failedText");
  });

  it("on a computer only opens the dialog, and closing it is no error", async () => {
    agent("Mozilla/5.0 (X11; Linux x86_64)");
    core.ChooseFolder.mockRejectedValue(new Error("cancelled"));
    expect(await chooseFolder("/home/u")).toBe("");
    await flushPromises();
    expect(bg.FilesAllowed).not.toHaveBeenCalled();
    expect(document.body.textContent).not.toContain("desktop.folder.failedText");
  });
});
