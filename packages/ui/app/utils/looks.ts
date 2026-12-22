// Halyard's built-in looks: Crystal Neuo brand materials (a base material
// plus colour role overrides), and the Crystal Neuo materials themselves.
// scripts/looks.ts turns BRANDS into app/assets/css/looks.css with Crystal
// Neuo's defineBrand, which fails below AA; tests/looks.test.ts keeps it current.
import type { BrandSpec } from "@crystal-neuo/tokens/brand";
import { MATERIALS } from "@crystal-neuo/tokens/runtime";

// High contrast light's dark side: white on black, every colour at AAA (7:1)
// on the darkest and the lightest surface (#000 to #1A1A1A).
const HC = {
  canvas: "#000000", surface: "#0A0A0A", "surface-2": "#111111", "surface-3": "#1A1A1A",
  ink: "#FFFFFF", "ink-2": "#E6E6E6", "ink-3": "#CCCCCC", line: "#FFFFFF", "line-strong": "#FFFFFF",
  accent: "#8AB4FF", "accent-strong": "#B3CEFF", "accent-text": "#8AB4FF", "on-accent": "#000000", focus: "#8AB4FF",
  success: "#7EE2A8", "success-text": "#7EE2A8", warning: "#FFD166", "warning-text": "#FFD166",
  danger: "#FF9A9A", "danger-text": "#FF9A9A", "on-state": "#000000",
};

export const BRANDS: (BrandSpec & { label: string })[] = [
  {
    // The default: signal-flag blue on quiet neutrals, matte (Folio), no glass.
    name: "halyard",
    label: "Halyard",
    extends: "folio",
    light: {
      canvas: "#F2F3F5", surface: "#FFFFFF", "surface-2": "#F7F8F9", "surface-3": "#EBEDF0", ink: "#14171C", "ink-2": "#4A515C",
      accent: "#0B3D91", "accent-strong": "#082E6E", "accent-text": "#0B3D91", "on-accent": "#FFFFFF", focus: "#0B3D91",
    },
    dark: {
      canvas: "#0E1014", surface: "#161A20", "surface-2": "#1C2128", "surface-3": "#252B33", ink: "#ECEEF1", "ink-2": "#A3ABB6",
      accent: "#82A8FF", "accent-strong": "#A3BFFF", "accent-text": "#A3BFFF", "on-accent": "#0A1430", focus: "#82A8FF",
    },
  },
  {
    name: "harbor",
    label: "Harbor",
    extends: "refraction",
    light: { accent: "#1F6FA8", "accent-strong": "#185A8A", "accent-text": "#1A649A", focus: "#1F6FA8" },
    dark: { accent: "#5AAAE6", "accent-strong": "#7BBDEC", "accent-text": "#7BBDEC", "on-accent": "#0B1520", focus: "#5AAAE6" },
  },
  {
    name: "kelp",
    label: "Kelp",
    extends: "folio",
    light: { accent: "#1E6B45", "accent-strong": "#17573A", "accent-text": "#1B6340", focus: "#1E6B45" },
    dark: { accent: "#5CC98E", "accent-strong": "#7DD6A5", "accent-text": "#7DD6A5", "on-accent": "#0B1A12", focus: "#5CC98E" },
  },
  {
    name: "ember",
    label: "Ember",
    extends: "bloom",
    light: { accent: "#B0480F", "accent-strong": "#8F3A0B", "accent-text": "#A3430E", focus: "#B0480F" },
    dark: { accent: "#F08A4B", "accent-strong": "#F4A574", "accent-text": "#F4A574", "on-accent": "#1A0D05", focus: "#F08A4B" },
  },
  {
    name: "dimmed",
    label: "Dimmed",
    extends: "refraction",
    light: { accent: "#1F6FA8", "accent-strong": "#185A8A", "accent-text": "#1A649A", focus: "#1F6FA8" },
    dark: {
      canvas: "#1C2128", surface: "#22272E", "surface-2": "#2D333B", "surface-3": "#373E47",
      ink: "#ADBAC7", "ink-2": "#9AA7B4", accent: "#539BF5", "accent-strong": "#6CB6FF", "accent-text": "#6CB6FF", "on-accent": "#0B1520", focus: "#539BF5",
    },
  },
  {
    name: "high-contrast-light",
    label: "High contrast light",
    extends: "refraction",
    light: {
      canvas: "#FFFFFF", surface: "#FFFFFF", "surface-2": "#F2F2F2", "surface-3": "#E6E6E6",
      ink: "#000000", "ink-2": "#1A1A1A", "ink-3": "#333333", line: "#000000", "line-strong": "#000000",
      accent: "#0B3D91", "accent-strong": "#072B66", "accent-text": "#0B3D91", "on-accent": "#FFFFFF", focus: "#0B3D91",
      success: "#0B5A2A", "success-text": "#0B5A2A", warning: "#5C3A00", "warning-text": "#5C3A00",
      danger: "#8B0000", "danger-strong": "#6B0000", "danger-text": "#8B0000", "on-state": "#FFFFFF",
    },
    dark: HC,
  },
];

export interface Look {
  id: string; // the data-material value
  label: string;
  base?: string; // a brand's material
  builtin: true;
}

const title = (m: string) => m[0]!.toUpperCase() + m.slice(1);
export const BUILTIN_LOOKS: Look[] = [
  ...BRANDS.map((b) => ({ id: b.name, label: b.label, base: b.extends, builtin: true as const })),
  ...MATERIALS.map((m) => ({ id: m, label: title(m), builtin: true as const })),
];
export const DEFAULT_LOOK = "halyard";
