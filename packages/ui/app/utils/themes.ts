import { CRYSTAL_THEMES } from "./crystal-themes.ts";

// Themes: colour palettes (light, dark, or both: both follows the OS), radius,
// text size, font, and density, applied as --hy-* CSS variables that the
// Tailwind tokens in assets/css/main.css read. Built-ins are read-only; custom
// themes live on the device. The active theme's CSS is also stored so an
// inline script can apply it before the first paint (PREPAINT).

export const COLOR_KEYS = ["background", "surface", "text", "muted", "border", "accent", "accentText", "success", "warning", "danger"] as const;
export type ColorKey = (typeof COLOR_KEYS)[number];
export type Palette = Record<ColorKey, string>; // #rrggbb

export const FONTS = {
  system: 'system-ui, -apple-system, "Segoe UI", Roboto, "Noto Sans", sans-serif',
  humanist: 'Seravek, "Gill Sans Nova", Ubuntu, Calibri, "DejaVu Sans", source-sans-pro, sans-serif',
  rounded: 'ui-rounded, "Hiragino Maru Gothic ProN", Quicksand, Comfortaa, Manjari, "Arial Rounded MT", Calibri, sans-serif',
  serif: 'Charter, "Bitstream Charter", "Sitka Text", Cambria, ui-serif, serif',
  mono: 'ui-monospace, "Cascadia Code", "Source Code Pro", Menlo, Consolas, "DejaVu Sans Mono", monospace',
} as const;
export type Font = keyof typeof FONTS;

export interface Theme {
  id: string;
  name: string;
  builtin?: boolean;
  light?: Palette;
  dark?: Palette;
  radius: number; // rem, the medium corner radius
  textSize: number; // px, the root font size
  font: Font;
  density: "compact" | "comfortable";
  fontFamily?: string; // a material's own face; choosing a font clears it
  material?: string; // a Crystal Neuo material, when based on one
  contrast?: "AA" | "AAA"; // the level a built-in promises
}

const base = { radius: 0.5, textSize: 16, font: "system" as Font, density: "comfortable" as const };

const lightDefault: Palette = {
  background: "#ffffff", surface: "#f3f5f7", text: "#111418", muted: "#4a5560", border: "#c3ccd5",
  accent: "#1f6fa8", accentText: "#ffffff", success: "#1a7f37", warning: "#9a6700", danger: "#cf222e",
};
const darkDefault: Palette = {
  background: "#0b1520", surface: "#132130", text: "#e6edf3", muted: "#9eabb8", border: "#2f4254",
  accent: "#5aaae6", accentText: "#0b1520", success: "#3fb950", warning: "#d29922", danger: "#f85149",
};
const accent = (p: Palette, accent: string, accentText: string): Palette => ({ ...p, accent, accentText });

export const BUILTIN_THEMES: Theme[] = [
  { id: "system", name: "System", light: lightDefault, dark: darkDefault },
  { id: "light", name: "Light", light: lightDefault },
  { id: "dark", name: "Dark", dark: darkDefault },
  {
    id: "high-contrast-light", name: "High contrast light", contrast: "AAA",
    light: { background: "#ffffff", surface: "#ffffff", text: "#000000", muted: "#2b2b2b", border: "#000000", accent: "#003c96", accentText: "#ffffff", success: "#005a1e", warning: "#6b4000", danger: "#9e0000" },
  },
  {
    id: "high-contrast-dark", name: "High contrast dark", contrast: "AAA",
    dark: { background: "#000000", surface: "#000000", text: "#ffffff", muted: "#dadada", border: "#ffffff", accent: "#9fd0ff", accentText: "#000000", success: "#8ef0a0", warning: "#ffd36b", danger: "#ffa3a3" },
  },
  {
    id: "dimmed", name: "Dimmed",
    dark: { background: "#1c2128", surface: "#22272e", text: "#c5d1de", muted: "#9aa7b4", border: "#444c56", accent: "#6cb6ff", accentText: "#1c2128", success: "#57ab5a", warning: "#c69026", danger: "#e5534b" },
  },
  { id: "harbor", name: "Harbor", light: lightDefault, dark: darkDefault },
  { id: "kelp", name: "Kelp", light: accent(lightDefault, "#17704e", "#ffffff"), dark: accent(darkDefault, "#3dd68c", "#0b1520") },
  { id: "ember", name: "Ember", light: accent(lightDefault, "#a8420a", "#ffffff"), dark: accent(darkDefault, "#ff8f52", "#1a0e08") },
].map((t) => ({ ...base, ...t, builtin: true }) as Theme).concat(CRYSTAL_THEMES);

// WCAG 2.2 contrast ratio of two #rrggbb colours.
function luminance(hex: string): number {
  const c = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * c[0]! + 0.7152 * c[1]! + 0.0722 * c[2]!;
}
export function contrast(a: string, b: string): number {
  const [x, y] = [luminance(a), luminance(b)].sort((p, q) => q - p);
  return (x! + 0.05) / (y! + 0.05);
}

