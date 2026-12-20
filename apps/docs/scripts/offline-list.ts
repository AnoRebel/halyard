// Writes offline-files.json into the generated site: every URL of the docs,
// relative to its base, so an app can save the whole site for offline use.
// Pages are generated as name.html and requested as name, so they are listed
// that way. Usage: bun scripts/offline-list.ts .output/public
import { readdirSync, writeFileSync } from "node:fs";
import { join, relative } from "node:path";

const root = process.argv[2] ?? ".output/public";
const urls: string[] = [];
for (const e of readdirSync(root, { recursive: true, withFileTypes: true })) {
  if (!e.isFile()) continue;
  const p = relative(root, join(e.parentPath, e.name)).split("\\").join("/");
  if (p === "200.html" || p === "404.html" || p === "offline-files.json") continue;
  if (p === "index.html") urls.push("");
  else if (p.endsWith("/index.html")) urls.push(p.slice(0, -"index.html".length));
  else if (p.endsWith(".html")) urls.push(p.slice(0, -".html".length));
  else urls.push(p);
}
writeFileSync(join(root, "offline-files.json"), JSON.stringify(urls.sort()) + "\n");
console.log(`offline-files.json: ${urls.length} URLs`);
