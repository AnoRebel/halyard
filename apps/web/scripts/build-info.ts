// Writes what a deployed build tells running copies of the app about itself:
// public/build.json (its version, from HALYARD_VERSION) and
// public/changelog.json (core/pkg/changelog/changelog.json). Run before
// generate; both are precached, and fetched fresh to preview an update.
// Also public/themes/crystal-neuo.css, the Crystal Neuo themes' stylesheet,
// served as a file so it loads only when such a theme is chosen.
import { copyFileSync, mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const pub = join(import.meta.dir, "../public");
writeFileSync(join(pub, "build.json"), JSON.stringify({ version: process.env.HALYARD_VERSION || "0.0.0-dev" }) + "\n");
copyFileSync(join(import.meta.dir, "../../../core/pkg/changelog/changelog.json"), join(pub, "changelog.json"));
mkdirSync(join(pub, "themes"), { recursive: true });
copyFileSync(Bun.resolveSync("crystal-neuo", join(import.meta.dir, "../../../packages/ui")), join(pub, "themes/crystal-neuo.css"));
