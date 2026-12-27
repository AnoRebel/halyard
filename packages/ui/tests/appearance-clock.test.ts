import { beforeEach, describe, expect, it } from "vitest";
import { nextTick } from "vue";
import { mount } from "@vue/test-utils";
import AppearanceSettings from "../app/components/AppearanceSettings.vue";
import { clockSetting, resolveClock } from "../app/utils/dates";
import { saveLook } from "../app/utils/appearance";
import { duplicate } from "../app/utils/custom-looks";
import { splashSetting } from "../app/utils/splash";

const t = (k: string, p?: Record<string, string>) => (p ? `${k} ${Object.values(p).join(" ")}` : k);
const mountIt = () => mount(AppearanceSettings, { global: { config: { globalProperties: { $t: t } as never }, stubs: { LookEditor: true } } });

beforeEach(() => {
  localStorage.clear();
  clockSetting.value = "system";
  splashSetting.value = true;
});

describe("Appearance → start screen", () => {
  it("shows by default; turned off, it's kept the way the start screen's own script reads it", async () => {
    const box = mountIt().get('input[data-testid="splash"], [data-testid="splash"] input');
    expect((box.element as HTMLInputElement).checked).toBe(true);
    await box.setValue(false);
    await nextTick();
    expect(localStorage.getItem("halyard.splash")).toBe("false");
  });
});

describe("Appearance → Time format", () => {
  it("follows the system by default, and the example shows a time in that clock", () => {
    const w = mountIt();
    expect((w.get('[data-testid="clock"] input[value="system"]').element as HTMLInputElement).checked).toBe(true);
    const re = resolveClock() === "12h" ? / \d{1,2}:\d{2} (AM|PM)$/ : / \d{2}:\d{2}$/;
    expect(w.get('[data-testid="clock-example"]').text()).toMatch(re);
  });
  it("12- and 24-hour: the example changes and the choice is kept", async () => {
    const w = mountIt();
    await w.get('[data-testid="clock"] input[value="12h"]').setValue(true);
    expect(w.get('[data-testid="clock-example"]').text()).toMatch(/ \d{1,2}:\d{2} (AM|PM)$/);
    await w.get('[data-testid="clock"] input[value="24h"]').setValue(true);
    expect(w.get('[data-testid="clock-example"]').text()).toMatch(/ \d{2}:\d{2}$/);
    await nextTick();
    expect(JSON.parse(localStorage.getItem("halyard.clock")!)).toBe("24h");
  });
});

describe("Appearance → looks", () => {
  it("each opening of the look editor starts fresh, even for the same look", async () => {
    // A saved custom look: opening it edits that look itself (same id each time).
    saveLook({ ...duplicate("refraction", "Mine"), css: "" });
    const w = mountIt();
    const first = w.get('[data-testid^="look-view-custom-"]');
    await first.trigger("click");
    const a = w.findComponent({ name: "LookEditor" }).vm;
    w.findComponent({ name: "LookEditor" }).vm.$emit("update:open", false); // closed without saving
    await nextTick();
    await first.trigger("click");
    const b = w.findComponent({ name: "LookEditor" }).vm;
    expect(b).not.toBe(a);
  });
});
