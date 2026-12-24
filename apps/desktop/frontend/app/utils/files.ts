// The files of a transfer as the file chooser takes them, from the core.
import { Service as Sessions } from "#bindings/core";
import type { ChoosableFile, ZipEntry } from "@halyard/ui/app/utils/choose-files";

export const sessionFiles = async (id: string): Promise<ChoosableFile[]> => ((await Sessions.Files(id)) ?? []).filter(Boolean);
export const zipFiles = async (id: string, file: number): Promise<ZipEntry[]> => ((await Sessions.LookInside(id, file)) ?? []).filter(Boolean);

/** Whether there is something to choose: not in text or a single file, unless that is a ZIP file. */
export const choosable = (t: { files?: number; names?: string[] | null; text?: unknown }) => !t.text && ((t.files ?? 0) > 1 || !!t.names?.[0]?.toLowerCase().endsWith(".zip"));
