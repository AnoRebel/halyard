import { mount } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";
import HalyardMark from "../app/components/HalyardMark.vue";
import { leaveSplash } from "../app/utils/splash";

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

describe("the start screen", () => {
  const splash = (reduce: boolean) => {
    globalThis.matchMedia = (() => ({ matches: reduce })) as unknown as typeof matchMedia;
    const el = document.createElement("div");
    document.body.append(el);
    return el;
  };

  it("lets the sail finish going up, then fades and goes", async () => {
    const el = splash(false);
    let hoisted = () => {};
    const hoist = { animationName: "splash-hoist", finished: new Promise<void>((ok) => (hoisted = ok)) };
    const rock = { animationName: "splash-rock", finished: new Promise(() => {}) }; // never ends: not waited for
    el.getAnimations = () => [hoist, rock] as unknown as Animation[];
    const fade = vi.fn(() => ({ finished: Promise.resolve() }));
    el.animate = fade as unknown as typeof el.animate;
    const left = leaveSplash(el);
    await Promise.resolve();
    expect(fade).not.toHaveBeenCalled();
    hoisted();
    await left;
    expect(fade).toHaveBeenCalledOnce();
    expect(el.isConnected).toBe(false);
  });

  it("goes at once for people who asked for less motion, and on a reload", async () => {
    const still = splash(true);
    await leaveSplash(still);
    expect(still.isConnected).toBe(false);
    const again = splash(false);
    again.className = "is-skipped";
    await leaveSplash(again);
    expect(again.isConnected).toBe(false);
  });
});
