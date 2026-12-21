import { readFileSync } from "node:fs";
import { beforeEach, describe, expect, it } from "vitest";
import { looksCss } from "../scripts/looks";
import { PREPAINT, readAppearance, setDensityPref, setLook, setMode, setPlatformPref, setTextSize } from "../app/utils/appearance";
import { BUILTIN_LOOKS } from "../app/utils/looks";

const html = document.documentElement;
const darkOS = (on: boolean) => (globalThis.matchMedia = ((q: string) => ({ matches: on && q.includes("dark"), addEventListener() {}, removeEventListener() {} })) as unknown as typeof matchMedia);

beforeEach(() => {
  localStorage.clear();
  for (const k of Object.keys(html.dataset)) delete html.dataset[k];
  html.style.fontSize = "";
  darkOS(false);
});

describe("appearance", () => {
  it("defaults: Harbor, System, comfortable, detected platform, 100%", () => {
    expect(readAppearance()).toEqual({ look: "halyard", mode: "system", density: "comfortable", platform: "auto", textSize: 100 });
  });

  it("each setting applies at once and is remembered", () => {
    setLook("kelp");
    setMode("dark");
    setDensityPref("compact");
    setPlatformPref("macos");
    setTextSize(125);
    expect([html.dataset.material, html.dataset.theme, html.dataset.density, html.dataset.platform, html.style.fontSize]).toEqual(["kelp", "dark", "compact", "macos", "125%"]);
    expect(readAppearance()).toEqual({ look: "kelp", mode: "dark", density: "compact", platform: "macos", textSize: 125 });
    setPlatformPref("auto");
    setTextSize(100);
    expect(readAppearance()).toMatchObject({ platform: "auto", textSize: 100 });
    expect(html.dataset.platform).toBe("web"); // happy-dom's user agent
    expect(html.style.fontSize).toBe("");
  });

  it("ignores unknown looks and sizes", () => {
    setLook("nope");
    setTextSize(300);
    expect(readAppearance()).toMatchObject({ look: "halyard", textSize: 100 });
  });
});

describe("pre-paint script", () => {
  const run = () => new Function(PREPAINT)();

  it("applies stored settings, Halyard's brands included", () => {
    setLook("ember");
    setMode("high-contrast");
    setTextSize(150);
    for (const k of Object.keys(html.dataset)) delete html.dataset[k];
    html.style.fontSize = "";
    run();
    expect([html.dataset.material, html.dataset.theme, html.style.fontSize]).toEqual(["ember", "high-contrast", "150%"]);
  });

  it("fills in the defaults, following the OS scheme", () => {
    darkOS(true);
    run();
    expect([html.dataset.material, html.dataset.theme, html.dataset.platform, html.style.fontSize]).toEqual(["halyard", "dark", "web", ""]);
  });

  it("ignores hand-edited values", () => {
    localStorage.setItem("crystal-neuo:material", "nope");
    localStorage.setItem("halyard.text-size", "9000");
    run();
    expect([html.dataset.material, html.style.fontSize]).toEqual(["halyard", ""]);
  });
});

describe("built-in looks", () => {
  it("pass Crystal Neuo's gates, High contrast light at AAA in light, and the generated CSS is current", () => {
    const { css, warnings } = looksCss(); // defineBrand throws below AA
    expect(warnings["high-contrast-light"]!.filter((w) => w.includes("/light]"))).toEqual([]);
    expect(readFileSync("app/assets/css/looks.css", "utf8")).toBe(css);
  });

  it("list the brands first, then the six materials", () => {
    expect(BUILTIN_LOOKS.map((l) => l.id)).toEqual(["halyard", "harbor", "kelp", "ember", "dimmed", "high-contrast-light", "refraction", "tactile", "signal", "folio", "bloom", "hybrid"]);
  });
});
