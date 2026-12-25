// The files of a transfer as the file chooser takes them, from the core.
import { Service as Sessions } from "#bindings/core";
import type { ChoosableFile, ZipEntry } from "@halyard/ui/app/utils/choose-files";

export const sessionFiles = async (id: string): Promise<ChoosableFile[]> => ((await Sessions.Files(id)) ?? []).filter(Boolean);
export const zipFiles = async (id: string, file: number): Promise<ZipEntry[]> => ((await Sessions.LookInside(id, file)) ?? []).filter(Boolean);

/** What the list of files is for: choosing among several or in a ZIP file, only renaming a single one, nothing for text. */
export const choosable = (t: { files?: number; names?: string[] | null; text?: unknown }) => (t.text ? undefined : (t.files ?? 0) > 1 || t.names?.[0]?.toLowerCase().endsWith(".zip") ? "choose" : "rename");

// The name to show for a path. A document from another app (Android) is
// content://…#name, name escaped.
export const fileName = (p: string) => (p.startsWith("content://") && p.includes("#") ? decodeURIComponent(p.slice(p.indexOf("#") + 1)) : (p.split(/[\\/]/).filter(Boolean).pop() ?? p));
