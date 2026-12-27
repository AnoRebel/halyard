// The app shell: the first-run tour and its replay, Help and the docs
// offline, the changelog offline, and the update
// prompt for a newly deployed build. Serves a copy of the web build and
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
import AxeBuilder from "@axe-core/playwright";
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
await ctx.addInitScript(() => localStorage.getItem("halyard.tours-seen") ?? localStorage.setItem("halyard.tours-seen", '["welcome","send","receive"]'));
const page = await ctx.newPage();
let failures = 0;
// A pointer click at the element's centre, as a person makes it (Playwright's
// click first scrolls the page, here by ~70 px with the item already visible).
async function tap(l: import("playwright").Locator) {
  await l.waitFor();
  await Bun.sleep(250); // the menu's pop-in
  const b = (await l.boundingBox())!;
  await l.page().mouse.click(b.x + b.width / 2, b.y + b.height / 2);
}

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
  if (total !== 7) throw new Error(`${total} steps, want 7`);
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
await check("the start screen shows once, shields the page behind it, goes, and can be turned off", async () => {
  const c = await browser.newContext({ serviceWorkers: "block" });
  const p = await c.newPage();
  const splash = p.locator("#halyard-splash");
  await p.route("**/_nuxt/*.js", async (r) => (await Bun.sleep(500), r.continue())); // a slow start
  await p.goto(origin + "/", { waitUntil: "commit" });
  await splash.locator("svg").waitFor();
  if (!(await splash.evaluate((e) => e.contains(document.elementFromPoint(300, 300))))) throw new Error("a click goes to the page nobody sees yet");
  await splash.waitFor({ state: "detached" });
  await p.reload({ waitUntil: "commit" });
  await splash.waitFor({ state: "attached" });
  if (await splash.isVisible()) throw new Error("it shows again on a reload");
  await splash.waitFor({ state: "detached" });
  await p.goto(origin + "/settings#appearance");
  const tour = p.locator(".driver-popover");
  await tour.waitFor(); // the first visit's tour covers the page
  await p.keyboard.press("Escape");
  await tour.waitFor({ state: "detached" });
  await p.getByLabel("Show the start screen when Halyard opens").uncheck();
  await p.close();
  const off = await c.newPage(); // a new start, not a reload
  await off.route("**/_nuxt/*.js", async (r) => (await Bun.sleep(500), r.continue()));
  await off.goto(origin + "/", { waitUntil: "commit" });
  await off.locator("#halyard-splash").waitFor({ state: "attached" });
  if (await off.locator("#halyard-splash").isVisible()) throw new Error("it shows although it's turned off");
  await c.close();
});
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
  await page.getByRole("menuitem", { name: "What's new" }).click();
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
    await page.getByText("One-time codes").first().waitFor({ timeout: 10000 });
  } finally {
    await ctx.setOffline(false);
  }
  await page.goto(origin + "/");
});

