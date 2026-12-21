import { Shell } from "#bindings/shell";
import { canvasHex } from "../utils/canvas";

// Tell the shell the page background whenever the look changes (Appearance,
// or the system switching light and dark), so the window opens in that
// colour next time instead of flashing a fixed one before the page paints.
export default defineNuxtPlugin(() => {
  let last = "";
  let timer: ReturnType<typeof setTimeout> | undefined;
  const report = () => {
    clearTimeout(timer);
    timer = setTimeout(() => {
      const hex = canvasHex();
      if (hex && hex !== last) {
        last = hex;
        Shell.SetCanvas(hex).catch(() => {}); // the next start just uses the old colour
      }
    }, 150); // after the look's transition settles
  };
  new MutationObserver(report).observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme", "data-material", "data-density", "class", "style"] });
  matchMedia("(prefers-color-scheme: dark)").addEventListener("change", report);
  report();
});
