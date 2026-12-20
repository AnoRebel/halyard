import { beforeEach, describe, expect, it } from "vitest";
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
    expect(document.documentElement.dataset.theme).toBe("kelp");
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
