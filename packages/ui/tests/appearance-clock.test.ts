import { beforeEach, describe, expect, it } from "vitest";
import { nextTick } from "vue";
import { mount } from "@vue/test-utils";
import AppearanceSettings from "../app/components/AppearanceSettings.vue";
import { clockSetting, resolveClock } from "../app/utils/dates";

const t = (k: string, p?: Record<string, string>) => (p ? `${k} ${Object.values(p).join(" ")}` : k);
const mountIt = () => mount(AppearanceSettings, { global: { config: { globalProperties: { $t: t } as never }, stubs: { LookEditor: true } } });

beforeEach(() => {
  localStorage.clear();
  clockSetting.value = "system";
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
