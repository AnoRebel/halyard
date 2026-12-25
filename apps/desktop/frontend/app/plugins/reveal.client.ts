import { Service as Quick } from "#bindings/quick";
import { Shell } from "#bindings/shell";
import { useTimeoutFn } from "@vueuse/core";

// The window starts hidden; show it once the page has painted, so its first,
// unpainted frame never flashes on screen (the shell shows it anyway after a
// few seconds if this never runs).
export default defineNuxtPlugin((nuxtApp) => {
  nuxtApp.hook("app:mounted", () => {
    // Not requestAnimationFrame: a hidden window gets none. Styles and the
    // mounted page are in place by now; the short wait lets layout settle.
    const quick = location.pathname.startsWith("/quick"); // its own window
    useTimeoutFn(() => (quick ? Quick.Ready() : Shell.Painted()).catch(() => {}), 50);
  });
});
