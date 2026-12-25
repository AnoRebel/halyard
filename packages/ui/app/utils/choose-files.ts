// Choosing among the files of a transfer: the folder tree, and what a set
// of ticks means as the core's choice. A ZIP file can be taken whole, or
// opened and taken from; ticks are keys, so both apps and tests share this.
import type { Names } from "./names";

export interface ChoosableFile {
  index: number;
  path: string;
  size: number;
  saved?: boolean;
  zip?: boolean;
  save_as?: string; // its path with new names given before
}
export interface ZipEntry {
  index: number;
  path: string;
  size: number;
  locked?: boolean;
  refused?: string; // "link", "name" or "method": can't be taken out
  saved?: boolean;
}
export interface FileChoice {
  files: number[];
  zips?: { file: number; entries: number[]; password?: string }[];
  names?: Names;
}

export interface FileNode {
  key: string; // "f:3" a file, "z:3:0" a file in ZIP file 3, "d:…" a folder
  name: string;
  path: string; // for search
  size: number;
  kind: "folder" | "file" | "zip";
  file?: number; // of a file, ZIP file, or the ZIP file an entry is in
  entry?: number;
  children: FileNode[];
  saved: boolean;
  locked: boolean;
  refused: string;
}

const node = (n: Pick<FileNode, "key" | "name" | "path" | "kind"> & Partial<FileNode>): FileNode => ({ size: 0, children: [], saved: false, locked: false, refused: "", ...n });

/** Folders first, then by name as people count: 2 before 10. */
const order = (a: FileNode, b: FileNode) => Number(b.kind === "folder") - Number(a.kind === "folder") || a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: "base" });

function grow(leaves: { path: string; make: (name: string) => FileNode }[], prefix: string, base: string): FileNode[] {
  const top = node({ key: prefix, name: "", path: "", kind: "folder" });
  const folders = new Map([["", top]]);
  const folder = (dir: string): FileNode => {
    const known = folders.get(dir);
    if (known) return known;
    const cut = dir.lastIndexOf("/");
    const f = node({ key: `${prefix}/${dir}`, name: dir.slice(cut + 1), path: base + dir, kind: "folder" });
    folder(cut < 0 ? "" : dir.slice(0, cut)).children.push(f);
    folders.set(dir, f);
    return f;
  };
  for (const { path, make } of leaves) {
    const cut = path.lastIndexOf("/");
    folder(cut < 0 ? "" : path.slice(0, cut)).children.push(make(path.slice(cut + 1)));
  }
  // Children come after their folder in the map, so sizes add up backwards.
  for (const f of [...folders.values()].reverse()) {
    f.children.sort(order);
    f.size = f.children.reduce((n, c) => n + c.size, 0);
    f.saved = f.children.length > 0 && f.children.every((c) => c.saved);
  }
  return top.children;
}

/** The tree of a transfer's files; opened holds the contents of ZIP files looked into. */
export function fileTree(files: readonly ChoosableFile[], opened: ReadonlyMap<number, readonly ZipEntry[]> = new Map()): FileNode[] {
  return grow(
    files.map((f) => ({
      path: f.path,
      make: (name: string) =>
        node({ key: `f:${f.index}`, name, path: f.path, size: f.size, kind: f.zip ? "zip" : "file", file: f.index, saved: !!f.saved, children: zipTree(f, opened.get(f.index)) }),
    })),
    "d:",
    "",
  );
}

function zipTree(f: ChoosableFile, entries?: readonly ZipEntry[]): FileNode[] {
  return grow(
    (entries ?? []).map((e) => ({
      // One whose name leads outside is listed flat, by its whole name.
      path: e.refused === "name" ? e.path.replaceAll("/", "\u2215") : e.path,
      make: (name: string) =>
        node({ key: `z:${f.index}:${e.index}`, name, path: `${f.path}/${e.path}`, size: e.size, kind: "file", file: f.index, entry: e.index, saved: !!f.saved || !!e.saved, locked: !!e.locked, refused: e.refused ?? "" }),
    })),
    `d:${f.index}`,
    `${f.path}/`,
  );
}

const pickable = (n: FileNode) => !n.saved && !n.refused;
/** The keys a tick on n stands for: files, and ZIP files as one. */
export function leaves(n: FileNode): string[] {
  if (n.kind === "folder") return n.children.flatMap(leaves);
  return pickable(n) ? [n.key] : [];
}
const inside = (zip: FileNode) => zip.children.flatMap(leaves);

