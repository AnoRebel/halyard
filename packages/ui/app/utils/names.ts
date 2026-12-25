// New names for files and folders, as the core's manifest.Names: by path as
// sent, the name to save it under.
export type Names = Record<string, string>;

/** Where path goes; a new name for a folder counts for everything in it. */
export function saveAs(path: string, names: Names): string {
  const parts = path.split("/");
  return parts.map((p, i) => own(names, parts.slice(0, i + 1).join("/")) ?? p).join("/");
}
const own = (names: Names, k: string) => (Object.hasOwn(names, k) ? names[k] : undefined);

/** Whether name can't be saved on every system (manifest.ValidName). */
export const badName = (name: string): boolean =>
  // eslint-disable-next-line no-control-regex
  !name || new TextEncoder().encode(name).length > 255 || /[/\\:*?"<>|\u0000-\u001f\u007f-\u009f]/.test(name) || name.endsWith(".") || name.trim() !== name || name.toLowerCase() === ".halyard-part";
