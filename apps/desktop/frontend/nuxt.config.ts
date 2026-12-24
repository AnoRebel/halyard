import { fileURLToPath } from "node:url";

const here = fileURLToPath(new URL(".", import.meta.url));

export default defineNuxtConfig({
  compatibilityDate: "2026-12-20",
  extends: ["../../../packages/ui"],
  future: { compatibilityVersion: 5 },
  // No server: Wails serves the generated files from inside the binary.
  ssr: false,
  modules: ["@nuxt/eslint"],
  // nuxt-i18n-micro's server code imports from #imports (as in apps/web).
  experimental: { nitroAutoImports: true },
  // main.go embeds frontend/dist; Nuxt's default .output/public would leave
  // the binary with an empty page.
  nitro: { output: { publicDir: `${here}dist` } },
  css: ["~/assets/css/window.css"],
  app: { head: { htmlAttrs: { lang: "en" }, title: "Halyard" } },
  // The TypeScript `wails3 generate bindings` writes, nested by Go import path.
  alias: { "#bindings": `${here}bindings/github.com/AnoRebel/halyard/apps/desktop/internal` },
  // The port `wails3 dev` points the webview at.
  devServer: { port: Number(process.env.WAILS_VITE_PORT ?? 9245) },
  vite: { server: { strictPort: true } },
  eslint: { config: { stylistic: false } },
});