export type Tick = "on" | "off" | "some";
export function tickOf(n: FileNode, ticks: ReadonlySet<string>, wholeZip = false): Tick {
  if (n.kind === "file") return wholeZip || ticks.has(n.key) ? "on" : "off";
  if (n.kind === "zip" && ticks.has(n.key)) return "on";
  if (!n.children.length) return "off";
  const kids = n.children.filter((c) => c.kind === "folder" || pickable(c)).map((c) => tickOf(c, ticks, wholeZip));
  if (n.kind === "zip") return kids.some((k) => k !== "off") ? "some" : "off";
  if (!kids.length) return "off";
  return kids.every((k) => k === "on") ? "on" : kids.every((k) => k === "off") ? "off" : "some";
}

/**
 * Ticks or unticks n. zip is the ZIP file n is in: taking it whole and taking
 * files out of it exclude each other, so unticking one file of a whole ZIP
 * file leaves the others ticked.
 */
export function toggle(n: FileNode, on: boolean, ticks: ReadonlySet<string>, zip?: FileNode): Set<string> {
  const next = new Set(ticks);
  if (zip && next.delete(zip.key)) for (const k of inside(zip)) next.add(k);
  for (const z of zipsIn(n)) for (const k of inside(z)) next.delete(k);
  for (const k of leaves(n)) {
    if (on) next.add(k);
    else next.delete(k);
  }
  return next;
}
const zipsIn = (n: FileNode): FileNode[] => (n.kind === "zip" ? [n] : n.children.flatMap(zipsIn));

export interface Chosen {
  choice: FileChoice;
  count: number;
  size: number;
  everything: boolean; // nothing that could be taken is left out
  locked: { file: number; name: string }[]; // ZIP files that need a password
}

/** What the ticks mean. */
export function chosen(tree: readonly FileNode[], ticks: ReadonlySet<string>, passwords: ReadonlyMap<number, string> = new Map()): Chosen {
  const out: Chosen = { choice: { files: [] }, count: 0, size: 0, everything: true, locked: [] };
  const take = (n: FileNode) => {
    out.count++;
    out.size += n.size;
  };
  const walk = (n: FileNode) => {
    if (n.kind === "folder") return n.children.forEach(walk);
    if (ticks.has(n.key) && pickable(n)) {
      out.choice.files.push(n.file!);
      return take(n);
    }
    if (!n.saved) out.everything = false;
    if (n.kind !== "zip") return;
    const entries: number[] = [];
    let locked = false;
    const enter = (e: FileNode) => {
      if (e.kind === "folder") return e.children.forEach(enter);
      if (!ticks.has(e.key) || !pickable(e)) return;
      entries.push(e.entry!);
      locked ||= e.locked;
      take(e);
    };
    n.children.forEach(enter);
    if (!entries.length) return;
    if (locked) out.locked.push({ file: n.file!, name: n.name });
    const password = locked ? passwords.get(n.file!) : undefined;
    (out.choice.zips ??= []).push({ file: n.file!, entries, ...(password ? { password } : {}) });
  };
  tree.forEach(walk);
  return out;
}

export interface FileRow {
  node: FileNode;
  depth: number;
  zip?: FileNode; // the ZIP file it is in
}

/**
 * The rows to show: the tree with its open folders, or with a search the
 * matching files, by path. At most limit; more says that there are others.
 */
export function fileRows(tree: readonly FileNode[], open: ReadonlySet<string>, query: string, limit: number): { rows: FileRow[]; more: boolean } {
  const rows: FileRow[] = [];
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  const walk = (nodes: readonly FileNode[], depth: number, zip?: FileNode): boolean =>
    nodes.every((n) => {
      const path = n.path.toLowerCase();
      const show = words.length ? n.kind !== "folder" && words.every((w) => path.includes(w)) : true;
      if (show) {
        if (rows.length === limit) return false;
        rows.push({ node: n, depth: words.length ? 0 : depth, zip });
      }
      return !(words.length || open.has(n.key)) || walk(n.children, depth + 1, n.kind === "zip" ? n : zip);
    });
  return { more: !walk(tree, 0), rows };
}

/** The new names given before, as the files' save_as shows them. */
export function namesOf(files: readonly ChoosableFile[]): Names {
  const names: Names = {};
  for (const f of files) {
    const from = f.path.split("/");
    f.save_as?.split("/").forEach((to, i) => {
      if (to !== from[i]) names[from.slice(0, i + 1).join("/")] = to;
    });
  }
  return names;
}

/** Whether something else in n's folder has this name, as systems that ignore case see it. */
export function nameTaken(tree: readonly FileNode[], n: FileNode, name: string, nameOf: (n: FileNode) => string): boolean {
  const same = (a: FileNode) => a !== n && nameOf(a).toLowerCase() === name.toLowerCase();
  const beside = (nodes: readonly FileNode[]): boolean | undefined => {
    if (nodes.includes(n)) return nodes.some(same);
    for (const c of nodes) {
      const r = beside(c.children);
      if (r !== undefined) return r;
    }
  };
  return beside(tree) ?? false;
}
