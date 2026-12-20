// The changelog built into this version: the data generated from
// CHANGELOG.md (core/pkg/changelog/changelog.json, the same file the CLI
// embeds). Works offline.
import data from "../../../../core/pkg/changelog/changelog.json";
import type { Changelog } from "../utils/changelog";

export const useChangelog = (): Changelog => data as Changelog;
