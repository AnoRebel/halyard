import { flushPromises, mount } from "@vue/test-utils";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { Checkbox } from "@crystal-neuo/vue";
import LockSettings from "../app/components/LockSettings.vue";

const bg = vi.hoisted(() => ({ Lock: vi.fn(), SetLock: vi.fn() }));
vi.mock("#bindings/mobile", () => ({ Background: bg }));

const show = async () => {
  const w = mount(LockSettings, { global: { config: { globalProperties: { $t: (k: string) => k } } } });
  await flushPromises();
  return w;
};
type W = Awaited<ReturnType<typeof show>>;
const box = (w: W) => w.getComponent(Checkbox);
const press = async (w: W, want: boolean) => {
  box(w).vm.$emit("update:checked", want);
  await flushPromises();
};

beforeEach(() => {
  vi.clearAllMocks();
  bg.Lock.mockResolvedValue({ on: false, possible: true });
});

describe("the app lock", () => {
  it("shows what Android answered, not what was pressed", async () => {
    const w = await show();
    expect(box(w).props("checked")).toBe(false);
    bg.SetLock.mockResolvedValueOnce({ on: false, possible: true }); // cancelled
    await press(w, true);
    expect(box(w).props("checked")).toBe(false);
    expect(w.get('[data-testid="lock-refused"]').text()).toBe("desktop.lock.refused");
    bg.SetLock.mockResolvedValueOnce({ on: true, possible: true });
    await press(w, true);
    expect(box(w).props("checked")).toBe(true);
    expect(w.get('[data-testid="lock-refused"]').text()).toBe("");
    bg.SetLock.mockResolvedValueOnce({ on: true, possible: true }); // turning it off was cancelled
    await press(w, false);
    expect(bg.SetLock).toHaveBeenLastCalledWith(false);
    expect(box(w).props("checked")).toBe(true);
  });

  it("needs a phone with a screen lock, and looks again once there is one", async () => {
    bg.Lock.mockResolvedValue({ on: false, possible: false });
    const w = await show();
    expect(box(w).props("disabled")).toBe(true);
    bg.Lock.mockResolvedValue({ on: false, possible: true });
    await w.get('[data-testid="lock-again"]').trigger("click");
    await flushPromises();
    expect(box(w).props("disabled")).toBe(false);
    expect(w.find('[data-testid="lock-impossible"]').exists()).toBe(false);
  });

  it("says when it can't be read or changed", async () => {
    const w = await show();
    bg.SetLock.mockRejectedValueOnce(new Error("no answer"));
    await press(w, true);
    expect(w.find('[data-testid="lock-error"]').exists()).toBe(true);
    expect(w.get('[data-testid="lock-refused"]').text()).toBe("");
  });
});
