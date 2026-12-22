export default defineNuxtConfig({
  compatibilityDate: "2026-12-20",
  extends: ["../../packages/ui"],
  future: { compatibilityVersion: 5 },
  // A static single-page app: halyard-server embeds the generated files.
  ssr: false,
  modules: ["@vite-pwa/nuxt", "@nuxt/eslint"],
  // nuxt-i18n-micro's server code imports from #imports, which
  // compatibility version 5 turns off; drop once the module stops.
  experimental: { nitroAutoImports: true },
  app: {
    head: {
      htmlAttrs: { lang: "en" },
      title: "Halyard",
      // Linked here, not by the module's component: without SSR that
      // renders too late for browsers deciding whether to offer install.
      link: [
        { rel: "manifest", href: "/manifest.webmanifest" },
        { rel: "icon", href: "/favicon.ico", sizes: "32x32" },
        { rel: "icon", href: "/favicon.svg", type: "image/svg+xml" },
        { rel: "apple-touch-icon", href: "/apple-touch-icon.png" },
      ],
      meta: [{ name: "description", content: "Encrypted, resumable transfers between devices and browsers." }],
    },
  },
  pwa: {
    registerType: "prompt", // the changelog modal asks before an update
    manifest: {
      name: "Halyard",
      short_name: "Halyard",
      description: "Encrypted, resumable transfers between devices and browsers.",
      theme_color: "#1f6fa8",
      background_color: "#0b1520",
      display: "standalone",
      icons: [
        { src: "/icon-192.png", sizes: "192x192", type: "image/png" },
        { src: "/icon-512.png", sizes: "512x512", type: "image/png" },
        // Launchers crop maskable icons to a circle; this one keeps the mark inside it.
        { src: "/icon-maskable-512.png", sizes: "512x512", type: "image/png", purpose: "maskable" },
      ],
    },
    generateSW: {
      globPatterns: ["**/*.{js,css,html,svg,png,ico,woff2,json}"],
      navigateFallback: "/",
      // nuxt-i18n-micro asks for translations with ?v=<hash>; without this the
      // precached copies never match and offline pages show raw keys.
      ignoreURLParametersMatching: [/^v$/, /^utm_/, /^fbclid$/],
      // The docs are a separate site: not the app's fallback page, and cached
      // as they are read (Help can also save all of them, see lib/offline-docs.ts).
      navigateFallbackDenylist: [/^\/docs(\/|$)/, /^\/v1\//],
      runtimeCaching: [
        {
          urlPattern: ({ url }) => url.pathname.startsWith("/docs/"),
          handler: "StaleWhileRevalidate",
          options: { cacheName: "halyard-docs" },
        },
        {
          // The QR reader and zstd: too big to download for every visitor, so
          // kept once used (file names carry their hash, so never stale).
          urlPattern: ({ url }) => url.pathname.startsWith("/_nuxt/") && url.pathname.endsWith(".wasm"),
          handler: "CacheFirst",
          options: { cacheName: "halyard-wasm", expiration: { maxEntries: 8 } },
        },
      ],
    },
    // A tab left open checks for a new build hourly; an update is shown before it applies.
    client: { installPrompt: true, periodicSyncForUpdates: 3600 },
  },
  eslint: { config: { stylistic: false } },
});
