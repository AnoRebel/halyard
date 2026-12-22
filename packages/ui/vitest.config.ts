import vue from "@vitejs/plugin-vue";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

// "#imports" is a small stub of Nuxt's auto-imports, so components under
// test import explicitly.
export default defineConfig({
  plugins: [vue()],
  resolve: { alias: { "#imports": fileURLToPath(new URL("./tests/stubs/imports.ts", import.meta.url)) } },
  test: { include: ["tests/**/*.test.ts"], setupFiles: ["./tests/vue-warnings.ts"], environment: "happy-dom" },
});
