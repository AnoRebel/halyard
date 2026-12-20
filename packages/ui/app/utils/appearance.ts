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
import { BRANDS, BUILTIN_LOOKS, DEFAULT_LOOK } from "./looks.ts";

export const MODES: ThemePreference[] = ["system", "light", "dark", "high-contrast"];
export { DENSITIES, PLATFORMS };
export const TEXT_SIZES = [87.5, 100, 112.5, 125, 150]; // percent of the browser's size
const TEXT_KEY = "halyard.text-size";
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
    look: stored(STORAGE_KEYS.material) ? getMaterial(brandNames) : DEFAULT_LOOK,
    mode: getThemePreference(),
    density: getDensity(),
    platform: stored(STORAGE_KEYS.platform) ? getPlatform() : "auto",
    textSize: TEXT_SIZES.includes(size) ? size : 100,
  };
}

export function setLook(id: string) {
  if (BUILTIN_LOOKS.some((l) => l.id === id)) setMaterial(id);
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
 * brands), then the defaults it leaves unset: System mode, the Harbor look,
 * the detected platform; and the text size.
 */
export const PREPAINT = `${createPrePaintScript({ brands: brandNames })}(()=>{try{var d=document.documentElement;if(!d.dataset.theme)d.dataset.theme=matchMedia("(prefers-color-scheme: dark)").matches?"dark":"light";if(!d.dataset.material)d.dataset.material=${JSON.stringify(DEFAULT_LOOK)};if(!d.dataset.platform)d.dataset.platform=(${detectPlatform.toString()})();var t=Number(localStorage.getItem(${JSON.stringify(TEXT_KEY)}));if(${JSON.stringify(TEXT_SIZES)}.indexOf(t)>=0)d.style.fontSize=t+"%"}catch(e){}})();`;
