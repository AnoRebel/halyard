import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

// Settings → Workspace → "Open to" must offer every panel of the start page,
// Devices included: both lists are written out, so they are compared here.
const page = (p: string) => readFileSync(join(process.cwd(), "app/pages", p), "utf8");

describe("Open to", () => {
  it("offers exactly the start page's panels", () => {
    const start = [...page("index.vue").matchAll(/\{ id: "([a-z]+)", title:/g)].map((m) => m[1]);
    const line = page("settings.vue").split("\n").find((l) => l.startsWith("const panels = "))!;
    const offered = [...line.matchAll(/"([a-z]+)"/g)].map((m) => m[1]).filter((id) => start.includes(id));
    expect(start).toContain("devices");
    expect(new Set(offered)).toEqual(new Set(start));
  });
});