await check("workspace: drag, keyboard move, hide and add, saved per device, one column when narrow", async () => {
  const c = await browser.newContext({ serviceWorkers: "block", viewport: { width: 1280, height: 900 } });
  await c.addInitScript(() => localStorage.getItem("halyard.tours-seen") ?? localStorage.setItem("halyard.tours-seen", '["welcome","send","receive"]'));
  const p = await c.newPage();
  await p.goto(origin + "/");
  const panel = (id: string) => p.locator(`[data-panel="${id}"]`);
  await panel("send").waitFor();
  await p.locator(".ws-canvas.is-placed").waitFor(); // first placement done; panels are still
  await p.locator("#halyard-splash").waitFor({ state: "detached" }); // it catches the mouse until then
  const saved = () => p.evaluate(() => JSON.parse(localStorage.getItem("halyard.workspace.v1.web") ?? "null"));
  const box = async (id: string) => (await panel(id).boundingBox())!;

  // Drag Receive by its header to the left edge: it takes the first column, Send moves out of its way.
  const r0 = await box("receive");
  await p.mouse.move(r0.x + 120, r0.y + 20);
  await p.mouse.down();
  await p.mouse.move(r0.x - 400, r0.y + 22, { steps: 12 });
  await p.mouse.move(r0.x - 900, r0.y + 22, { steps: 12 });
  await p.mouse.up();
  await p.waitForFunction(() => {
    const g = JSON.parse(localStorage.getItem("halyard.workspace.v1.web") ?? "{}").grid ?? [];
    return g.find((i: { id: string }) => i.id === "receive")?.x === 0;
  }, null, { timeout: 3000 }).catch(async () => {
    throw new Error("drag not saved: " + JSON.stringify(await saved()));
  });
  await Bun.sleep(400); // the settle animation
  const apart = async () => {
    const [a, b] = [await box("receive"), await box("send")];
    return a.x + a.width <= b.x + 1 || a.y + a.height <= b.y + 1 || b.y + b.height <= a.y + 1;
  };
  const leftmost = async () => (await box("receive")).x <= (await box("send")).x + 1;
  if (!(await apart()) || !(await leftmost())) throw new Error("panels overlap or Receive is not in the first column after the drag");

  // Keyboard: pick up Transfers, move it right, then Escape restores; pick up again, move, Space drops.
  const before = JSON.stringify((await saved()).grid);
  const handle = panel("transfers").getByTestId("panel-handle");
  await handle.focus();
  await p.keyboard.press("Space");
  if ((await handle.getAttribute("aria-pressed")) !== "true") throw new Error("not picked up");
  await p.keyboard.press("ArrowRight");
  await p.keyboard.press("Escape");
  if (JSON.stringify((await saved()).grid) !== before) throw new Error("Escape did not restore the layout");
  await p.keyboard.press("Space");
  await p.keyboard.press("Shift+ArrowLeft"); // narrower by one column
  await p.keyboard.press("Space");
  const t = (await saved()).grid.find((i: { id: string }) => i.id === "transfers");
  if (t.w !== 11) throw new Error("keyboard resize: width " + t.w);
  if (!/Dropped/.test((await p.getByTestId("workspace-live").textContent()) ?? "")) throw new Error("drop not announced");

  // Hide Transfers from its menu; add it back from Arrange; the layout survives a reload.
  await p.getByRole("button", { name: "Transfers options", exact: true }).click();
  await p.getByRole("menuitem", { name: "Hide panel" }).click();
  await panel("transfers").waitFor({ state: "detached" });
  await p.reload();
  await panel("send").waitFor();
  if (await panel("transfers").count()) throw new Error("hidden panel came back after a reload");
  if (!(await leftmost())) throw new Error("the dragged layout was not kept after a reload");
  // Add panel and Presets are submenus, opened by a click.
  await p.getByRole("button", { name: "Arrange", exact: true }).click();
  await tap(p.getByRole("menuitem", { name: "Add panel" }));
  await tap(p.getByRole("menuitem", { name: "Transfers" }));
  await panel("transfers").waitFor();
  await p.getByRole("menu").first().waitFor({ state: "detached" }); // the menu closed after its items changed

  // Every control in the workspace has an accessible name (the axe audit below checks the rest).
  const unnamed = await p.locator('[data-testid="workspace"] button').evaluateAll((bs) =>
    bs.filter((b) => !(b.getAttribute("aria-label") || b.textContent?.trim())).map((b) => b.outerHTML.slice(0, 80)),
  );
  if (unnamed.length) throw new Error("buttons without a name: " + unnamed.join(" | "));

  // Free placement: a panel stays exactly where it is dropped, over others if need be; Tidy snaps back to the grid.
  await p.getByRole("button", { name: "Arrange", exact: true }).click();
  await p.getByRole("menuitemradio", { name: "Free placement" }).click();
  await p.locator('[data-mode="free"]').waitFor();
  await p.evaluate(() => scrollTo(0, 0));
  const f0 = await box("receive");
  await p.mouse.move(f0.x + 100, f0.y + 20);
  await p.mouse.down();
  await p.mouse.move(f0.x + 400, f0.y + 120, { steps: 10 });
  await p.mouse.up();
  await Bun.sleep(300);
  const free = (await saved()).free.find((i: { id: string }) => i.id === "receive");
  const f1 = await box("receive");
  if (!free || Math.abs(f1.y - (f0.y + 100)) > 3 || Math.abs(f1.x - (f0.x + 300)) > 3) throw new Error(`free drop at ${f1.x},${f1.y} from ${f0.x},${f0.y}, saved ${JSON.stringify(free)}`);
  await p.getByRole("button", { name: "Arrange", exact: true }).click();
  await tap(p.getByRole("menuitem", { name: "Tidy into the grid" }));
  await p.locator('[data-mode="grid"]').waitFor();
  const tidy = await saved();
  if (tidy.free.length || tidy.grid.length !== 3) throw new Error("Tidy: " + JSON.stringify(tidy));

  // Narrow: one column, no drag handles, Move up/down instead.
  await p.setViewportSize({ width: 600, height: 900 });
  await p.waitForFunction(() => !document.querySelector('[data-testid="panel-handle"]'));
  const order = async () =>
    (await Promise.all(["receive", "send", "transfers"].map(async (id) => [id, (await box(id)).y] as const))).sort((a, b) => a[1] - b[1]).map((e) => e[0]);
  const o1 = await order();
  await p.getByRole("button", { name: `${o1[1] === "send" ? "Send" : o1[1] === "receive" ? "Receive" : "Transfers"} options`, exact: true }).click();
  await p.getByRole("menuitem", { name: "Move up" }).click();
  let o2 = await order();
  for (let i = 0; i < 20 && o2.join() === o1.join(); i++) o2 = await Bun.sleep(100).then(order); // the move animates
  if (o2[0] !== o1[1] || o2[1] !== o1[0]) throw new Error(`Move up: ${o1.join()} -> ${o2.join()}`);
  await c.close();
});

