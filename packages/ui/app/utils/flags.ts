// International Code of Signals flags, drawn on a 30x20 field. A halyard is
// the line that hoists them, so Halyard uses them as its visual language:
// numeral pennants spell one-shot codes, and a pair of letter flags tells
// devices apart at a glance. Flag colours are fixed (they are the flags'),
// not theme tokens. The geometry is simplified for small sizes.
//
// Shapes are [element, attributes] so components render them without v-html.

export type Shape = ["rect" | "circle" | "path" | "polygon", Record<string, string | number>];
export interface FlagDef {
  pennant?: true;
  shapes: Shape[];
}

const R = "#C8102E", B = "#0B3D91", Y = "#F2C200", K = "#1A1A1A", W = "#F4F4F0";
const rect = (x: number, y: number, width: number, height: number, fill: string): Shape => ["rect", { x, y, width, height, fill }];
const field = (fill: string) => rect(0, 0, 30, 20, fill);
const saltire = (bg: string, fg: string): Shape[] => [field(bg), ["path", { d: "M0 0L30 20M30 0L0 20", stroke: fg, "stroke-width": 4 }]];
const cross = (bg: string, fg: string): Shape[] => [field(bg), rect(12.5, 0, 5, 20, fg), rect(0, 7.5, 30, 5, fg)];
const quarters = (a: string, b: string): Shape[] => [rect(0, 0, 15, 10, a), rect(15, 0, 15, 10, b), rect(0, 10, 15, 10, b), rect(15, 10, 15, 10, a)];

/** Letter flags used for device marks: rectangular and distinct at 16px. */
export const LETTERS: Record<string, FlagDef> = {
  C: { shapes: [B, W, R, W, B].map((c, i) => rect(0, i * 4, 30, 4, c)) },
  D: { shapes: [field(Y), rect(0, 5, 30, 10, B)] },
  E: { shapes: [rect(0, 0, 30, 10, B), rect(0, 10, 30, 10, R)] },
  F: { shapes: [field(W), ["polygon", { points: "15,0 30,10 15,20 0,10", fill: R }]] },
  G: { shapes: [Y, B, Y, B, Y, B].map((c, i) => rect(i * 5, 0, 5, 20, c)) },
  H: { shapes: [rect(0, 0, 15, 20, W), rect(15, 0, 15, 20, R)] },
  I: { shapes: [field(Y), ["circle", { cx: 15, cy: 10, r: 5, fill: K }]] },
  J: { shapes: [field(B), rect(0, 6.5, 30, 7, W)] },
  K: { shapes: [rect(0, 0, 15, 20, Y), rect(15, 0, 15, 20, B)] },
  L: { shapes: quarters(Y, K) },
  M: { shapes: saltire(B, W) },
  N: { shapes: [field(W), ...[0, 1, 2, 3].flatMap((r) => [0, 1, 2, 3].filter((c) => (r + c) % 2 === 0).map((c) => rect(c * 7.5, r * 5, 7.5, 5, B)))] },
  P: { shapes: [field(B), rect(10, 6.5, 10, 7, W)] },
  R: { shapes: cross(R, Y) },
  S: { shapes: [field(W), rect(10, 6.5, 10, 7, B)] },
  T: { shapes: [rect(0, 0, 10, 20, R), rect(10, 0, 10, 20, W), rect(20, 0, 10, 20, B)] },
  U: { shapes: quarters(R, W) },
  V: { shapes: saltire(W, R) },
  W: { shapes: [field(B), rect(4, 3, 22, 14, W), rect(10, 7, 10, 6, R)] },
  X: { shapes: cross(W, B) },
};

/** Numeral pennants 0 to 9, for codes. Drawn inside the pennant outline. */
export const NUMERALS: Record<string, FlagDef> = {
  "0": { pennant: true, shapes: [rect(0, 0, 10, 20, Y), rect(10, 0, 10, 20, R), rect(20, 0, 10, 20, Y)] },
  "1": { pennant: true, shapes: [field(W), ["circle", { cx: 9, cy: 10, r: 4, fill: R }]] },
  "2": { pennant: true, shapes: [field(B), ["circle", { cx: 9, cy: 10, r: 4, fill: W }]] },
  "3": { pennant: true, shapes: [rect(0, 0, 10, 20, R), rect(10, 0, 10, 20, W), rect(20, 0, 10, 20, B)] },
  "4": { pennant: true, shapes: [field(R), rect(6, 0, 4, 20, W), rect(0, 8, 30, 4, W)] },
  "5": { pennant: true, shapes: [rect(0, 0, 12, 20, Y), rect(12, 0, 18, 20, B)] },
  "6": { pennant: true, shapes: [rect(0, 0, 30, 10, K), rect(0, 10, 30, 10, W)] },
  "7": { pennant: true, shapes: [rect(0, 0, 30, 10, Y), rect(0, 10, 30, 10, R)] },
  "8": { pennant: true, shapes: [field(W), rect(6, 0, 4, 20, R), rect(0, 8, 30, 4, R)] },
  "9": { pennant: true, shapes: [rect(0, 0, 15, 10, W), rect(15, 0, 15, 10, K), rect(0, 10, 15, 10, R), rect(15, 10, 15, 10, Y)] },
};

export const PENNANT = "M0 0L30 7L30 13L0 20Z";
export const flagDef = (code: string): FlagDef | undefined => LETTERS[code] ?? NUMERALS[code];

/** FNV-1a, 32 bit: stable across runs and platforms. */
function hash(s: string): number {
  let h = 0x811c9dc5;
  for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 0x01000193) >>> 0;
  return h;
}

/**
 * Two different letter flags derived from a device ID: the same ID always
 * gives the same pair, so a device looks the same everywhere it appears.
 * 380 pairs: for telling devices apart, not for verifying keys.
 */
export function deviceFlags(id: string): [string, string] {
  const keys = Object.keys(LETTERS);
  const h = hash(id);
  const first = h % keys.length;
  const second = (first + 1 + (Math.floor(h / keys.length) % (keys.length - 1))) % keys.length;
  return [keys[first]!, keys[second]!];
}

/** A code split into its digit groups, e.g. "17-4821-7703" → [["1","7"],["4","8","2","1"],["7","7","0","3"]]. */
export const codeGroups = (code: string): string[][] => code.split("-").filter(Boolean).map((g) => [...g].filter((c) => c in NUMERALS));
