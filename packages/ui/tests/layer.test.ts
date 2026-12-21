import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

// Web and desktop share one component source: this layer. Nuxt lets an app's
// own component shadow a layer component of the same name, which would fork
// it silently, so neither app may define one.
const root = join(__dirname, "../../..");
const names = (dir: string) => readdirSync(join(root, dir), { recursive: true }).map(String).filter((f) => f.endsWith(".vue")).map((f) => f.split("/").pop());
const apps = { web: "apps/web/", desktop: "apps/desktop/frontend/" };

describe("shared UI layer", () => {
  const shared = names("packages/ui/app/components/");

  it.each(Object.entries(apps))("%s extends it", (_, dir) => {
    expect(readFileSync(join(root, dir, "nuxt.config.ts"), "utf8")).toMatch(/extends:\s*\[\s*"(\.\.\/)+packages\/ui"\s*\]/);
  });

  it.each(Object.entries(apps))("%s does not shadow a shared component", (_, dir) => {
    expect(names(`${dir}app/components/`).filter((n) => shared.includes(n))).toEqual([]);
  });
});
