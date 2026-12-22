import { describe, expect, it } from "vitest";
import { clampFree, COLS, defaultState, freeToGrid, gridToFree, load, moveTo, nudge, order, pack, preset, resizeTo, settle, step, toFront, type Item, type PanelSize } from "../app/utils/layout";

const sizes: PanelSize[] = [
  { id: "send", w: 8, h: 6, minW: 4, minH: 4 },
  { id: "receive", w: 4, h: 6, minW: 3, minH: 4 },
  { id: "transfers", w: 12, h: 5, minW: 4, minH: 3 },
];

const overlapFree = (items: Item[]) =>
  items.every((a, i) => items.every((b, j) => i === j || a.x >= b.x + b.w || b.x >= a.x + a.w || a.y >= b.y + b.h || b.y >= a.y + a.h));
const at = (items: Item[], id: string) => items.find((i) => i.id === id)!;

describe("layout engine", () => {
  const std = preset("standard", sizes);

  it("standard preset packs send and receive side by side, transfers below", () => {
    expect(std).toEqual([
      { id: "send", x: 0, y: 0, w: 8, h: 6 },
      { id: "receive", x: 8, y: 0, w: 4, h: 6 },
      { id: "transfers", x: 0, y: 6, w: 12, h: 5 },
    ]);
  });

  it("presets leave out panels the app doesn't have", () => {
    expect(preset("power", sizes).map((i) => i.id)).toEqual(["send", "receive", "transfers"]);
    expect(preset("simple", sizes)).toEqual([{ id: "send", x: 0, y: 0, w: 12, h: 6 }]);
  });

  it("presets fill every row, even when a panel is missing or too wide to fit beside the others", () => {
    // the desktop app: no Files panel, and Devices (min 4) doesn't fit beside Send 6 + Receive 3
    const desk: PanelSize[] = [...sizes, { id: "devices", w: 12, h: 8, minW: 4, minH: 5 }];
    for (const name of ["simple", "standard", "power"] as const) {
      const rows = new Map<number, number>();
      for (const i of preset(name, desk)) rows.set(i.y, (rows.get(i.y) ?? 0) + i.w);
      expect([...rows.values()].every((w) => w === COLS), name).toBe(true);
    }
    expect(preset("power", desk)).toEqual([
      { id: "send", x: 0, y: 0, w: 6, h: 6 },
      { id: "receive", x: 6, y: 0, w: 6, h: 6 },
      { id: "devices", x: 0, y: 6, w: 4, h: 8 },
      { id: "transfers", x: 4, y: 6, w: 8, h: 5 },
    ]);
  });

  it("moving onto another panel pushes it out of the way, never overlapping", () => {
    const moved = moveTo(std, "transfers", 0, 0, sizes);
    expect(at(moved, "transfers")).toMatchObject({ x: 0, y: 0 });
    expect(at(moved, "send").y).toBe(5);
    expect(overlapFree(moved)).toBe(true);
  });

  it("a moved panel rises into a gap above it", () => {
    const moved = moveTo(std, "transfers", 0, 40, sizes);
    expect(at(moved, "transfers").y).toBe(6);
  });

  it("clamps to the columns and minimum sizes", () => {
    const moved = moveTo(std, "receive", 20, -3, sizes);
    expect(at(moved, "receive").x).toBe(COLS - 4);
    const small = resizeTo(std, "send", 1, 1, sizes);
    expect(at(small, "send")).toMatchObject({ w: 4, h: 4 });
    expect(overlapFree(small)).toBe(true);
  });

  it("keyboard steps: two right, then resize wider", () => {
    let l = moveTo(std, "receive", 0, 20, sizes); // receive to the bottom
    l = nudge(l, "receive", 1, 0, false, sizes);
    l = nudge(l, "receive", 1, 0, false, sizes);
    expect(at(l, "receive").x).toBe(2);
    l = nudge(l, "receive", 2, 1, true, sizes);
    expect(at(l, "receive")).toMatchObject({ w: 6, h: 7 });
    expect(overlapFree(l)).toBe(true);
  });

  it("narrow-screen steps swap neighbours in reading order", () => {
    expect(order(std)).toEqual(["send", "receive", "transfers"]);
    const l = step(std, "transfers", -1);
    expect(order(l)).toEqual(["send", "transfers", "receive"]);
    expect(overlapFree(l)).toBe(true);
    expect(step(std, "send", -1)).toEqual(std);
  });

  it("settle resolves any overlap", () => {
    const messy: Item[] = [
      { id: "a", x: 0, y: 3, w: 6, h: 2 },
      { id: "b", x: 2, y: 3, w: 6, h: 2 },
      { id: "c", x: 0, y: 9, w: 12, h: 1 },
    ];
    const s = settle(messy);
    expect(overlapFree(s)).toBe(true);
    expect(s.map((i) => i.y)).toEqual([0, 2, 4]);
  });

  it("pack adds a panel at the first free spot", () => {
    const l = pack([{ id: "x", w: 4, h: 2 }], preset("simple", sizes));
    expect(at(l, "x")).toEqual({ id: "x", x: 0, y: 6, w: 4, h: 2 });
  });

  it("free canvas: clamps to the width and brings to front", () => {
    expect(clampFree({ id: "a", x: 900, y: -5, w: 300, h: 50 }, 1000)).toEqual({ id: "a", x: 700, y: 0, w: 300, h: 120 });
    expect(toFront(std, "send").map((i) => i.id)).toEqual(["receive", "transfers", "send"]);
  });

  it("grid to free and back (Tidy) round-trips", () => {
    const px = gridToFree(std, 60, 40, 12);
    expect(at(px, "receive")).toEqual({ id: "receive", x: 576, y: 0, w: 276, h: 300 });
    expect(freeToGrid(px, 60, 40, 12, sizes)).toEqual(std);
  });

  it("load falls back on bad data and keeps only what it can trust", () => {
    const def = defaultState(sizes);
    for (const raw of [null, "", "{", "[]", '{"v":2,"grid":[]}', '{"v":1}']) expect(load(raw, sizes)).toEqual(def);
    const saved = JSON.stringify({
      v: 1,
      mode: "free",
      openTo: "nope",
      grid: [{ id: "transfers", x: 0, y: 0, w: 12, h: 5 }, { id: "transfers", x: 0, y: 9, w: 1, h: 1 }, { id: "ghost", x: 0, y: 0, w: 1, h: 1 }, { id: "send", x: "1" }],
      free: [{ id: "transfers", x: 10, y: 10, w: 400, h: 300 }, { id: "receive", x: 0, y: 0, w: 200, h: 200 }],
    });
    const s = load(saved, sizes);
    expect(s).toEqual({ v: 1, layout: "panels", mode: "free", openTo: "workspace", grid: [{ id: "transfers", x: 0, y: 0, w: 12, h: 5 }], free: [{ id: "transfers", x: 10, y: 10, w: 400, h: 300 }] });
    expect(load(JSON.stringify({ v: 1, grid: [], openTo: "send" }), sizes)).toMatchObject({ grid: [], openTo: "send", mode: "grid" });
  });

  it("drops saved items that aren't rectangles", () => {
    const grid = [null, 7, { id: 3, x: 0, y: 0, w: 1, h: 1 }, { id: "send", x: 0, y: 0, w: 4 }, { id: "receive", x: 0, y: 0, w: 4, h: "3" }, { id: "transfers", x: 0, y: 0, w: 12, h: 5, extra: 1 }];
    expect(load(JSON.stringify({ v: 1, grid }), sizes).grid.map((i) => i.id)).toEqual(["transfers"]);
  });

  it("keeps a known start layout and reads anything else as Panels", () => {
    for (const layout of ["hoist", "log", "station", "panels"]) expect(load(JSON.stringify({ v: 1, layout }), sizes).layout).toBe(layout);
    for (const layout of ["grid", 3, null, "Hoist"]) expect(load(JSON.stringify({ v: 1, layout }), sizes).layout).toBe("panels");
  });

  it("keeps the mode and first page saved before any layout, with the default grid", () => {
    expect(load(JSON.stringify({ v: 1, mode: "free", openTo: "receive" }), sizes)).toEqual({ ...defaultState(sizes), mode: "free", openTo: "receive" });
  });
});
