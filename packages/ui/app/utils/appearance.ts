// Appearance on Crystal Neuo's axes (attributes on <html>, stored by its
// runtime). Halyard's looks and text size come on top.
import { prePaintScript } from "@crystal-neuo/tokens/runtime";

/** Before first paint: the stored settings, and System mode when none is stored. */
export const PREPAINT = `${prePaintScript}(()=>{var d=document.documentElement;if(!d.dataset.theme)d.dataset.theme=matchMedia("(prefers-color-scheme: dark)").matches?"dark":"light"})();`;
