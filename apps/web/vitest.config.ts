import vue from "@vitejs/plugin-vue";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

// Library tests run in node; a component test opts into happy-dom with a
// `// @vitest-environment happy-dom` line. "#imports" is a small stub of
// Nuxt's auto-imports, so components under test import explicitly.
export default defineConfig({
  plugins: [vue()],
  resolve: {
    alias: {
      "#imports": fileURLToPath(new URL("./tests/stubs/imports.ts", import.meta.url)),
      "~": fileURLToPath(new URL("./app", import.meta.url)),
    },
  },
  test: { include: ["tests/**/*.test.ts"], setupFiles: ["../../packages/ui/tests/vue-warnings.ts"], environment: "node" },
});
