import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { missingKeys, type Messages } from "./locales";

const dir = join(import.meta.dirname, "../locales");
const load = (f: string) => JSON.parse(readFileSync(join(dir, f), "utf8")) as Messages;

describe("locale parity", () => {
  it("finds missing and extra keys", () => {
    const en = { a: "A", b: { c: "C", d: "D" } };
    expect(missingKeys(en, { a: "A", b: { c: "C", d: "D" } })).toEqual([]);
    expect(missingKeys(en, { a: "A", b: { c: "C" } })).toEqual(["b.d"]);
    expect(missingKeys(en, { a: "A", b: "flat" })).toEqual(["b"]);
    expect(missingKeys({ a: "A", b: { c: "C" } }, en)).toEqual([]); // extra keys show up the other way round
  });

  const en = load("en.json");
  for (const f of readdirSync(dir).filter((f) => f.endsWith(".json") && f !== "en.json")) {
    it(`${f} has exactly the keys of en.json`, () => {
      const other = load(f);
      expect({ missing: missingKeys(en, other), extra: missingKeys(other, en) }).toEqual({ missing: [], extra: [] });
    });
  }

  it("no em or en dashes in any app's visible strings", () => {
    const root = join(import.meta.dirname, "../../..");
    const files = [join(dir, "en.json"), join(root, "apps/web/locales/en.json"), join(root, "apps/desktop/frontend/locales/en.json")];
    const strings = (m: unknown): string[] => (typeof m === "string" ? [m] : m && typeof m === "object" ? Object.values(m).flatMap(strings) : []);
    const bad = files.flatMap((f) => strings(JSON.parse(readFileSync(f, "utf8"))).filter((v) => /[\u2013\u2014]/.test(v)).map((v) => `${f}: ${v}`));
    expect(bad).toEqual([]);
  });

  it("every key used in the apps exists in en.json", () => {
    const root = join(import.meta.dirname, "../../..");
    const walk = (d: string): string[] =>
      readdirSync(d, { withFileTypes: true }).flatMap((e) =>
        e.name === "node_modules" || e.name.startsWith(".") ? [] : e.isDirectory() ? walk(join(d, e.name)) : /\.(vue|ts)$/.test(e.name) ? [join(d, e.name)] : [],
      );
    const keys = (dirs: string[]) => {
      const used = new Set<string>();
      for (const f of dirs.flatMap(walk)) {
        const src = readFileSync(f, "utf8");
        for (const m of src.matchAll(/\$t\(\s*["'`]([a-zA-Z0-9_.]+)["'`]/g)) used.add(m[1]!);
        // $t(`desktop.send.mode.${m}`): at least the group it picks from exists.
        for (const m of src.matchAll(/\$t\(\s*`([a-zA-Z0-9_.]+)\.\$\{/g)) used.add(m[1]!);
      }
      return [...used];
    };
    const has = (k: string, ...dicts: Messages[]) => dicts.some((d) => k.split(".").reduce<unknown>((o, p) => (o as Messages | undefined)?.[p], d) !== undefined);
    expect(keys([join(root, "apps/web/app"), join(root, "packages/ui/app")]).filter((k) => !has(k, en))).toEqual([]);
    // The desktop app has its own messages on top of the shared ones.
    const desktop = JSON.parse(readFileSync(join(root, "apps/desktop/frontend/locales/en.json"), "utf8")) as Messages;
    expect(keys([join(root, "apps/desktop/frontend/app")]).filter((k) => !has(k, en, desktop))).toEqual([]);
  });
});
