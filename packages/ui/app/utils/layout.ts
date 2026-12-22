// The workspace's layout engine: pure functions over panel rectangles, used
// alike by pointer dragging and the keyboard. Grid items are in cells (12
// columns, rows of a fixed height); free items are in pixels.
import * as v from "valibot";

export const COLS = 12;

export interface Item {
  id: string;
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface PanelSize {
  id: string;
  w: number; // default width, columns
  h: number; // default height, rows
  minW: number;
  minH: number;
}

export type Mode = "grid" | "free";

const overlaps = (a: Item, b: Item) => a.id !== b.id && a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
const hits = (a: Item, placed: Item[]) => placed.some((b) => overlaps(a, b));
const byPosition = (a: Item, b: Item) => a.y - b.y || a.x - b.x;

/** clampGrid keeps an item inside the columns and at least its minimum size. */
export function clampGrid(it: Item, size?: PanelSize): Item {
  const minW = Math.min(size?.minW ?? 1, COLS);
  const minH = size?.minH ?? 1;
  const w = Math.max(minW, Math.min(COLS, Math.round(it.w)));
  const h = Math.max(minH, Math.round(it.h));
  const x = Math.max(0, Math.min(COLS - w, Math.round(it.x)));
  return { id: it.id, x, y: Math.max(0, Math.round(it.y)), w, h };
}

/**
 * settle places `fixed` (if given) where it is, then every other item in
 * reading order: each rises as far as it can without passing through a
 * placed item, then drops below anything it overlaps. Last, `fixed` rises
 * into any gap above it. No two items overlap afterwards.
 */
export function settle(items: Item[], fixed?: string): Item[] {
  const placed: Item[] = [];
  const pinned = items.find((i) => i.id === fixed);
  if (pinned) placed.push({ ...pinned });
  for (const it of items.filter((i) => i.id !== fixed).sort(byPosition)) {
    const o = { ...it };
    while (o.y > 0 && !hits({ ...o, y: o.y - 1 }, placed)) o.y--;
    while (hits(o, placed)) o.y++;
    placed.push(o);
  }
  if (pinned) {
    const p = placed[0]!;
    const rest = placed.slice(1);
    while (p.y > 0 && !hits({ ...p, y: p.y - 1 }, rest)) p.y--;
  }
  return items.map((i) => placed.find((p) => p.id === i.id)!);
}

/** moveTo puts one grid item at (x, y); the others make room. */
export function moveTo(items: Item[], id: string, x: number, y: number, sizes: PanelSize[] = []): Item[] {
  return settle(
    items.map((i) => (i.id === id ? clampGrid({ ...i, x, y }, sizes.find((s) => s.id === id)) : i)),
    id,
  );
}

/** resizeTo gives one grid item a new size; the others make room. */
export function resizeTo(items: Item[], id: string, w: number, h: number, sizes: PanelSize[] = []): Item[] {
  return settle(
    items.map((i) => (i.id === id ? clampGrid({ ...i, w, h }, sizes.find((s) => s.id === id)) : i)),
    id,
  );
}

/** nudge is the keyboard: move by (dx, dy) cells, or resize when `resize`. */
export function nudge(items: Item[], id: string, dx: number, dy: number, resize: boolean, sizes: PanelSize[] = []): Item[] {
  const it = items.find((i) => i.id === id);
  if (!it) return items;
  return resize ? resizeTo(items, id, it.w + dx, it.h + dy, sizes) : moveTo(items, id, it.x + dx, it.y + dy, sizes);
}

/** pack places panels in order at the first free spot, row by row. */
export function pack(panels: { id: string; w: number; h: number }[], into: Item[] = []): Item[] {
  const placed = [...into];
  for (const p of panels) {
    const w = Math.min(COLS, p.w);
    for (let y = 0; ; y++) {
      const x = [...Array(COLS - w + 1).keys()].find((x) => !hits({ id: p.id, x, y, w, h: p.h }, placed));
      if (x !== undefined) {
        placed.push({ id: p.id, x, y, w, h: p.h });
        break;
      }
    }
  }
  return placed;
}

/** order is the reading order, used for one-column layouts and screen readers. */
export const order = (items: Item[]) => [...items].sort(byPosition).map((i) => i.id);

/** step swaps an item with its neighbour in reading order (narrow screens). */
export function step(items: Item[], id: string, by: -1 | 1): Item[] {
  const ids = order(items);
  const at = ids.indexOf(id);
  const other = ids[at + by];
  if (at < 0 || !other) return items;
  const a = items.find((i) => i.id === id)!;
  const b = items.find((i) => i.id === other)!;
  const swapped = items.map((i) => (i.id === id ? { ...i, x: b.x, y: b.y } : i.id === other ? { ...i, x: a.x, y: a.y } : i));
  return settle(swapped, id);
}

// --- free canvas (pixels) ---

/** clampFree keeps a free item inside a canvas `width` wide and its minimum size. */
export function clampFree(it: Item, width: number, min = { w: 160, h: 120 }): Item {
  const w = Math.max(min.w, Math.min(width, Math.round(it.w)));
  const h = Math.max(min.h, Math.round(it.h));
  return { id: it.id, x: Math.max(0, Math.min(width - w, Math.round(it.x))), y: Math.max(0, Math.round(it.y)), w, h };
}

/** toFront draws an item last, so it is on top. */
export const toFront = (items: Item[], id: string) => [...items.filter((i) => i.id !== id), ...items.filter((i) => i.id === id)];

/** gridToFree converts cells to pixels (to start a free layout from the grid, or to Tidy back). */
export function gridToFree(items: Item[], colW: number, rowH: number, gap: number): Item[] {
  return items.map((i) => ({ id: i.id, x: i.x * (colW + gap), y: i.y * (rowH + gap), w: i.w * colW + (i.w - 1) * gap, h: i.h * rowH + (i.h - 1) * gap }));
}

/** freeToGrid snaps pixels to the nearest cells and settles (Tidy). */
export function freeToGrid(items: Item[], colW: number, rowH: number, gap: number, sizes: PanelSize[] = []): Item[] {
  const cells = [...items]
    .sort(byPosition)
    .map((i) =>
      clampGrid(
        { id: i.id, x: i.x / (colW + gap), y: i.y / (rowH + gap), w: (i.w + gap) / (colW + gap), h: (i.h + gap) / (rowH + gap) },
        sizes.find((s) => s.id === i.id),
      ),
    );
  return settle(cells);
}

// --- presets and saved state ---

export type Preset = "simple" | "standard" | "power";

/** The panels of each preset, in order, with their widths; unavailable ones are left out. */
const PRESETS: Record<Preset, { id: string; w: number }[]> = {
  simple: [{ id: "send", w: 12 }],
  standard: [
    { id: "send", w: 8 },
    { id: "receive", w: 4 },
    { id: "transfers", w: 12 },
  ],
  power: [
    { id: "send", w: 6 },
    { id: "receive", w: 3 },
    { id: "devices", w: 3 },
    { id: "transfers", w: 7 },
    { id: "files", w: 5 },
  ],
};

export function preset(name: Preset, sizes: PanelSize[]): Item[] {
  const panels = PRESETS[name].flatMap((p) => {
    const s = sizes.find((s) => s.id === p.id);
    return s ? [{ id: p.id, w: Math.max(s.minW, p.w), h: s.h }] : [];
  });
  return settle(pack(fillRows(panels)).map((i) => clampGrid(i, sizes.find((s) => s.id === i.id))));
}

/**
 * fillRows widens the last panel of each row to the full width, so a preset
 * leaves no gap when an app lacks one of its panels or a panel's minimum width
 * pushes it to the next row.
 */
function fillRows<P extends { w: number }>(panels: P[]): P[] {
  const out = panels.map((p) => ({ ...p, w: Math.min(COLS, p.w) }));
  let used = 0;
  out.forEach((p, i) => {
    if (used + p.w > COLS) {
      out[i - 1]!.w += COLS - used; // the previous row ends here
      used = 0;
    }
    used += p.w;
  });
  if (out.length) out[out.length - 1]!.w += COLS - used;
  return out;
}

/** The start page's layouts: Panels is the arrangeable workspace; the others are fixed arrangements. */
export const START_LAYOUTS = ["panels", "hoist", "log", "station"] as const;
export type StartLayout = (typeof START_LAYOUTS)[number];
const isStartLayout = (l: unknown): l is StartLayout => START_LAYOUTS.includes(l as StartLayout);

export interface WorkspaceState {
  v: 1;
  layout: StartLayout;
  mode: Mode;
  grid: Item[]; // the visible panels; the rest are under Add panel
  free: Item[]; // free-canvas positions for visible panels (may be partial)
  openTo: string; // "workspace" or a panel id
}

export const defaultState = (sizes: PanelSize[]): WorkspaceState => ({ v: 1, layout: "panels", mode: "grid", grid: preset("standard", sizes), free: [], openTo: "workspace" });

const Num = v.pipe(v.number(), v.finite());
const ItemSchema = v.looseObject({ id: v.string(), x: Num, y: Num, w: Num, h: Num });
const isItem = (i: unknown): i is Item => v.is(ItemSchema, i);

/**
 * load reads saved state for the panels this app has. Anything it can't
 * trust (bad JSON, wrong version, unknown panels, duplicates) is dropped or
 * replaced by the default; it never throws.
 */
export function load(raw: string | null, sizes: PanelSize[]): WorkspaceState {
  const fallback = defaultState(sizes);
  if (!raw) return fallback;
  let s: Partial<WorkspaceState>;
  try {
    s = JSON.parse(raw);
  } catch {
    return fallback;
  }
  if (!s || s.v !== 1) return fallback;
  // Settings can save the mode and first page before any layout exists: the default grid then.
  if (!Array.isArray(s.grid)) s.grid = fallback.grid;
  const known = new Set(sizes.map((p) => p.id));
  const seen = new Set<string>();
  const keep = (list: unknown) =>
    (Array.isArray(list) ? list : []).filter((i): i is Item => isItem(i) && known.has(i.id) && !seen.has(i.id) && (seen.add(i.id), true));
  const grid = settle(keep(s.grid).map((i) => clampGrid(i, sizes.find((p) => p.id === i.id))));
  seen.clear();
  const visible = new Set(grid.map((i) => i.id));
  const free = keep(s.free).filter((i) => visible.has(i.id));
  const openTo = s.openTo === "workspace" || (typeof s.openTo === "string" && known.has(s.openTo)) ? s.openTo : "workspace";
  return { v: 1, layout: isStartLayout(s.layout) ? s.layout : "panels", mode: s.mode === "free" ? "free" : "grid", grid, free, openTo };
}
