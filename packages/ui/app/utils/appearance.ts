// Appearance on Crystal Neuo's axes: attributes on <html>, stored by its
// runtime (look = data-material, mode = data-theme, density, platform), plus
// Halyard's text size (the root font size; Crystal Neuo's type is in rem).
import {
  DENSITIES,
  PLATFORMS,
  STORAGE_KEYS,
  createPrePaintScript,
  detectPlatform,
  getDensity,
  getMaterial,
  getPlatform,
  getThemePreference,
  setDensity,
  setMaterial,
  setPlatform,
  setTheme,
  type Density,
  type Platform,
  type ThemePreference,
} from "@crystal-neuo/tokens/runtime";
import { customLooks, isCustom, saveCustomLooks, type CustomLook } from "./custom-looks.ts";
import { BRANDS, BUILTIN_LOOKS, DEFAULT_LOOK } from "./looks.ts";

export const MODES: ThemePreference[] = ["system", "light", "dark", "high-contrast"];
export { DENSITIES, PLATFORMS };
export const TEXT_SIZES = [87.5, 100, 112.5, 125, 150]; // percent of the browser's size
const TEXT_KEY = "halyard.text-size";
const LOOK_CSS_KEY = "halyard.look-css"; // the active custom look's stylesheet, for the pre-paint script
const brandNames = BRANDS.map((b) => b.name);

export interface Appearance {
  look: string;
  mode: ThemePreference;
  density: Density;
  platform: Platform | "auto";
  textSize: number;
}

const stored = (key: string) => {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
};
const store = (key: string, value: string | null) => {
  try {
    if (value === null) localStorage.removeItem(key);
    else localStorage.setItem(key, value);
  } catch {
    /* storage blocked: the setting still applies to this page */
  }
};

export function readAppearance(): Appearance {
  const size = Number(stored(TEXT_KEY));
  return {
    look: stored(STORAGE_KEYS.material) ? getMaterial([...brandNames, ...customLooks().map((l) => l.id)]) : DEFAULT_LOOK,
    mode: getThemePreference(),
    density: getDensity(),
    platform: stored(STORAGE_KEYS.platform) ? getPlatform() : "auto",
    textSize: TEXT_SIZES.includes(size) ? size : 100,
  };
}

/** What changed in the user's looks, for a listener (the desktop app syncs them). */
export type LookChange = { kind: "save"; look: CustomLook } | { kind: "delete"; id: string } | { kind: "active"; id: string };
const listeners = new Set<(c: LookChange) => void>();
let muted = 0;
/** Calls fn for every change the user makes; returns the unsubscribe. */
export function onLookChange(fn: (c: LookChange) => void) {
  listeners.add(fn);
  return () => listeners.delete(fn);
}
const changed = (c: LookChange) => {
  if (!muted) for (const fn of listeners) fn(c);
};
/** Runs f without telling listeners (applying another device's changes). */
export function quietly<T>(f: () => T): T {
  muted++;
  try {
    return f();
  } finally {
    muted--;
  }
}

export function setLook(id: string) {
  const custom = isCustom(id) ? customLooks().find((l) => l.id === id) : undefined;
  if (!custom && !BUILTIN_LOOKS.some((l) => l.id === id)) return;
  store(LOOK_CSS_KEY, custom?.css ?? null);
  applyLookCss(custom?.css);
  setMaterial(id);
  changed({ kind: "active", id });
}

/** Add or replace a custom look; an active one is re-applied. */
export function saveLook(look: CustomLook) {
  const active = readAppearance().look === look.id;
  const list = customLooks();
  const i = list.findIndex((l) => l.id === look.id);
  if (i < 0) list.push(look);
  else list[i] = look;
  saveCustomLooks(list);
  quietly(() => active && setLook(look.id));
  changed({ kind: "save", look });
}

/** Remove a custom look; if it was active, the default look takes over. */
export function deleteLook(id: string) {
  const active = readAppearance().look === id;
  saveCustomLooks(customLooks().filter((l) => l.id !== id));
  changed({ kind: "delete", id });
  if (active) setLook(DEFAULT_LOOK);
}

/** The active custom look's stylesheet (none for a built-in). */
export function applyLookCss(css: string | undefined) {
  let el = document.getElementById("halyard-look");
  if (!css) return el?.remove();
  if (!el) {
    el = document.createElement("style");
    el.id = "halyard-look";
    document.head.appendChild(el);
  }
  el.textContent = css;
}
export const setMode = (mode: ThemePreference) => setTheme(mode);
export const setDensityPref = (density: Density) => setDensity(density);
export function setPlatformPref(platform: Platform | "auto") {
  if (platform !== "auto") return setPlatform(platform);
  store(STORAGE_KEYS.platform, null);
  document.documentElement.dataset.platform = detectPlatform();
}
export function setTextSize(size: number) {
  if (!TEXT_SIZES.includes(size)) return;
  store(TEXT_KEY, size === 100 ? null : String(size));
  document.documentElement.style.fontSize = size === 100 ? "" : `${size}%`;
}

/**
 * Before first paint: Crystal Neuo's stored settings (accepting Halyard's
 * brands), then the defaults it leaves unset: System mode, the default look,
 * the detected platform; and the text size.
 */
export const PREPAINT = `${createPrePaintScript({ brands: brandNames })}(()=>{try{var d=document.documentElement,m=localStorage.getItem(${JSON.stringify(STORAGE_KEYS.material)}),c=localStorage.getItem(${JSON.stringify(LOOK_CSS_KEY)});if(m&&c&&/^custom-[a-z0-9]+$/.test(m)){var s=document.createElement("style");s.id="halyard-look";s.textContent=c;document.head.appendChild(s);d.dataset.material=m}if(!d.dataset.theme)d.dataset.theme=matchMedia("(prefers-color-scheme: dark)").matches?"dark":"light";if(!d.dataset.material)d.dataset.material=${JSON.stringify(DEFAULT_LOOK)};if(!d.dataset.platform)d.dataset.platform=(${detectPlatform.toString()})();var t=Number(localStorage.getItem(${JSON.stringify(TEXT_KEY)}));if(${JSON.stringify(TEXT_SIZES)}.indexOf(t)>=0)d.style.fontSize=t+"%"}catch(e){}})();`;
