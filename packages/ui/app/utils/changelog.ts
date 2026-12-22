// The changelog the apps show: the data generated from CHANGELOG.md
// (core/pkg/changelog/changelog.json), filtered for the full viewer or cut
// to the versions an update brings. Pure functions; the modal renders them.
import * as v from "valibot";

export interface Entry {
  type: string; // added, changed, deprecated, removed, fixed, security; "action" for required actions
  component?: string; // cli, desktop, web, server, core
  text: string;
}

export interface Version {
  version: string; // SemVer, or "Unreleased"
  date?: string;
  actions?: Entry[];
  entries: Entry[];
}

export interface Changelog {
  versions: Version[];
}

const EntrySchema = v.looseObject({ type: v.string(), component: v.optional(v.string()), text: v.string() });
/** A changelog.json fetched from elsewhere (a new build), checked before use. */
export const ChangelogSchema = v.looseObject({
  versions: v.array(v.looseObject({ version: v.string(), date: v.optional(v.string()), actions: v.optional(v.array(EntrySchema)), entries: v.array(EntrySchema) })),
}) satisfies v.GenericSchema<unknown, Changelog>;

export const TYPES = ["added", "changed", "deprecated", "removed", "fixed", "security"] as const;
export const COMPONENTS = ["cli", "desktop", "web", "server", "core"] as const;

/** Compares SemVer strings (pre-release sorts first; "Unreleased" is newest). */
export function compareVersions(a: string, b: string): number {
  if (a === b) return 0;
  if (a === "Unreleased") return 1;
  if (b === "Unreleased") return -1;
  const [ca = "", pa] = a.split("-", 2);
  const [cb = "", pb] = b.split("-", 2);
  const na = ca.split(".").map(Number);
  const nb = cb.split(".").map(Number);
  for (let i = 0; i < 3; i++) if ((na[i] ?? 0) !== (nb[i] ?? 0)) return (na[i] ?? 0) - (nb[i] ?? 0);
  if (pa === pb) return 0;
  if (pa === undefined) return 1;
  if (pb === undefined) return -1;
  return pa < pb ? -1 : 1;
}

/** Entry text without its Markdown emphasis and code marks, as shown and searched. */
export const plain = (text: string) => text.replace(/\*\*|__|`/g, "");

export interface Filter {
  search?: string;
  types?: string[]; // empty: all
  components?: string[]; // empty: all
  since?: string; // versions after this one
  until?: string; // versions up to and including this one
  actionsOnly?: boolean;
}

export interface Filtered {
  versions: Version[]; // only versions with something left, newest first as in the data
  count: number; // entries and actions shown
}

export function filterChangelog(cl: Changelog, f: Filter): Filtered {
  const term = f.search?.trim().toLowerCase() ?? "";
  const keep = (e: Entry) =>
    (!term || plain(e.text).toLowerCase().includes(term)) &&
    (!f.components?.length || (e.component !== undefined && f.components.includes(e.component)));
  let count = 0;
  const versions: Version[] = [];
  for (const v of cl.versions) {
    if (f.since && compareVersions(v.version, f.since) <= 0) continue;
    if (f.until && compareVersions(v.version, f.until) > 0) continue;
    const actions = (v.actions ?? []).filter((e) => keep(e) && (!f.types?.length || f.actionsOnly || f.types.includes("action")));
    const entries = f.actionsOnly ? [] : v.entries.filter((e) => keep(e) && (!f.types?.length || f.types.includes(e.type)));
    if (!actions.length && !entries.length) continue;
    count += actions.length + entries.length;
    versions.push({ ...v, actions, entries });
  }
  return { versions, count };
}

/** The versions an update from current to next brings: (current, next], newest first, and their actions. */
export function updateRange(cl: Changelog, current: string, next: string): { versions: Version[]; actions: (Entry & { version: string })[] } {
  const versions = cl.versions.filter((v) => compareVersions(v.version, current) > 0 && compareVersions(v.version, next) <= 0).sort((a, b) => compareVersions(b.version, a.version));
  return { versions, actions: versions.flatMap((v) => (v.actions ?? []).map((e) => ({ ...e, version: v.version }))) };
}

/** Splits text around case-insensitive matches of term, for <mark>. */
export function highlight(text: string, term: string): { text: string; match: boolean }[] {
  const t = term.trim();
  if (!t) return [{ text, match: false }];
  const out: { text: string; match: boolean }[] = [];
  const lower = text.toLowerCase();
  const needle = t.toLowerCase();
  let at = 0;
  for (let i = lower.indexOf(needle); i >= 0; i = lower.indexOf(needle, i + needle.length)) {
    if (i > at) out.push({ text: text.slice(at, i), match: false });
    out.push({ text: text.slice(i, i + needle.length), match: true });
    at = i + needle.length;
  }
  if (at < text.length) out.push({ text: text.slice(at), match: false });
  return out;
}
