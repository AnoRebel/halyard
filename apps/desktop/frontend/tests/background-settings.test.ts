import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import BackgroundSettings from "../app/components/BackgroundSettings.vue";

const bg = vi.hoisted(() => ({ Allowed: vi.fn(), Ask: vi.fn(), OpenSettings: vi.fn() }));
vi.mock("#bindings/mobile", () => ({ Background: bg }));

const show = async (hint = false) => {
  const w = mount(BackgroundSettings, { props: { hint }, global: { config: { globalProperties: { $t: (k: string) => k } } } });
  await flushPromises();
  return w;
};
const has = (w: Awaited<ReturnType<typeof show>>, id: string) => w.find(`[data-testid="${id}"]`).exists();

beforeEach(() => {
  vi.clearAllMocks();
  localStorage.clear();
  bg.Allowed.mockResolvedValue(false);
});

describe("running in the background", () => {
  it("asks Android, and shows the answer once the window is back in front", async () => {
    const w = await show();
    await w.get('[data-testid="background-allow"]').trigger("click");
    expect(bg.Ask).toHaveBeenCalled();
    bg.Allowed.mockResolvedValue(true);
    window.dispatchEvent(new Event("blur"));
    await flushPromises();
    window.dispatchEvent(new Event("focus"));
    await flushPromises();
    expect(has(w, "background-allowed")).toBe(true);
    expect(has(w, "background-allow")).toBe(false);
    await w.get('[data-testid="background-phone"]').trigger("click");
    expect(bg.OpenSettings).toHaveBeenCalled();
  });

  it("the hint goes away for good when dismissed, and isn't there once allowed", async () => {
    let w = await show(true);
    await w.get('[data-testid="background-dismiss"]').trigger("click");
    expect(has(w, "background-settings")).toBe(false);
    w = await show(true);
    expect(has(w, "background-settings")).toBe(false);
    localStorage.clear();
    bg.Allowed.mockResolvedValue(true);
    expect(has(await show(true), "background-settings")).toBe(false);
  });
});
