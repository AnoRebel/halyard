import { describe, expect, it } from "vitest";
import { chosen, fileRows, fileTree, tickOf, toggle, type FileNode } from "../app/utils/choose-files";

const files = [
  { index: 1, path: "trip/notes10.pdf", size: 10 },
  { index: 2, path: "trip/notes2.pdf", size: 20 },
  { index: 3, path: "trip/photos.zip", size: 1000, zip: true },
  { index: 5, path: "trip/day/map.png", size: 5 },
  { index: 6, path: "trip/old.txt", size: 7, saved: true },
];
const zip = [
  { index: 0, path: "a.jpg", size: 100 },
  { index: 1, path: "2026/b.jpg", size: 200, locked: true },
  { index: 2, path: "../evil", size: 1, refused: "name" },
];
const tree = () => fileTree(files, new Map([[3, zip]]));
const find = (nodes: FileNode[], key: string): FileNode => {
  for (const n of nodes) {
    if (n.key === key) return n;
    const f = find(n.children, key);
    if (f) return f;
  }
  return undefined as unknown as FileNode;
};
const all = (t: FileNode[]) => toggle(t[0]!, true, new Set());

describe("choosing files", () => {
  it("builds folders with sizes, sorted as people count", () => {
    const t = tree();
    expect(t.map((n) => [n.name, n.size])).toEqual([["trip", 1042]]);
    expect(t[0]!.children.map((n) => n.name)).toEqual(["day", "notes2.pdf", "notes10.pdf", "old.txt", "photos.zip"]);
    expect(find(t, "f:3").children.map((n) => n.name)).toEqual(["2026", "a.jpg", "..\u2215evil"].sort((a, b) => (a === "2026" ? -1 : b === "2026" ? 1 : a.localeCompare(b, undefined, { numeric: true }))));
  });

  it("takes everything that isn't saved, ZIP files whole", () => {
    const c = chosen(tree(), all(tree()));
    expect(c).toMatchObject({ count: 4, size: 1035, everything: true, locked: [] });
    expect(c.choice).toEqual({ files: [5, 2, 1, 3] });
  });

  it("unticking one file of a whole ZIP file keeps its others, and asks for the password", () => {
    const t = tree();
    const z = find(t, "f:3");
    let ticks = toggle(find(t, "z:3:0"), false, all(t), z);
    expect(tickOf(z, ticks)).toBe("some");
    expect(tickOf(t[0]!, ticks)).toBe("some");
    const c = chosen(t, ticks, new Map([[3, "pw"]]));
    expect(c.choice).toEqual({ files: [5, 2, 1], zips: [{ file: 3, entries: [1], password: "pw" }] });
    expect(c.everything).toBe(false);
    expect(c.locked).toEqual([{ file: 3, name: "photos.zip" }]);
    // Ticking the ZIP file itself takes it whole again.
    ticks = toggle(z, true, ticks);
    expect(chosen(t, ticks).choice).toEqual({ files: [5, 2, 1, 3] });
    // Unticking it leaves nothing of it.
    ticks = toggle(z, false, ticks);
    expect(chosen(t, ticks).choice).toEqual({ files: [5, 2, 1] });
  });

  it("never takes what is refused or saved", () => {
    const t = tree();
    const z = find(t, "f:3");
    const ticks = toggle(find(t, "z:3:2"), true, toggle(find(t, "f:6"), true, new Set()), z);
    expect(chosen(t, ticks)).toMatchObject({ count: 0, choice: { files: [] } });
    const whole = fileTree([{ ...files[2]!, saved: true }], new Map([[3, zip]]));
    expect(chosen(whole, toggle(whole[0]!, true, new Set())).count).toBe(0);
  });

  it("shows open folders, or finds files by path, up to a limit", () => {
    const t = tree();
    expect(fileRows(t, new Set(), "", 99).rows).toHaveLength(1);
    expect(fileRows(t, new Set([t[0]!.key]), "", 99).rows.map((r) => r.depth)).toEqual([0, 1, 1, 1, 1, 1]);
    expect(fileRows(t, new Set([t[0]!.key]), "", 3)).toMatchObject({ more: true, rows: { length: 3 } });
    const found = fileRows(t, new Set(), "PHOTOS jpg", 99).rows;
    expect(found.map((r) => r.node.key)).toEqual(["z:3:1", "z:3:0"]);
    expect(found[0]!.zip?.key).toBe("f:3");
  });
});
