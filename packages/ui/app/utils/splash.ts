import * as v from "valibot";
import { useCheckedStorage } from "./stored";

/** Whether the start screen shows; spa-loading-template.html reads the same key before anything else loads. */
export const splashSetting = useCheckedStorage("halyard.splash", v.boolean(), true);

export async function leaveSplash(splash: HTMLElement) {
  if (!splash.isConnected || splash.dataset.leaving) return;
  splash.dataset.leaving = "";
  const still = splash.classList.contains("is-skipped") || matchMedia("(prefers-reduced-motion: reduce)").matches;
  if (!still) {
    const hoisting = splash.getAnimations({ subtree: true }).filter((a) => /^splash-(hoist|rise)$/.test((a as CSSAnimation).animationName));
    await Promise.allSettled(hoisting.map((a) => a.finished));
    splash.classList.add("is-leaving");
    await splash.animate({ opacity: [1, 0] }, { duration: 220, easing: "ease-out", fill: "forwards" }).finished.catch(() => {});
  }
  splash.remove();
}
