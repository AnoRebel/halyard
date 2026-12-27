// Takes the start screen (spa-loading-template.html) away once the first page
// is there: the sail finishes going up, then the page fades in behind it.
import { leaveSplash } from "../utils/splash";

export default defineNuxtPlugin((nuxt) => {
  const splash = document.getElementById("halyard-splash");
  if (!splash) return;
  // Nuxt would drop it at once; without the id it leaves it to us. (Moving it
  // elsewhere would start its animation again.)
  splash.parentElement?.removeAttribute("id");
  nuxt.hook("app:suspense:resolve", () => leaveSplash(splash));
});
