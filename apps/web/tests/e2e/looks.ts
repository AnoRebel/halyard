// Every built-in look in light and dark, and every page at phone, tablet and
// desktop widths, on the real web build served by halyard-server:
// - colour contrast (axe) holds in each look and mode;
// - no page scrolls sideways at any width (the elements that stick out are named);
// - a screenshot of each lands in a temp folder for a person to look over.
// HALYARD_DOC_SHOTS=1 also refreshes the web screenshots the docs use
// (apps/docs/public/images/web-*.png).
// Needs bin/halyard-server and the web build (bun run build:server build:web).
// HALYARD_CHROMIUM=/path/to/chrome uses an installed browser.
import { spawn } from "node:child_process";
import { mkdirSync, mkdtempSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import AxeBuilder from "@axe-core/playwright";
import { chromium, type Browser, type Page } from "playwright";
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

const browser: Browser = await chromium.launch({ executablePath: process.env.HALYARD_CHROMIUM || undefined });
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
async function open(path: string, o: { look?: string; mode?: Mode; width?: number; height?: number } = {}): Promise<Page> {
  const c = await browser.newContext({ serviceWorkers: "block", viewport: { width: o.width ?? 1280, height: o.height ?? 860 }, deviceScaleFactor: 2, colorScheme: o.mode === "light" ? "light" : "dark" });
  await c.addInitScript(
    ([look, mode]) => {
      localStorage.setItem("halyard.tours-seen", '["welcome","send","receive","appearance"]');
      if (look) localStorage.setItem("crystal-neuo:material", look);
      if (mode) localStorage.setItem("crystal-neuo:theme", mode);
    },
    [o.look ?? "", o.mode ?? ""],
  );
  const p = await c.newPage();
  const errors: string[] = [];
  p.on("pageerror", (e) => errors.push(e.message));
  await p.goto(origin + path);
  await p.locator("main").first().waitFor();
  await p.evaluate(() => document.fonts.ready);
  await Bun.sleep(400); // entrance motion settles
  if (errors.length) throw new Error(`page errors: ${errors.join("; ")}`);
  return p;
}

const pages = ["/", "/send", "/receive", "/settings", "/help"];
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

// 3. The docs' web screenshots, from the default look.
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
  });

await browser.close();
console.log(`screenshots: ${shots}`);
if (failures) console.log(`${failures} failed`);
process.exit(failures ? 1 : 0); // the server child would keep Bun running
