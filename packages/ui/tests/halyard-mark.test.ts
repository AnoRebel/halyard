import { mount } from "@vue/test-utils";
import { describe, expect, it } from "vitest";
import HalyardMark from "../app/components/HalyardMark.vue";

describe("the mark", () => {
  it("hoists its sails once per start, and rocks only while something moves", async () => {
    const first = mount(HalyardMark);
    expect(first.classes()).toContain("is-hoisting");
    const next = mount(HalyardMark, { props: { moving: false } }); // another page
    expect(next.classes()).toEqual(["mark"]);
    await next.setProps({ moving: true });
    expect(next.classes()).toContain("is-moving");
  });
});
