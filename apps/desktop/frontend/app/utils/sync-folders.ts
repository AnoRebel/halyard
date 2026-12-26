// Choosing which folders inside a synced one to sync. The choice is the
// folders left out (paths); one left out takes everything inside it along.
export interface SyncFolder {
  path: string; // slash-separated
  files: number;
  bytes: number;
  here: boolean;
}

const within = (path: string, folder: string) => path === folder || path.startsWith(`${folder}/`);
const parentOf = (path: string) => path.slice(0, Math.max(0, path.lastIndexOf("/")));

export const isSkipped = (path: string, skip: readonly string[]) => skip.some((k) => within(path, k));

/** "some": synced, except folders inside it. */
export const stateOf = (path: string, skip: readonly string[]): "on" | "off" | "some" => (isSkipped(path, skip) ? "off" : skip.some((k) => within(k, path)) ? "some" : "on");

/** Leaves path out, or syncs all of it. One inside a folder that is left out brings that folder back without the others in it. */
export function setSynced(path: string, on: boolean, skip: readonly string[], folders: readonly SyncFolder[]): string[] {
  const rest = skip.filter((k) => !within(k, path));
  if (!on) return isSkipped(path, rest) ? rest : [...rest, path];
  const above = rest.find((k) => within(path, k));
  if (!above) return rest;
  const back = new Set<string>(); // the folders from above down to path
  for (let p = path; p.length >= above.length; p = parentOf(p)) back.add(p);
  return [...rest.filter((k) => k !== above), ...folders.map((f) => f.path).filter((p) => !back.has(p) && back.has(parentOf(p)) && parentOf(p) !== path)];
}

/** The rows to show: top folders, and what is in the unfolded ones. */
export function visible<T extends SyncFolder>(folders: readonly T[], unfolded: ReadonlySet<string>): (T & { name: string; depth: number; parent: boolean })[] {
  const parents = new Set(folders.map((f) => parentOf(f.path)));
  const shown = (path: string): boolean => path === "" || (unfolded.has(path) && shown(parentOf(path)));
  return folders
    .filter((f) => shown(parentOf(f.path)))
    .map((f) => ({ ...f, name: f.path.slice(f.path.lastIndexOf("/") + 1), depth: f.path.split("/").length - 1, parent: parents.has(f.path) }));
}
