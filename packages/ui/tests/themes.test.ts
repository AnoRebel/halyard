import { readFileSync } from "node:fs";
import { beforeEach, describe, expect, it } from "vitest";
import { generated } from "../scripts/crystal-themes";
import { BUILTIN_THEMES, PREPAINT, activeTheme, applyTheme, contrast, contrastIssues, saveCustomThemes, themeCss, type Theme } from "../app/utils/themes";

const byId = (id: string) => BUILTIN_THEMES.find((t) => t.id === id)!;

beforeEach(() => {
  localStorage.clear();
  document.head.innerHTML = "";
});

describe("contrast", () => {
  it("matches known WCAG ratios", () => {
    expect(contrast("#000000", "#ffffff")).toBeCloseTo(21, 5);
    expect(contrast("#ffffff", "#ffffff")).toBe(1);
    expect(contrast("#777777", "#ffffff")).toBeCloseTo(4.48, 2); // the classic just-fails-AA grey
    expect(contrast("#767676", "#ffffff")).toBeCloseTo(4.54, 2); // and the one that passes
  });

  it("every built-in meets its level (AA, high contrast AAA)", () => {
    for (const t of BUILTIN_THEMES) expect(contrastIssues(t), t.id).toEqual([]);
    expect(byId("high-contrast-light").contrast).toBe("AAA");
    expect(byId("high-contrast-dark").contrast).toBe("AAA");
  });

  it("reports the failing pair and its ratio", () => {
    const t: Theme = { ...byId("light"), id: "x", builtin: false, light: { ...byId("light").light!, muted: "#aaaaaa" } };
    const issues = contrastIssues(t);
    expect(issues.map((i) => i.pair.join("/"))).toEqual(["muted/background", "muted/surface"]);
    expect(issues[0]!.ratio).toBeLessThan(4.5);
  });
});

describe("applying", () => {
  it("System follows the OS: light by default, dark under prefers-color-scheme", () => {
    const css = themeCss(byId("system"));
    expect(css).toContain("color-scheme:light dark");
    expect(css).toMatch(/^html:root\{[^}]*--hy-background:#ffffff;/);
    expect(css).toMatch(/@media \(prefers-color-scheme: dark\)\{html:root\{[^}]*--hy-background:#0b1520;/);
  });

  it("a one-scheme theme fixes the scheme, and carries radius, text size, font, density", () => {
    const css = themeCss({ ...byId("dark"), radius: 1, textSize: 18, font: "mono", density: "compact" });
    expect(css).toContain("color-scheme:dark");
    expect(css).not.toContain("@media");
    for (const s of ["--hy-radius:1rem", "--hy-text-size:18px", "--hy-font:ui-monospace", "--hy-spacing:0.2rem"]) expect(css).toContain(s);
  });

  it("applies now, and is remembered with its CSS for the pre-paint script", () => {
    applyTheme(byId("kelp"));
    expect(document.getElementById("halyard-theme")!.textContent).toBe(themeCss(byId("kelp")));
    expect(document.documentElement.dataset.halyardTheme).toBe("kelp");
    expect(activeTheme().id).toBe("kelp");
    document.head.innerHTML = ""; // a reload
    new Function(PREPAINT)();
    expect(document.getElementById("halyard-theme")!.textContent).toBe(themeCss(byId("kelp")));
  });

  it("the pre-paint script falls back to System, and an unknown theme to System", () => {
    new Function(PREPAINT)();
    expect(document.getElementById("halyard-theme")!.textContent).toBe(themeCss(byId("system")));
    localStorage.setItem("halyard.theme", "deleted-one");
    expect(activeTheme().id).toBe("system");
  });

  it("finds custom themes", () => {
    const mine: Theme = { ...byId("ember"), id: "mine", name: "Mine", builtin: false };
    saveCustomThemes([mine]);
    applyTheme(mine);
    expect(activeTheme()).toEqual(mine);
  });
});

describe("Crystal Neuo", () => {
  const dark = (on: boolean) => {
    const listeners = new Set<() => void>();
    const q = { matches: on, addEventListener: (_: string, f: () => void) => listeners.add(f), removeEventListener: (_: string, f: () => void) => listeners.delete(f) };
    globalThis.matchMedia = (() => q) as unknown as typeof matchMedia;
    return (to: boolean) => {
      q.matches = to;
      listeners.forEach((f) => f());
    };
  };

  it("maps every material, light and dark, and the generated file is current", () => {
    const crystal = BUILTIN_THEMES.filter((t) => t.material);
    expect(crystal.map((t) => t.material)).toEqual(["refraction", "tactile", "signal", "folio", "bloom", "hybrid"]);
    for (const t of crystal) {
      expect(t.light && t.dark, t.id).toBeTruthy();
      for (const p of [t.light!, t.dark!]) for (const v of Object.values(p)) expect(v, t.id).toMatch(/^#[0-9a-f]{6}$/i);
      expect(t.fontFamily, t.id).toBeTruthy();
    }
    expect(byId("crystal-hybrid").light!.border).toBe("#11131A"); // hybrid: refraction plus ink edges
    expect(readFileSync("app/utils/crystal-themes.ts", "utf8")).toBe(generated());
  });

  it("sets its attributes (following the OS), loads its stylesheet, and removes both when switching away", () => {
    const setDark = dark(false);
    applyTheme(byId("crystal-tactile"));
    const html = document.documentElement;
    expect(html.dataset.material).toBe("tactile");
    expect(html.dataset.theme).toBe("light");
    setDark(true);
    expect(html.dataset.theme).toBe("dark");
    expect((document.getElementById("halyard-material") as HTMLLinkElement).getAttribute("href")).toBe("/themes/crystal-neuo.css");
    expect(themeCss(byId("crystal-tactile"))).toContain("--hy-font:\"Geist\"");
    applyTheme(byId("kelp"));
    expect(document.getElementById("halyard-material")).toBeNull();
    expect(html.dataset.material).toBeUndefined();
    expect(html.dataset.theme).toBeUndefined();
    setDark(false); // the old listener is gone
    expect(html.dataset.theme).toBeUndefined();
  });
});
