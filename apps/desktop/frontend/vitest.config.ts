import vue from "@vitejs/plugin-vue";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url));

// Component tests run outside Nuxt: "#imports" is a small stub (tests/stubs),
// and tests mock the Wails bindings and runtime they use.
export default defineConfig({
  plugins: [vue()],
  resolve: {
    alias: {
      "#imports": here("./tests/stubs/imports.ts"),
      "#components": here("./tests/stubs/components.ts"),
      "#bindings": here("./bindings/github.com/AnoRebel/halyard/apps/desktop/internal"),
    },
  },
  test: { include: ["tests/**/*.test.ts"], setupFiles: ["../../../packages/ui/tests/vue-warnings.ts"], environment: "happy-dom" },
});
