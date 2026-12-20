// The changelog offline, and the update prompt for a newly deployed build
// (server-and-web-app 5.3). Serves a copy of the web build from
// halyard-server, then "deploys" a new version by changing build.json,
// changelog.json, and sw.js in place.
// Needs bin/halyard-server and the web build (bun run build:server build:web).
// HALYARD_CHROMIUM=/path/to/chrome uses an installed browser.
import { spawn } from "node:child_process";
import { cpSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { chromium } from "playwright";

const root = resolve(import.meta.dir, "../../../..");
const tmp = mkdtempSync(join(tmpdir(), "halyard-update-"));
const site = join(tmp, "site");
cpSync(join(root, "apps/web/.output/public"), site, { recursive: true });

const deploy = (version: string, changelog: object) => {
  writeFileSync(join(site, "build.json"), JSON.stringify({ version }));
  writeFileSync(join(site, "changelog.json"), JSON.stringify(changelog));
};
const v100 = { version: "1.0.0", date: "2027-01-10", entries: [{ type: "added", component: "web", text: "Send and receive in the browser" }] };
deploy("1.0.0", { versions: [v100] });

const port = await new Promise<number>((ok) => {
  const s = createServer().listen(0, "127.0.0.1", () => {
    const p = (s.address() as { port: number }).port;
    s.close(() => ok(p));
  });
});
const server = spawn(join(root, "bin/halyard-server"), ["-listen", `127.0.0.1:${port}`, "-stun_listen", "", "-data_dir", join(tmp, "data"), "-web_dir", site]);
process.on("exit", () => server.kill());
const origin = `http://127.0.0.1:${port}`;
for (let i = 0; !(await fetch(origin + "/healthz").then((r) => r.ok, () => false)); i++) {
  if (i > 100) throw new Error("server did not start");
  await Bun.sleep(100);
}

const browser = await chromium.launch({ executablePath: process.env.HALYARD_CHROMIUM || undefined });
const ctx = await browser.newContext();
const page = await ctx.newPage();
let failures = 0;
async function check(name: string, fn: () => Promise<void>) {
  try {
    await fn();
    console.log(`ok   ${name}`);
  } catch (e) {
    failures++;
    console.log(`FAIL ${name}: ${e instanceof Error ? e.message : e}`);
  }
}

await page.goto(origin + "/");
await page.evaluate(() => navigator.serviceWorker.ready.then(() => undefined));
await page.reload(); // now the service worker controls the page

await check("the changelog opens offline from the menu, searchable, keyboard-closable", async () => {
  await ctx.setOffline(true);
  try {
  await page.reload();
  const menu = page.getByTestId("app-menu");
  await menu.click();
  const shown = (await page.getByTestId("app-version").textContent()) ?? "";
  if (!/1\.0\.0/.test(shown)) throw new Error("version shown: " + shown);
  await page.getByTestId("menu-changelog").click();
  await page.getByTestId("changelog-search").fill("browser");
  // The viewer shows the changelog built into the app (the repository's).
  const count = Number(/^(\d+) result/.exec((await page.getByTestId("changelog-count").textContent()) ?? "")?.[1]);
  const entries = await page.getByTestId("changelog-entry").count();
  if (!count || count !== entries) throw new Error(`count ${count}, entries shown ${entries}`);
  if ((await page.locator('[data-testid="changelog-modal"] mark').count()) < count) throw new Error("matches not highlighted");
  await page.keyboard.press("Escape");
  await page.getByTestId("changelog-modal").waitFor({ state: "detached" });
  if (!(await menu.evaluate((el) => el === document.activeElement))) throw new Error("focus did not return to the menu");
  } finally {
    await ctx.setOffline(false);
  }
});

await check("a new build is shown with its changes and applied after acknowledgement", async () => {
  deploy("1.1.0", {
    versions: [
      {
        version: "1.1.0",
        date: "2027-02-01",
        actions: [{ type: "action", component: "server", text: "Upgrade halyard-server first" }],
        entries: [{ type: "fixed", component: "web", text: "Downloads resume after a reload" }],
      },
      v100,
    ],
  });
  // A real deploy changes sw.js (new precache revisions); so does this.
  const sw = join(site, "sw.js");
  writeFileSync(sw, readFileSync(sw, "utf8").replace(/(url:[`"]build\.json[`"],revision:[`"])[^`"]*/, "$1deployed-1.1.0"));
  await page.evaluate(() => navigator.serviceWorker.getRegistration().then((r) => r?.update()));
  const modal = page.getByTestId("changelog-modal");
  await modal.waitFor({ timeout: 20000 });
  const text = (await modal.textContent()) ?? "";
  if (!/Update from 1\.0\.0 to 1\.1\.0/.test(text)) throw new Error("title: " + text.slice(0, 80));
  if (text.indexOf("Upgrade halyard-server first") > text.indexOf("Downloads resume")) throw new Error("actions not first");
  const apply = page.getByTestId("changelog-apply");
  if (!(await apply.isDisabled())) throw new Error("apply enabled before acknowledging");
  await page.getByTestId("changelog-ack").check();
  await apply.click();
  await page.waitForEvent("load", { timeout: 20000 });
  await page.getByTestId("app-menu").click();
  const v = await page.getByTestId("app-version").textContent({ timeout: 10000 });
  if (!/1\.1\.0/.test(v ?? "")) throw new Error("still running " + v);
});

await browser.close();
process.exit(failures ? 1 : 0);
