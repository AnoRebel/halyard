import { mount } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";
import { defineComponent, h, nextTick } from "vue";
import SettingsLayout from "../app/components/SettingsLayout.vue";
import { sectionOf } from "../app/utils/settings";

const icon = defineComponent({ render: () => h("svg") });
const item = (id: string) => ({ id, label: id.toUpperCase(), icon });
const groups = [{ id: "x", label: "X", items: [item("one"), item("two")] }, { id: "y", label: "Y", items: [item("bad")] }];
const slots = {
  one: () => h("p", { "data-testid": "one" }, "first"),
  two: () => h("p", { "data-testid": "two" }, "second"),
  bad: () => h(defineComponent({ setup: () => () => { throw new Error("broken"); } })),
};
const make = (section: string) => mount(SettingsLayout, { props: { groups, section, "onUpdate:section": (s: string) => w.setProps({ section: s }) }, slots });
let w: ReturnType<typeof make>;

describe("Settings layout", () => {
  it("shows one section, marks it in the list, and opens another", async () => {
    w = make("one");
    expect(w.find('[data-testid="one"]').exists()).toBe(true);
    expect(w.find('[data-testid="two"]').exists()).toBe(false);
    expect(w.get('[data-testid="settings-one"]').attributes("aria-current")).toBe("page");
    await w.get('[data-testid="settings-two"]').trigger("click");
    expect(w.find('[data-testid="one"]').exists()).toBe(false);
    expect(w.find('[data-testid="two"]').exists()).toBe(true);
    expect(w.get("h2").text()).toBe("TWO");
    expect(w.findAll("[aria-current]")).toHaveLength(1);
  });

  it("opens the first section for an unknown one", () => {
    w = make("nope");
    expect(w.find('[data-testid="one"]').exists()).toBe(true);
  });

  it("a section that fails keeps the list, and the next one works", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    w = make("bad");
    await nextTick();
    expect(w.find('[data-testid="error-boundary"]').exists()).toBe(true);
    await w.get('[data-testid="settings-one"]').trigger("click");
    expect(w.find('[data-testid="error-boundary"]').exists()).toBe(false);
    expect(w.find('[data-testid="one"]').exists()).toBe(true);
  });
});

describe("sectionOf", () => {
  const ids = ["general", "updates"];
  it("reads the hash, follows moved sections, and ignores the rest", () => {
    expect(sectionOf("#updates", ids)).toBe("updates");
    expect(sectionOf("#startup", ids, { startup: "general" })).toBe("general");
    for (const h of ["", "#nope", "#constructor", "#__proto__"]) expect(sectionOf(h, ids, { startup: "general" })).toBeUndefined();
  });
});