await check("workspace: presets from the Arrange menu's Presets submenu", async () => {
  const c = await browser.newContext({ serviceWorkers: "block", viewport: { width: 1280, height: 900 } });
  await c.addInitScript(() => localStorage.getItem("halyard.tours-seen") ?? localStorage.setItem("halyard.tours-seen", '["welcome","send","receive"]'));
  const p = await c.newPage();
  await p.goto(origin + "/");
  await p.locator(".ws-canvas.is-placed").waitFor();
  await p.locator("#halyard-splash").waitFor({ state: "detached" });
  const preset = async (name: string) => {
    await p.getByRole("button", { name: "Arrange", exact: true }).click();
    await p.getByRole("menuitem", { name: "Presets" }).click(); // scrolls the page first: the submenu must stay open
    await Bun.sleep(400);
    await tap(p.getByRole("menuitem", { name, exact: true }));
    await p.getByRole("menu").first().waitFor({ state: "detached" });
  };
  await preset("Simple");
  await p.waitForFunction(() => document.querySelectorAll("[data-panel]").length === 1);
  await preset("Standard"); // removes "Add panel", above Presets: the menu must still close
  await p.waitForFunction(() => document.querySelectorAll("[data-panel]").length === 3);
  await c.close();
});

// axe-core (MPL-2.0) is a test-only dependency, never shipped (workspace design).
await check("workspace: no WCAG 2.2 A/AA violations, in the grid, with a panel picked up, and one column", async () => {
  const c = await browser.newContext({ serviceWorkers: "block", viewport: { width: 1280, height: 900 } });
  await c.addInitScript(() => localStorage.getItem("halyard.tours-seen") ?? localStorage.setItem("halyard.tours-seen", '["welcome","send","receive"]'));
  const p = await c.newPage();
  await p.goto(origin + "/");
  await p.locator(".ws-canvas.is-placed").waitFor();
  await p.locator("#halyard-splash").waitFor({ state: "detached" });
  const audit = async (when: string) => {
    const r = await new AxeBuilder({ page: p }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"]).analyze();
    if (r.violations.length)
      throw new Error(`${when}: ` + r.violations.map((v) => `${v.id} (${v.nodes.length}: ${v.nodes[0]?.target.join(" ")})`).join("; "));
  };
  await audit("grid");
  // Utilities beat Crystal Neuo's element defaults (its own layer since 4.12.1), with no "!".
  const title = await p.locator('[data-panel="send"] h2').evaluate((h) => {
    const cs = getComputedStyle(h);
    return { size: cs.fontSize, margin: cs.marginTop + " " + cs.marginBottom, tracking: cs.letterSpacing };
  });
  if (title.size !== "15px" || title.margin !== "0px 0px") throw new Error("panel title styles: " + JSON.stringify(title));
  await p.locator('[data-panel="send"] [data-testid="panel-handle"]').focus();
  await p.keyboard.press("Space"); // picked up: the live region announces it
  await audit("picked up");
  await p.keyboard.press("Escape");
  await p.setViewportSize({ width: 600, height: 900 });
  await p.waitForFunction(() => !document.querySelector('[data-testid="panel-handle"]'));
  await audit("one column");
  await c.close();
});

await check("Settings: open to one panel full size, and free placement, kept per device", async () => {
  const c = await browser.newContext({ serviceWorkers: "block", viewport: { width: 1280, height: 900 } });
  await c.addInitScript(() => localStorage.getItem("halyard.tours-seen") ?? localStorage.setItem("halyard.tours-seen", '["welcome","send","receive","appearance"]'));
  const p = await c.newPage();
  await p.goto(origin + "/settings#workspace");
  await p.getByLabel("Open to").selectOption("send");
  await p.getByTestId("workspace-mode").getByRole("radio", { name: "Free placement" }).check();
  await p.goto(origin + "/");
  await p.getByTestId("workspace-full").locator('[data-panel="send"]').waitFor();
  if (await p.locator('[data-panel="receive"]').count()) throw new Error("other panels shown when opening to Send");
  await p.getByTestId("back-to-workspace").click();
  await p.locator('[data-mode="free"] [data-panel="receive"]').waitFor();
  await c.close();
});

await check("Settings: one section at a time, kept by reload and Back, a drop-down on a phone", async () => {
  const c = await browser.newContext({ serviceWorkers: "block", viewport: { width: 1280, height: 900 } });
  await c.addInitScript(() => localStorage.setItem("halyard.tours-seen", '["appearance"]'));
  const p = await c.newPage();
  const shown = async (id: string) => {
    await p.locator(`[data-testid="settings-section"]#${id}`).waitFor();
    if ((await p.getByTestId("settings-section").count()) !== 1) throw new Error("more than one section shown");
  };
  await p.goto(origin + "/settings");
  await shown("appearance");
  if (await p.getByLabel("Section", { exact: true }).isVisible()) throw new Error("the drop-down shows beside the list");
  await p.getByRole("navigation", { name: "Settings" }).getByRole("link", { name: "Workspace" }).click();
  await shown("workspace");
  await p.reload();
  await shown("workspace");
  await p.goBack();
  await shown("appearance");
  // A section opened from far down the page starts at the top, heading in view.
  await p.setViewportSize({ width: 1280, height: 500 });
  await p.evaluate(() => scrollTo(0, 400));
  await p.getByTestId("settings-workspace").click();
  await shown("workspace");
  await p.getByTestId("settings-appearance").click();
  await shown("appearance");
  await p.waitForFunction(() => scrollY === 0, null, { timeout: 2000 }).catch(() => {
    throw new Error("opening a section hides the page's heading");
  });
  await p.setViewportSize({ width: 390, height: 844 });
  if (await p.getByRole("navigation", { name: "Settings" }).isVisible()) throw new Error("the list shows on a phone");
  await p.getByLabel("Section").selectOption({ label: "Workspace" });
  await shown("workspace");
  await c.close();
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
  await c2.addInitScript(() => localStorage.getItem("halyard.tours-seen") ?? localStorage.setItem("halyard.tours-seen", '["welcome","send","receive"]'));
  const p = await c2.newPage();
  await p.goto(origin + "/");
  await menuButton(p).click();
  await p.getByRole("menuitem", { name: "Settings" }).click();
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

  // Export, delete (active: the default look takes over), import: the same look again.
  const [dl] = await Promise.all([p.waitForEvent("download"), p.getByTestId(`look-export-${id}`).click()]);
  const file = join(tmp, "look.json");
  await dl.saveAs(file);
  await p.getByTestId(`look-delete-${id}`).click();
  await p.getByTestId(`look-delete-${id}`).click();
  await card.waitFor({ state: "detached" });
  if ((await attr("material")) !== "halyard") throw new Error("after deleting the active look: " + (await attr("material")));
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
