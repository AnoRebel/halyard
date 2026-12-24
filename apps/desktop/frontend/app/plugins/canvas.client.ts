import { Shell } from "#bindings/shell";
import { useDebounceFn, useMutationObserver, usePreferredDark } from "@vueuse/core";
import { watch } from "vue";
import { solidCanvasHex } from "../utils/canvas";

// Tell the shell the page background whenever the look changes (Appearance,
// or the system switching light and dark), so the window opens in that
// colour next time instead of flashing a fixed one before the page paints.
export default defineNuxtPlugin(async () => {
  // A window made translucent (WindowSettings): window.css lets the page
  // background show through. Awaited, so the first paint has it already.
  if (await Shell.Translucent().catch(() => false)) document.documentElement.dataset.window = "translucent";
  let last = "";
  const report = useDebounceFn(() => {
    const hex = solidCanvasHex();
    if (hex && hex !== last) {
      last = hex;
      Shell.SetCanvas(hex).catch(() => {}); // the next start just uses the old colour
    }
  }, 150); // after the look's transition settles
  useMutationObserver(document.documentElement, report, { attributes: true, attributeFilter: ["data-theme", "data-material", "data-density", "class", "style"] });
  watch(usePreferredDark(), report);
  report();
});
