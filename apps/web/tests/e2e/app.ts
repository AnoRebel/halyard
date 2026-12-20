// The app shell: the first-run tour and its replay, Help and the docs
// offline (server-and-web-app 6.2), the changelog offline, and the update
// prompt for a newly deployed build (5.3). Serves a copy of the web build and
// the docs build from halyard-server; "deploys" a new version by changing
// build.json, changelog.json, and sw.js in place.
// Needs bin/halyard-server, the web build, and the docs build with
// NUXT_APP_BASE_URL=/docs/ (bun run build:server build:web build:docs).
// HALYARD_CHROMIUM=/path/to/chrome uses an installed browser.
import { spawn } from "node:child_process";
import { cpSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { chromium, type Page } from "playwright";

// The app menu (Crystal Neuo's Menu): its trigger button and its version line.
const menuButton = (p: Page) => p.getByRole("button", { name: "Menu", exact: true });
const version = (p: Page) => p.getByRole("menu").getByText(/^Version /);
// The open changelog window (closed <dialog>s stay in the page).
const openModal = (p: Page) => p.locator('[data-testid="changelog-modal"][open]');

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
const server = spawn(join(root, "bin/halyard-server"), ["-listen", `127.0.0.1:${port}`, "-stun_listen", "", "-data_dir", join(tmp, "data"), "-web_dir", site, "-docs_dir", join(root, "apps/docs/.output/public")]);
process.on("exit", () => server.kill());
const origin = `http://127.0.0.1:${port}`;
for (let i = 0; !(await fetch(origin + "/healthz").then((r) => r.ok, () => false)); i++) {
  if (i > 100) throw new Error("server did not start");
  await Bun.sleep(100);
}

const browser = await chromium.launch({ executablePath: process.env.HALYARD_CHROMIUM || undefined });
const fresh = await browser.newContext(); // a first visit: tours run
const ctx = await browser.newContext();
await ctx.addInitScript(() => localStorage.setItem("halyard.tours-seen", '["welcome","send","receive"]'));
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

await check("the first-run tour runs once, by keyboard, and replays from Help", async () => {
  const p = await fresh.newPage();
  await p.goto(origin + "/");
  const pop = p.locator(".driver-popover");
  const progress = p.locator(".driver-popover-progress-text");
  await pop.waitFor();
  if (!/Welcome to Halyard/.test((await pop.textContent()) ?? "")) throw new Error("not the welcome step");
  const total = Number(/of (\d+)/.exec((await progress.textContent()) ?? "")?.[1]);
  if (total !== 5) throw new Error(`${total} steps, want 5`);
  // driver.js ignores keys while a step is still animating in; press again until it moves.
  const press = async (key: string, until: () => Promise<boolean>) => {
    for (let i = 0; i < 20 && !(await until()); i++) {
      await p.keyboard.press(key);
      await Bun.sleep(250);
    }
    if (!(await until())) throw new Error(`${key} did not move the tour`);
  };
  const at = (i: number) => async () => (await progress.textContent().catch(() => "")) === `${i} of ${total}`;
  for (let i = 2; i <= total; i++) await press("ArrowRight", at(i));
  await press("ArrowLeft", at(total - 1));
  await press("ArrowRight", at(total));
  await press("ArrowRight", async () => !(await pop.count())); // past the last step: done
  await p.reload();
  await menuButton(p).waitFor();
  await Bun.sleep(1000);
  if (await pop.count()) throw new Error("the tour ran again");
  await menuButton(p).click();
  await p.getByRole("menuitem", { name: "Help" }).click();
  await p.getByTestId("replay-tour").click();
  await progress.filter({ hasText: `1 of ${total}` }).waitFor();
  await press("Escape", async () => !(await pop.count()));
  await p.close();
});

await page.goto(origin + "/");
await page.evaluate(() => navigator.serviceWorker.ready.then(() => undefined));
await page.reload(); // now the service worker controls the page

await check("the changelog opens offline from the menu, searchable, keyboard-closable", async () => {
  await ctx.setOffline(true);
  try {
  await page.reload();
  const menu = menuButton(page);
  await menu.click();
  const shown = (await version(page).textContent()) ?? "";
  if (!/1\.0\.0/.test(shown)) throw new Error("version shown: " + shown);
  await page.getByRole("menuitem", { name: "Changelog" }).click();
  await page.getByTestId("changelog-search").fill("browser");
  // The viewer shows the changelog built into the app (the repository's).
  const count = Number(/^(\d+) result/.exec((await page.getByTestId("changelog-count").textContent()) ?? "")?.[1]);
  const entries = await page.getByTestId("changelog-entry").count();
  if (!count || count !== entries) throw new Error(`count ${count}, entries shown ${entries}`);
  if ((await openModal(page).locator("mark").count()) < count) throw new Error("matches not highlighted");
  await page.keyboard.press("Escape"); // clears the search field (the browser's own behaviour)
  await page.keyboard.press("Escape"); // closes
  await openModal(page).waitFor({ state: "detached" });
  await page.waitForFunction(() => document.activeElement?.matches('[data-testid="app-menu"] > button'), null, { timeout: 2000 }).catch(() => {
    throw new Error("focus did not return to the menu");
  });
  } finally {
    await ctx.setOffline(false);
  }
});

await check("Help works offline, and saved documentation opens offline", async () => {
  await page.goto(origin + "/help");
  await page.getByTestId("save-docs").click();
  await page.getByTestId("save-docs-status").filter({ hasText: /saved/ }).waitFor({ timeout: 120000 });
  await ctx.setOffline(true);
  try {
    await page.goto(origin + "/help");
    await page.getByTestId("replay-tour").waitFor();
    await page.goto(origin + "/docs/user-guide/codes");
    await page.getByText("One-shot codes").first().waitFor({ timeout: 10000 });
  } finally {
    await ctx.setOffline(false);
  }
  await page.goto(origin + "/");
});

await check("a chosen look, mode, and text size apply from the first paint after a reload", async () => {
  const p = await ctx.newPage();
  await p.goto(origin + "/");
  await p.evaluate(() => {
    localStorage.setItem("crystal-neuo:material", "kelp");
    localStorage.setItem("crystal-neuo:theme", "dark");
    localStorage.setItem("halyard.text-size", "125");
  });
  // Record every change to the look and mode from the first byte of the page.
  await p.addInitScript(() => {
    const seen: string[] = ((window as unknown as { seen: string[] }).seen = []);
    new MutationObserver((ms) =>
      ms.forEach((m) => m.target === document.documentElement && seen.push(`${m.attributeName}=${(m.target as HTMLElement).getAttribute(m.attributeName!)}`)),
    ).observe(document, { attributes: true, subtree: true, attributeFilter: ["data-material", "data-theme"] }); // <html> doesn't exist yet
  });
  await p.reload();
  await menuButton(p).waitFor();
  const r = await p.evaluate(() => ({
    seen: (window as unknown as { seen: string[] }).seen,
    font: getComputedStyle(document.documentElement).fontSize,
    bg: getComputedStyle(document.body).backgroundColor,
  }));
  if (r.seen.join() !== "data-theme=dark,data-material=kelp") throw new Error("changes seen: " + r.seen.join());
  if (r.font !== "20px") throw new Error("text size " + r.font);
  if (r.bg === "rgb(255, 255, 255)") throw new Error("not dark: " + r.bg);
  const html = readFileSync(join(site, "index.html"), "utf8");
  if (html.indexOf("crystal-neuo:material") > html.indexOf('rel="stylesheet"')) throw new Error("pre-paint script after the stylesheet");
  await p.close();
});

await check("Appearance: pick a look and mode, make, export, delete, and import a look", async () => {
  const c2 = await browser.newContext({ serviceWorkers: "block" });
  await c2.addInitScript(() => localStorage.setItem("halyard.tours-seen", '["welcome","send","receive"]'));
  const p = await c2.newPage();
  await p.goto(origin + "/");
  await menuButton(p).click();
  await p.getByRole("menuitem", { name: "Appearance" }).click();
  await p.locator(".driver-popover-progress-text").filter({ hasText: "1 of 3" }).waitFor(); // its tour, first visit
  await p.keyboard.press("Escape");
  await p.locator(".driver-popover").waitFor({ state: "detached" });
  const attr = (k: string) => p.evaluate((k) => document.documentElement.dataset[k], k);

  await p.getByTestId("look-ember").click();
  await p.getByRole("radio", { name: "Dark", exact: true }).check();
  if ((await attr("material")) !== "ember" || (await attr("theme")) !== "dark") throw new Error("not applied at once");

  // Duplicate Kelp, change its accent; a failing colour blocks saving first.
  await p.getByTestId("look-copy-kelp").click();
  const editor = p.locator('[data-testid="look-editor"][open]');
  await editor.waitFor();
  await p.getByTestId("look-name").fill("Deep kelp");
  await p.getByTestId("look-light-ink").fill("#eeeeee");
  await p.getByTestId("look-errors").waitFor();
  if (!(await p.getByTestId("look-save").isDisabled())) throw new Error("saving allowed below AA");
  if (!/:1/.test((await p.getByTestId("look-errors").textContent()) ?? "")) throw new Error("no ratio shown");
  await p.getByTestId("look-light-ink").fill("#111111");
  await p.getByTestId("look-light-accent").fill("#14532d");
  await p.getByTestId("look-errors").waitFor({ state: "detached" });
  await p.getByTestId("look-save").click();
  await editor.waitFor({ state: "detached" });
  const card = p.locator('[data-testid^="look-custom-"]').filter({ hasText: "Deep kelp" });
  await card.click();
  const id = (await attr("material")) ?? "";
  if (!/^custom-/.test(id)) throw new Error("custom look not applied: " + id);
  const accent = () => p.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--accent-primary-base").trim().toLowerCase());
  await p.getByRole("radio", { name: "Light", exact: true }).check();
  if ((await accent()) !== "#14532d") throw new Error("accent " + (await accent()));

  // Reload: applied before first paint, from its stored stylesheet.
  await p.addInitScript(() => {
    const seen: string[] = ((window as unknown as { seen: string[] }).seen = []);
    new MutationObserver((ms) => ms.forEach((m) => m.target === document.documentElement && seen.push(String(m.attributeName)))).observe(document, { attributes: true, subtree: true, attributeFilter: ["data-material"] });
  });
  await p.reload();
  await card.waitFor();
  if ((await p.evaluate(() => (window as unknown as { seen: string[] }).seen.length)) !== 1 || (await attr("material")) !== id) throw new Error("not applied once before paint");
  if ((await accent()) !== "#14532d") throw new Error("accent after reload " + (await accent()));

  // Export, delete (active: Harbor takes over), import: the same look again.
  const [dl] = await Promise.all([p.waitForEvent("download"), p.getByTestId(`look-export-${id}`).click()]);
  const file = join(tmp, "look.json");
  await dl.saveAs(file);
  await p.getByTestId(`look-delete-${id}`).click();
  await p.getByTestId(`look-delete-${id}`).click();
  await card.waitFor({ state: "detached" });
  if ((await attr("material")) !== "harbor") throw new Error("after deleting the active look: " + (await attr("material")));
  await p.getByTestId("look-import").setInputFiles(file);
  await card.waitFor();
  await card.click();
  if ((await accent()) !== "#14532d") throw new Error("imported accent " + (await accent()));
  await c2.close();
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
  const modal = openModal(page);
  await modal.waitFor({ timeout: 20000 });
  const text = (await modal.textContent()) ?? "";
  if (!/Update from 1\.0\.0 to 1\.1\.0/.test(text)) throw new Error("title: " + text.slice(0, 80));
  if (text.indexOf("Upgrade halyard-server first") > text.indexOf("Downloads resume")) throw new Error("actions not first");
  const apply = page.getByTestId("changelog-apply");
  if (!(await apply.isDisabled())) throw new Error("apply enabled before acknowledging");
  await page.getByTestId("changelog-ack").check();
  await apply.click();
  await page.waitForEvent("load", { timeout: 20000 });
  await menuButton(page).click();
  const v = await version(page).textContent({ timeout: 10000 });
  if (!/1\.1\.0/.test(v ?? "")) throw new Error("still running " + v);
});

await browser.close();
process.exit(failures ? 1 : 0);
