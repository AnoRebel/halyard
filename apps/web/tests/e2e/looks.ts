// Every built-in look in light and dark, and every page at phone, tablet and
// desktop widths, on the real web build served by halyard-server:
// - colour contrast (axe) holds in each look and mode;
// - no page scrolls sideways at any width (the elements that stick out are named);
// - a screenshot of each lands in a temp folder for a person to look over.
// HALYARD_DOC_SHOTS=1 also refreshes the web screenshots the docs use
// (apps/docs/public/images/web-*.png).
// Needs bin/halyard-server and the web build (bun run build:server build:web).
// HALYARD_CHROMIUM=/path/to/chrome uses an installed browser;
// HALYARD_WEBKIT=1 uses Playwright's WebKit, the engine on iPhones.
import { spawn } from "node:child_process";
import { mkdirSync, mkdtempSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import AxeBuilder from "@axe-core/playwright";
import { chromium, devices, webkit, type Browser, type Page } from "playwright";
import { BUILTIN_LOOKS } from "../../../../packages/ui/app/utils/looks";

const root = resolve(import.meta.dir, "../../../..");
const tmp = mkdtempSync(join(tmpdir(), "halyard-looks-"));
const shots = join(tmp, "shots");
mkdirSync(shots);
const docs = process.env.HALYARD_DOC_SHOTS === "1" ? join(root, "apps/docs/public/images") : "";

const port = await new Promise<number>((ok) => {
  const s = createServer().listen(0, "127.0.0.1", () => {
    const p = (s.address() as { port: number }).port;
    s.close(() => ok(p));
  });
});
const server = spawn(join(root, "bin/halyard-server"), ["-listen", `127.0.0.1:${port}`, "-stun_listen", "", "-data_dir", join(tmp, "data"), "-web_dir", join(root, "apps/web/.output/public")]);
process.on("exit", () => server.kill());
const origin = `http://127.0.0.1:${port}`;
for (let i = 0; !(await fetch(origin + "/healthz").then((r) => r.ok, () => false)); i++) {
  if (i > 100) throw new Error("server did not start");
  await Bun.sleep(100);
}

// As an iPhone where the page is that narrow: a Mac gets smaller controls.
const iphone = process.env.HALYARD_WEBKIT === "1" ? { userAgent: devices["iPhone 15"]!.userAgent, hasTouch: true } : {};
const browser: Browser = process.env.HALYARD_WEBKIT === "1" ? await webkit.launch() : await chromium.launch({ executablePath: process.env.HALYARD_CHROMIUM || undefined });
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

// A page with the tours already seen, the given look and mode, at a width.
type Mode = "light" | "dark" | "high-contrast";
async function open(path: string, o: { look?: string; mode?: Mode; width?: number; height?: number; layout?: string } = {}): Promise<Page> {
  const c = await browser.newContext({ ...((o.width ?? 1280) < 500 && iphone), serviceWorkers: "block", viewport: { width: o.width ?? 1280, height: o.height ?? 860 }, deviceScaleFactor: 2, colorScheme: o.mode === "light" ? "light" : "dark" });
  await c.addInitScript(
    ([look, mode, layout]) => {
      localStorage.setItem("halyard.tours-seen", '["welcome","send","receive","appearance","layout-hoist","layout-log"]');
      if (look) localStorage.setItem("crystal-neuo:material", look);
      if (mode) localStorage.setItem("crystal-neuo:theme", mode);
      if (layout) localStorage.setItem("halyard.workspace.v1.web", JSON.stringify({ v: 1, layout }));
    },
    [o.look ?? "", o.mode ?? "", o.layout ?? ""],
  );
  const p = await c.newPage();
  const errors: string[] = [];
  // WebKit reports a postponed resize notice as an error; the app ignores it too.
  p.on("pageerror", (e) => e.message.startsWith("ResizeObserver loop") || errors.push(e.message));
  await p.goto(origin + path);
  await p.locator("main").first().waitFor();
  await p.locator("#halyard-splash").waitFor({ state: "detached" });
  await p.evaluate(() => document.fonts.ready);
  await Bun.sleep(400); // entrance motion settles
  if (errors.length) throw new Error(`page errors: ${errors.join("; ")}`);
  return p;
}

// Buttons are taller on touch screens, and a phone has little room.
await check("on a phone, panel buttons aren't cut off and the changelog has room for its list", async () => {
  const c = await browser.newContext({ ...iphone, serviceWorkers: "block", viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, hasTouch: true, isMobile: true, colorScheme: "dark" });
  await c.addInitScript(() => localStorage.setItem("halyard.tours-seen", '["welcome","send","receive"]'));
  const p = await c.newPage();
  await p.goto(origin + "/");
  await p.locator("[data-panel]").first().waitFor();
  await p.locator("#halyard-splash").waitFor({ state: "detached" });
  const cut = await p.evaluate(() =>
    [...document.querySelectorAll("[data-panel]")].flatMap((panel) => {
      const b = panel.querySelector('[data-testid="panel-menu"] button')?.getBoundingClientRect();
      const r = panel.getBoundingClientRect();
      return b && (b.top < r.top + 1 || b.right > r.right - 1) ? [panel.getAttribute("data-panel")] : [];
    }),
  );
  await p.screenshot({ path: join(shots, "touch-home.png") });
  if (cut.length) throw new Error(`cut off in: ${cut.join(", ")}`);
  await p.getByTestId("app-menu").click();
  await p.getByRole("menuitem", { name: /new/i }).click();
  const list = p.getByRole("region", { name: "Changes" });
  await list.waitFor();
  await Bun.sleep(400);
  await p.screenshot({ path: join(shots, "touch-changelog.png") });
  const room = (await list.boundingBox())!.height;
  if (room < 844 * 0.4) throw new Error(`the list is only ${Math.round(room)}px high`);
  await p.getByTestId("changelog-filters").click();
  if (!(await p.getByTestId("changelog-since").isVisible())) throw new Error("the filters don't open");
  await c.close();
});

const pages = ["/", "/send", "/receive", "/settings", "/settings#workspace", "/help"];
const name = (path: string) => (path === "/" ? "home" : path.slice(1));

// 1. Every look in every mode: it applies, and text keeps its contrast.
for (const look of BUILTIN_LOOKS) {
  for (const mode of ["light", "dark", "high-contrast"] as const) {
    await check(`look ${look.id} (${mode}): applies, contrast holds on every page`, async () => {
      for (const path of pages) {
        const p = await open(path, { look: look.id, mode });
        const applied = await p.evaluate(() => [document.documentElement.dataset.material, document.documentElement.dataset.theme]);
        if (applied[0] !== look.id || applied[1] !== mode) throw new Error(`${path}: shows ${applied.join(" ")}`);
        // AA for every look; high contrast (the look or the mode) promises
        // AAA, except in the Appearance previews, which show the other looks.
        const r = await new AxeBuilder({ page: p }).withRules(["color-contrast"]).analyze();
        if (look.id.startsWith("high-contrast") || mode === "high-contrast")
          r.violations.push(...(await new AxeBuilder({ page: p }).withRules(["color-contrast-enhanced"]).exclude("label[data-material]").analyze()).violations);
        if (r.violations.length)
          throw new Error(`${path}: ` + r.violations.map((v) => `${v.id} ×${v.nodes.length}: ${v.nodes.slice(0, 3).map((n) => n.target.join(" ")).join(", ")}`).join("; "));
        if (path === "/") await p.screenshot({ path: join(shots, `look-${look.id}-${mode}.png`) });
        await p.context().close();
      }
    });
  }
}

// 2. Every page at phone, tablet and desktop widths: nothing scrolls sideways.
const widths = { phone: 360, tablet: 768, desktop: 1280 } as const;
for (const [device, width] of Object.entries(widths)) {
  for (const mode of ["light", "dark"] as const) {
    await check(`${device} (${width}px, ${mode}): no page scrolls sideways`, async () => {
      for (const path of pages) {
        const p = await open(path, { width, mode, height: device === "phone" ? 780 : 900 });
        const wide = await p.evaluate(() => {
          const w = document.documentElement.clientWidth;
          if (document.documentElement.scrollWidth <= w) return [];
          return [...document.querySelectorAll("body *")]
            .filter((e) => e.getBoundingClientRect().right > w + 1 && getComputedStyle(e).position !== "fixed")
            .slice(0, 4)
            .map((e) => `${e.tagName.toLowerCase()}${e.id ? "#" + e.id : ""}.${[...e.classList].slice(0, 3).join(".")} (${Math.round(e.getBoundingClientRect().right)}px)`);
        });
        if (wide.length) throw new Error(`${path} is wider than ${width}px: ${wide.join(", ")}`);
        await p.screenshot({ path: join(shots, `${device}-${mode}-${name(path)}.png`), fullPage: true });
        await p.context().close();
      }
    });
  }
}

await check("Menu sits in each page's header row, inside the content column", async () => {
  for (const width of [360, 1280, 1920])
    for (const path of pages) {
      const p = await open(path, { width });
      const r = await p.evaluate(() => {
        const box = (q: string) => document.querySelector(q)!.getBoundingClientRect();
        const main = document.querySelector("main")!;
        const m = box('[data-testid="app-menu"] button');
        const h = box("main [data-testid=arrange] button, main a[href='/']");
        return { menu: m.top + m.height / 2, header: h.top + h.height / 2, right: m.right, edge: main.getBoundingClientRect().right - parseFloat(getComputedStyle(main).paddingRight) };
      });
      if (Math.abs(r.menu - r.header) > 1) throw new Error(`${path} at ${width}px: Menu centre ${r.menu}, header centre ${r.header}`);
      if (Math.abs(r.right - r.edge) > 1) throw new Error(`${path} at ${width}px: Menu ends at ${r.right}, the content column at ${r.edge}`);
      await p.context().close();
    }
});

// 3. Each start layout at every width, light and dark: it shows, nothing
// scrolls sideways, and text keeps its contrast.
await check("switching the start page from Arrange, kept after a reload", async () => {
  const p = await open("/");
  await p.getByTestId("arrange").getByRole("button").click();
  await p.getByRole("menuitem", { name: "Start page" }).click();
  await p.getByRole("menuitemradio", { name: "Signal log" }).click();
  await p.locator('[data-layout="log"]').waitFor();
  await p.reload();
  await p.locator('[data-layout="log"]').waitFor({ timeout: 5000 });
  await p.getByTestId("arrange").getByRole("button").click();
  await p.getByRole("menuitem", { name: "Start page" }).click();
  await p.getByRole("menuitemradio", { name: "Panels" }).click();
  await p.locator('[data-panel="send"] [data-testid="panel-handle"]').waitFor();
  await p.context().close();
});
for (const layout of ["hoist", "log"]) {
  for (const [device, width] of Object.entries(widths)) {
    for (const mode of ["light", "dark"] as const) {
      await check(`layout ${layout}, ${device} (${width}px, ${mode})`, async () => {
        const p = await open("/", { width, mode, layout, height: device === "phone" ? 780 : 900 });
        const shown = await p.locator('[data-testid="start-layout"]').getAttribute("data-layout");
        if (shown !== layout) throw new Error(`shows ${shown}`);
        for (const id of ["send", "receive", "transfers"]) if (!(await p.locator(`[data-panel="${id}"]`).isVisible())) throw new Error(`no ${id} panel`);
        if (!(await p.getByTestId("status-strip").isVisible())) throw new Error("no status strip");
        const sideways = await p.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
        if (sideways) throw new Error("scrolls sideways");
        const r = await new AxeBuilder({ page: p }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"]).analyze();
        if (r.violations.length) throw new Error(r.violations.map((v) => `${v.id} ×${v.nodes.length}: ${v.nodes.slice(0, 3).map((n) => n.target.join(" ")).join(", ")}`).join("; "));
        await p.screenshot({ path: join(shots, `layout-${layout}-${device}-${mode}.png`), fullPage: true });
        await p.context().close();
      });
    }
  }
}

// 4. The docs' web screenshots, from the default look.
if (docs)
  await check("docs screenshots", async () => {
    const shoot = async (file: string, path: string, o: Parameters<typeof open>[1]) => {
      const p = await open(path, o);
      await p.screenshot({ path: join(docs, file) });
      await p.context().close();
    };
    await shoot("web-home-light.png", "/", { mode: "light" });
    await shoot("web-home-dark.png", "/", { mode: "dark" });
    await shoot("web-phone.png", "/", { mode: "light", width: 390, height: 844 });
    await shoot("web-appearance.png", "/settings", { mode: "light" });
    await shoot("web-layout-hoist.png", "/", { mode: "light", layout: "hoist" });
    await shoot("web-layout-log.png", "/", { mode: "dark", layout: "log" });
  });

// Chromium lets us style a drop-down's list, so it follows the look; an
// upgrade that brings the system's own list back fails here.
for (const { id } of BUILTIN_LOOKS)
  for (const mode of ["light", "dark", "high-contrast"] as Mode[])
    await check(`drop-down list in ${id}, ${mode}`, async () => {
      const p = await open("/settings", { look: id, mode, width: 390, height: 844 });
      const select = p.locator("select").first();
      await select.click();
      const last = select.locator("option").last();
      await last.waitFor();
      const box = await last.boundingBox();
      if (!box || box.x < 0 || box.x + box.width > 390 || box.height < 32) throw new Error(`the list is drawn at ${JSON.stringify(box)}`);
      const r = await new AxeBuilder({ page: p }).include("select").withRules(["color-contrast"]).analyze();
      if (r.violations.length) throw new Error(r.violations.flatMap((v) => v.nodes.map((n) => n.failureSummary)).join("; "));
      await p.screenshot({ path: join(shots, `select-${id}-${mode}.png`) });
      const before = await select.inputValue();
      await p.keyboard.press("ArrowDown");
      await p.keyboard.press("Enter");
      if ((await select.inputValue()) === before) throw new Error("the keyboard picked nothing");
      await p.context().close();
    });

await browser.close();
console.log(`screenshots: ${shots}`);
if (failures) console.log(`${failures} failed`);
process.exit(failures ? 1 : 0); // the server child would keep Bun running
