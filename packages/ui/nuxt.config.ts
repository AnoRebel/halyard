// The interface the web and desktop apps share, as a Nuxt layer: an app
// that extends it can replace one component or composable without forking
// the rest. Nothing here may reach for a transport.
import tailwindcss from "@tailwindcss/vite";
import { fileURLToPath } from "node:url";
import { PREPAINT } from "./app/utils/appearance.ts";

// Relative paths in a layer's config resolve against the extending app.
const here = fileURLToPath(new URL(".", import.meta.url));

export default defineNuxtConfig({
  $meta: { name: "ui" },
  modules: ["nuxt-i18n-micro", "@vueuse/nuxt"],
  css: [`${here}app/assets/css/main.css`],
  // The look, before anything paints (utils/appearance.ts).
  app: { head: { script: [{ innerHTML: PREPAINT, tagPriority: "critical" }] } },
  vite: { plugins: [tailwindcss()] },
  alias: { "@halyard/types": fileURLToPath(new URL("../types/src", import.meta.url)) },
  i18n: {
    locales: [{ code: "en", iso: "en-US", dir: "ltr", displayName: "English" }],
    defaultLocale: "en",
    fallbackLocale: "en",
    missingWarn: true,
    // No locale in URLs: the desktop app has none; the choice is a cookie.
    strategy: "no_prefix",
    translationDir: "locales",
    disablePageLocales: true,
  },
  components: [{ path: `${here}app/components`, pathPrefix: false }],
});