// Text pairs need 4.5:1 (AA) or 7:1 (AAA); status colours mark borders and icons, 3:1.
const TEXT_PAIRS: [ColorKey, ColorKey][] = [["text", "background"], ["text", "surface"], ["muted", "background"], ["muted", "surface"], ["accentText", "accent"], ["accent", "background"]];
const UI_PAIRS: [ColorKey, ColorKey][] = [["success", "background"], ["warning", "background"], ["danger", "background"]];

export interface ContrastIssue {
  scheme: "light" | "dark";
  pair: [ColorKey, ColorKey];
  ratio: number;
  needed: number;
}
export function contrastIssues(t: Theme, level: "AA" | "AAA" = t.contrast ?? "AA"): ContrastIssue[] {
  const out: ContrastIssue[] = [];
  for (const scheme of ["light", "dark"] as const) {
    const p = t[scheme];
    if (!p) continue;
    for (const [pairs, needed] of [[TEXT_PAIRS, level === "AAA" ? 7 : 4.5], [UI_PAIRS, 3]] as const)
      for (const pair of pairs) {
        const ratio = contrast(p[pair[0]], p[pair[1]]);
        if (ratio < needed) out.push({ scheme, pair, ratio: Math.round(ratio * 100) / 100, needed });
      }
  }
  return out;
}

const kebab = (k: string) => k.replace(/[A-Z]/g, (c) => "-" + c.toLowerCase());
const vars = (p: Palette) => COLOR_KEYS.map((k) => `--hy-${kebab(k)}:${p[k]};`).join("");

/** The CSS that applies t (html:root outranks the stylesheet's defaults). */
export function themeCss(t: Theme): string {
  const common = `--hy-radius:${t.radius}rem;--hy-text-size:${t.textSize}px;--hy-font:${t.fontFamily ?? FONTS[t.font]};--hy-spacing:${t.density === "compact" ? 0.2 : 0.25}rem;`;
  if (t.light && t.dark) return `html:root{color-scheme:light dark;${common}${vars(t.light)}}@media (prefers-color-scheme: dark){html:root{${vars(t.dark)}}}`;
  const p = (t.light ?? t.dark)!;
  return `html:root{color-scheme:${t.light ? "light" : "dark"};${common}${vars(p)}}`;
}

const ACTIVE = "halyard.theme";
const CUSTOM = "halyard.themes";
const CSS = "halyard.theme-css";

/** Applies the stored theme (System when none) before the first paint; inline it in <head>. */
export const PREPAINT = `(function(){var c;try{c=localStorage.getItem("${CSS}")}catch(e){}var s=document.createElement("style");s.id="halyard-theme";s.textContent=c||${JSON.stringify(themeCss(BUILTIN_THEMES[0]!))};document.head.appendChild(s)})()`;

export function customThemes(): Theme[] {
  try {
    return JSON.parse(localStorage.getItem(CUSTOM) ?? "[]");
  } catch {
    return [];
  }
}
export const saveCustomThemes = (list: Theme[]) => localStorage.setItem(CUSTOM, JSON.stringify(list));
export const allThemes = () => [...BUILTIN_THEMES, ...customThemes()];
export const activeThemeId = () => localStorage.getItem(ACTIVE) ?? "system";
export const activeTheme = () => allThemes().find((t) => t.id === activeThemeId()) ?? BUILTIN_THEMES[0]!;

/** Makes t the active theme: applies it now and remembers it (and its CSS, for PREPAINT). */
export function applyTheme(t: Theme) {
  const css = themeCss(t);
  let el = document.getElementById("halyard-theme");
  if (!el) {
    el = document.createElement("style");
    el.id = "halyard-theme";
    document.head.appendChild(el);
  }
  el.textContent = css;
  document.documentElement.dataset.halyardTheme = t.id;
  syncMaterial(t);
  localStorage.setItem(ACTIVE, t.id);
  localStorage.setItem(CSS, css);
}

// A Crystal Neuo theme also loads Crystal Neuo's stylesheet, which the app
// serves as a static file at MATERIAL_CSS (not bundled, so nothing prefetches
// or precaches it). Only then: it
// styles html and body too, so it is removed again on switching away) and
// sets the data-material and data-theme (light or dark, following the OS
// when the theme has both) attributes it reads.
export const MATERIAL_CSS = "/themes/crystal-neuo.css";
let stopScheme: (() => void) | undefined;

function syncMaterial(t: Theme) {
  const html = document.documentElement;
  stopScheme?.();
  stopScheme = undefined;
  if (!t.material) {
    document.getElementById("halyard-material")?.remove();
    delete html.dataset.material;
    delete html.dataset.theme;
    return;
  }
  html.dataset.material = t.material;
  const q = matchMedia("(prefers-color-scheme: dark)");
  const set = () => (html.dataset.theme = t.light && t.dark ? (q.matches ? "dark" : "light") : t.light ? "light" : "dark");
  set();
  q.addEventListener("change", set);
  stopScheme = () => q.removeEventListener("change", set);
  if (document.getElementById("halyard-material")) return;
  const link = document.createElement("link");
  link.id = "halyard-material";
  link.rel = "stylesheet";
  link.href = MATERIAL_CSS;
  document.head.appendChild(link);
}
