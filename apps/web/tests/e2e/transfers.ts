// Browser ↔ Go one-shot code transfers through a real halyard-server, over
// WebRTC, both directions; codes for several, drops, wrong codes and limits.
// Needs bin/halyard and bin/halyard-server (bun run build:cli build:server)
// and the web build (bun run build:web).
// Usage: bun tests/e2e/code-transfer.ts
// HALYARD_CHROMIUM=/path/to/chrome uses an installed browser instead of
// Playwright's own (`bunx playwright install chromium-headless-shell`).
import { execFileSync, spawn, type ChildProcess } from "node:child_process";
import { randomBytes } from "node:crypto";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { chromium, type Page } from "playwright";

const root = resolve(import.meta.dir, "../../../..");
const tmp = mkdtempSync(join(tmpdir(), "halyard-e2e-"));
const children: ChildProcess[] = [];
process.on("exit", () => children.forEach((c) => c.kill()));

function freePort(): Promise<number> {
  return new Promise((ok) => {
    const s = createServer().listen(0, "127.0.0.1", () => {
      const p = (s.address() as { port: number }).port;
      s.close(() => ok(p));
    });
  });
}

function run(bin: string, args: string[], env: Record<string, string> = {}) {
  const p = spawn(join(root, "bin", bin), args, { env: { ...process.env, HALYARD_FILE_KEY_STORE: "1", ...env } });
  children.push(p);
  let out = "";
  let err = "";
  p.stdout.on("data", (d) => (out += d));
  p.stderr.on("data", (d) => (err += d));
  const done = new Promise<number>((ok) => p.on("exit", (c) => ok(c ?? -1)));
  return { p, done, out: () => out, err: () => err };
}

const port = await freePort();
const server = run("halyard-server", ["-listen", `127.0.0.1:${port}`, "-stun_listen", `127.0.0.1:${await freePort()}`, "-data_dir", join(tmp, "server"), "-web_dir", join(root, "apps/web/.output/public")]);
const origin = `http://127.0.0.1:${port}`;
const ws = `ws://127.0.0.1:${port}/v1/ws`;
for (let i = 0; ; i++) {
  if (await fetch(origin + "/healthz").then((r) => r.ok, () => false)) break;
  if (i > 100) throw new Error("server did not start: " + server.err());
  await Bun.sleep(100);
}

const browser = await chromium.launch({ executablePath: process.env.HALYARD_CHROMIUM || undefined });
// Tours are tested in app.ts; here they would cover the controls.
const newContext = browser.newContext.bind(browser);
browser.newContext = async (o) => {
  const c = await newContext(o);
  await c.addInitScript(() => localStorage.getItem("halyard.tours-seen") ?? localStorage.setItem("halyard.tours-seen", '["welcome","send","receive","layout-hoist"]'));
  return c;
};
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

async function page(path: string): Promise<Page> {
  const ctx = await browser.newContext({ acceptDownloads: true });
  const p = await ctx.newPage();
  await p.goto(origin + path);
  return p;
}

const codeOn = async (p: Page) => (await p.getByTestId("code").textContent({ timeout: 20000 }))!.trim();

/** Compressible data (zstd pays off) with some random runs. */
function sample(size: number): Buffer {
  const b = Buffer.alloc(size);
  for (let o = 0; o < size; o += 4096) {
    if ((o / 4096) % 3) b.fill(`halyard ${o} `, o, Math.min(o + 4096, size));
    else randomBytes(Math.min(4096, size - o)).copy(b, o);
  }
  return b;
}

async function goToBrowser(zstd: boolean) {
  const data = sample(3 * 1024 * 1024 + 12345); // more than one chunk
  const file = join(tmp, `go-to-browser-${zstd}.bin`);
  writeFileSync(file, data);
  const p = await page("/receive" + (zstd ? "" : "?zstd=0"));
  await p.getByTestId("show-code").click();
  const code = await codeOn(p);
  const go = run("halyard", ["--state", join(tmp, `gs-${zstd}`), "send", "--server", ws, "--join", code, file]);
  const dl = p.waitForEvent("download", { timeout: 60000 });
  await p.getByTestId("download").first().click({ timeout: 60000 });
  const got = readFileSync((await (await dl).path())!);
  if ((await go.done) !== 0) throw new Error("halyard send failed: " + go.err() + go.out());
  if (!got.equals(data)) throw new Error(`received ${got.length} bytes, want ${data.length} identical`);
  const compressed = Number(await p.locator("[data-compressed]").getAttribute("data-compressed"));
  if (zstd !== compressed > 0) throw new Error(`${compressed} compressed chunks with zstd ${zstd ? "loaded" : "not loaded"}`);
  await p.context().close();
}

await check("Go → browser, zstd loaded", () => goToBrowser(true));
await check("Go → browser, zstd not loaded", () => goToBrowser(false));

await check("browser → Go (files)", async () => {
  const data = sample(2 * 1024 * 1024 + 7);
  const p = await page("/send");
  await p.getByTestId("files").setInputFiles({ name: "from-browser.bin", mimeType: "application/octet-stream", buffer: data });
  await p.getByTestId("show-code").click();
  const code = await codeOn(p);
  const dest = mkdtempSync(join(tmp, "dest-"));
  const go = run("halyard", ["--state", join(tmp, "gr"), "recv", "--listen", "127.0.0.1:0", "--server", ws, "--join", code, "--dest", dest]);
  if ((await go.done) !== 0) throw new Error("halyard recv failed: " + go.err() + go.out());
  const got = readFileSync(join(dest, "from-browser.bin"));
  if (!got.equals(data)) throw new Error(`received ${got.length} bytes, want ${data.length} identical`);
  await p.getByTestId("status").filter({ hasText: "Done" }).waitFor({ timeout: 10000 });
  await p.context().close();
});

await check("browser → browser (text, Go not involved)", async () => {
  const r = await page("/receive");
  await r.getByTestId("show-code").click();
  const code = await codeOn(r);
  const s = await page("/send");
  await s.getByTestId("text").fill("hello from a browser");
  await s.getByTestId("code-input").fill(code);
  await s.getByTestId("join").click();
  const text = await r.getByTestId("received-text").textContent({ timeout: 30000 });
  if (text !== "hello from a browser") throw new Error(`got ${JSON.stringify(text)}`);
  await r.context().close();
  await s.context().close();
});

await check("wrong code fails on both sides", async () => {
  const p = await page("/receive");
  await p.getByTestId("show-code").click();
  const code = await codeOn(p);
  const wrong = code.slice(0, -1) + ((Number(code.at(-1)) + 1) % 10);
  const file = join(tmp, "small.txt");
  writeFileSync(file, "x");
  const go = run("halyard", ["--state", join(tmp, "gw"), "send", "--server", ws, "--join", wrong, file]);
  if ((await go.done) === 0) throw new Error("halyard send succeeded with a wrong code");
  if (!/wrong code/i.test(go.err() + go.out())) throw new Error("Go error: " + go.err());
  const err = await p.getByTestId("error").textContent({ timeout: 10000 });
  if (!/wrong code/i.test(err ?? "")) throw new Error("browser error: " + err);
  await p.context().close();
});


// ---- Several recipients in one session ----

/** Starts `halyard recv --code` and returns its code and process. */
async function goCodeReceiver(state: string, dest: string) {
  const r = run("halyard", ["--state", join(tmp, state), "recv", "--json", "--server", ws, "--code", "--listen", "127.0.0.1:0", "--dest", dest]);
  for (let i = 0; !/"code"/.test(r.err()); i++) {
    if (i > 200) throw new Error("no code from halyard recv: " + r.err());
    await Bun.sleep(50);
  }
  return { code: JSON.parse(r.err().split("\n").find((l) => l.includes('"code"'))!).code as string, ...r };
}

await check("Go → two browsers + a device; one browser fails, the others finish", async () => {
  const data = sample(3 * 1024 * 1024 + 3);
  const file = join(tmp, "multi.bin");
  writeFileSync(file, data);
  const b1 = await page("/receive");
  const ctx2 = await browser.newContext();
  // The second browser's session connection fails (its code exchange works).
  await ctx2.addInitScript(() => {
    const orig = RTCPeerConnection.prototype.setRemoteDescription;
    let n = 0;
    RTCPeerConnection.prototype.setRemoteDescription = function (...a: Parameters<typeof orig>) {
      if (++n === 2) return Promise.reject(new Error("test: this recipient's connection fails"));
      return orig.apply(this, a);
    };
  });
  const b2 = await ctx2.newPage();
  await b2.goto(origin + "/receive");
  await b1.getByTestId("show-code").click();
  await b2.getByTestId("show-code").click();
  const dest = mkdtempSync(join(tmp, "multi-dest-"));
  const dev = await goCodeReceiver("mr", dest);
  const go = run("halyard", ["--state", join(tmp, "ms"), "send", "--json", "--server", ws, "--join", await codeOn(b1), "--join", await codeOn(b2), "--join", dev.code, file]);
  const dl = b1.waitForEvent("download", { timeout: 90000 });
  await b1.getByTestId("download").first().click({ timeout: 90000 });
  if (!readFileSync((await (await dl).path())!).equals(data)) throw new Error("browser 1 received different bytes");
  if ((await dev.done) !== 0) throw new Error("device recv failed: " + dev.err() + dev.out());
  if (!readFileSync(join(dest, "multi.bin")).equals(data)) throw new Error("the device received different bytes");
  await b2.getByTestId("error").waitFor({ timeout: 30000 });
  if ((await go.done) === 0) throw new Error("the sender reported success although a recipient failed");
  let parsed: { peers: { state: string }[] };
  try {
    parsed = JSON.parse(go.out());
  } catch {
    throw new Error("sender output: " + go.out() + go.err());
  }
  const states = parsed.peers.map((p) => p.state).sort();
  if (states.filter((st) => st === "completed").length !== 2 || states.length !== 3) throw new Error("recipient states: " + states.join(", "));
  await b1.context().close();
  await ctx2.close();
});

await check("browser → two devices with two codes", async () => {
  const data = sample(1024 * 1024 + 11);
  const d1 = mkdtempSync(join(tmp, "bm1-"));
  const d2 = mkdtempSync(join(tmp, "bm2-"));
  const r1 = await goCodeReceiver("bm1", d1);
  const r2 = await goCodeReceiver("bm2", d2);
  const p = await page("/send");
  await p.getByTestId("files").setInputFiles({ name: "two.bin", mimeType: "application/octet-stream", buffer: data });
  await p.getByTestId("code-input").fill(`${r1.code} ${r2.code}`);
  await p.getByTestId("join").click();
  for (const [r, d] of [[r1, d1], [r2, d2]] as const) {
    if ((await r.done) !== 0) throw new Error("recv failed: " + r.err());
    if (!readFileSync(join(d, "two.bin")).equals(data)) throw new Error("a device received different bytes");
  }
  await p.locator('[data-testid="recipient"][data-state="done"]').nth(1).waitFor({ timeout: 10000 });
  await p.context().close();
});

// ---- Taking only some files ----

/** A folder "trip" with two text files and a ZIP file far larger than what is taken from it. */
function trip(name: string): string {
  const dir = join(tmp, name, "trip");
  mkdirSync(join(dir, "in/beach"), { recursive: true });
  writeFileSync(join(dir, "a.txt"), "first");
  writeFileSync(join(dir, "b.txt"), "second");
  writeFileSync(join(dir, "in/big.bin"), randomBytes(6 << 20));
  writeFileSync(join(dir, "in/beach/sun.txt"), "warm");
  execFileSync("python3", ["-c", "import sys,zipfile;z=zipfile.ZipFile(sys.argv[1],'w',zipfile.ZIP_DEFLATED);z.write(sys.argv[2]+'/big.bin','big.bin');z.write(sys.argv[2]+'/beach/sun.txt','beach/sun.txt')", join(dir, "photos.zip"), join(dir, "in")]);
  rmSync(join(dir, "in"), { recursive: true });
  return dir;
}
const downloaded = async (p: Page) => {
  const out: Record<string, string> = {};
  for (const a of await p.getByTestId("download").all()) {
    const dl = p.waitForEvent("download", { timeout: 30000 });
    await a.click();
    out[(await a.textContent())!.trim().replace(/ \(.*$/, "")] = readFileSync((await (await dl).path())!, "utf8");
  }
  return out;
};
const same = (got: unknown, want: unknown) => {
  if (JSON.stringify(got) !== JSON.stringify(want)) throw new Error(`got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
};
/** Unticks everything, then ticks the rows with these labels. */
async function tickOnly(p: Page, labels: string[]) {
  const w = p.getByTestId("file-chooser");
  await w.getByLabel("Select all").click();
  if (await w.getByLabel("Select all").isChecked()) await w.getByLabel("Select all").click();
  for (const l of labels) await w.getByLabel(l, { exact: true }).click();
}

await check("Go → browser: some files, and one out of a ZIP file", async () => {
  const p = await page("/receive");
  await p.getByTestId("show-code").click();
  const go = run("halyard", ["--state", join(tmp, "gsome"), "send", "--json", "--server", ws, "--join", await codeOn(p), trip("some")]);
  await p.getByTestId("choose").click({ timeout: 60000 });
  await p.getByRole("button", { name: "Look inside photos.zip" }).click();
  await p.getByRole("button", { name: "Open beach" }).click({ timeout: 30000 });
  await tickOnly(p, ["b.txt", "sun.txt"]);
  if (process.env.HALYARD_DOC_SHOTS === "1") await p.screenshot({ path: join(root, "apps/docs/public/images/web-choose-files.png") }); // the docs' picture
  await p.getByTestId("chooser-take").click();
  await p.getByTestId("left").waitFor({ timeout: 30000 });
  same(await downloaded(p), { "trip/b.txt": "second", "trip/photos/beach/sun.txt": "warm" });
  if ((await go.done) !== 0) throw new Error("halyard send failed: " + go.err() + go.out());
  if (await p.getByTestId("get-more").count()) throw new Error("offers more, though the sender ended");
  await p.context().close();
});

/** Gives the row or file called name a new name. */
const rename = async (p: Page, name: string, to: string) => {
  await p.getByRole("button", { name: `Rename ${name}`, exact: true }).click();
  await p.getByLabel(`New name for ${name}`, { exact: true }).fill(to);
  await p.keyboard.press("Enter");
};

await check("Go → browser: renamed before it is saved, folders and ZIP contents too", async () => {
  const p = await page("/receive");
  await p.getByTestId("show-code").click();
  const go = run("halyard", ["--state", join(tmp, "gren"), "send", "--json", "--server", ws, "--join", await codeOn(p), "--rename", "trip=IMG", trip("ren")]);
  await p.getByTestId("choose").click({ timeout: 60000 });
  await p.getByRole("button", { name: "Look inside photos.zip" }).click();
  await p.getByRole("button", { name: "Open beach" }).click({ timeout: 30000 });
  await tickOnly(p, ["b.txt", "sun.txt"]);
  await rename(p, "IMG", "Holiday");
  await rename(p, "b.txt", "a.txt");
  await p.getByText("already something with this name").waitFor(); // a.txt is there
  await p.keyboard.press("Escape");
  if (!(await p.getByTestId("chooser-take").isVisible())) throw new Error("Escape closed the window, not only the field");
  await rename(p, "b.txt", "second.txt");
  await rename(p, "photos.zip", "pictures.zip");
  await rename(p, "sun.txt", "sunny.txt");
  await p.getByTestId("chooser-take").click();
  await p.getByTestId("left").waitFor({ timeout: 30000 });
  same(await downloaded(p), { "Holiday/second.txt": "second", "Holiday/pictures/beach/sunny.txt": "warm" });
  await go.done;
  // And once more when it is here.
  await rename(p, "second.txt", "last.txt");
  if ((await p.getByTestId("download").first().getAttribute("download")) !== "last.txt") throw new Error("the link saves it under the old name");
  await p.context().close();
});

await check("Go → browser: declined after a look into a ZIP file", async () => {
  const p = await page("/receive");
  await p.getByTestId("show-code").click();
  const go = run("halyard", ["--state", join(tmp, "gno"), "send", "--json", "--server", ws, "--join", await codeOn(p), trip("no")]);
  await p.getByTestId("choose").click({ timeout: 60000 });
  await p.getByRole("button", { name: "Look inside photos.zip" }).click();
  await p.getByRole("button", { name: "Open beach" }).waitFor({ timeout: 30000 });
  await p.getByRole("button", { name: "Cancel" }).click();
  await p.getByTestId("decline").click();
  await p.getByTestId("status").filter({ hasText: "Declined" }).waitFor({ timeout: 10000 });
  await go.done;
  if (!/declined/.test(go.out() + go.err())) throw new Error("the sender doesn't say it was declined: " + go.out() + go.err());
  await p.context().close();
});

await check("a waiting question and received files survive a resize and another start page", async () => {
  const p = await page("/");
  const recv = p.locator('[data-panel="receive"]');
  await recv.getByTestId("show-code").click();
  const go = run("halyard", ["--state", join(tmp, "gkeep"), "send", "--json", "--server", ws, "--join", await codeOn(p), trip("keep")]);
  await p.getByTestId("accept").waitFor({ timeout: 60000 });
  await p.setViewportSize({ width: 390, height: 800 });
  await p.setViewportSize({ width: 1280, height: 800 });
  await p.getByTestId("arrange").getByRole("button").click();
  await p.getByRole("menuitem", { name: "Start page" }).click();
  await p.getByRole("menuitemradio", { name: "Hoist" }).click();
  await p.getByTestId("layout-hoist").waitFor();
  await p.getByTestId("accept").click();
  await recv.getByTestId("download").nth(2).waitFor({ timeout: 30000 });
  if ((await go.done) !== 0) throw new Error("halyard send failed: " + go.err() + go.out());
  await p.setViewportSize({ width: 390, height: 800 });
  same(await recv.getByTestId("download").count(), 3);
  await p.context().close();
});

await check("browser → browser: some files, then the rest", async () => {
  const dir = trip("tabs");
  const r = await page("/receive");
  await r.getByTestId("show-code").click();
  const s = await page("/send");
  await s.getByTestId("files").setInputFiles(["a.txt", "b.txt", "photos.zip"].map((f) => join(dir, f)));
  await rename(s, "a.txt", "first.txt");
  await s.getByTestId("code-input").fill(await codeOn(r));
  await s.getByTestId("join").click();
  await r.getByTestId("choose").click({ timeout: 60000 });
  await tickOnly(r, ["first.txt"]);
  await r.getByTestId("chooser-take").click();
  await s.getByTestId("status").filter({ hasText: "some files left out" }).waitFor({ timeout: 30000 });
  await r.getByTestId("get-more").click({ timeout: 30000 });
  await r.getByTestId("file-chooser").getByLabel("b.txt", { exact: true }).click();
  await r.getByTestId("chooser-take").click();
  await r.getByTestId("download").nth(1).waitFor({ timeout: 30000 });
  same(await downloaded(r), { "first.txt": "first", "b.txt": "second" });
  await s.close({ runBeforeUnload: true }); // as a person closes a tab
  await r.getByTestId("get-more").click();
  await r.getByTestId("file-chooser").getByLabel("photos.zip", { exact: true }).click();
  await r.getByTestId("chooser-take").click();
  await r.getByTestId("file-chooser").getByTestId("problem").waitFor({ timeout: 10000 }); // the sender's tab is gone
  await r.context().close();
});

await check("browser → Go: only some files, one out of a ZIP file", async () => {
  const dir = trip("only");
  const p = await page("/send");
  await p.getByTestId("files").setInputFiles(["a.txt", "b.txt", "photos.zip"].map((f) => join(dir, f)));
  await p.getByTestId("show-code").click();
  const dest = mkdtempSync(join(tmp, "only-dest-"));
  const go = run("halyard", ["--state", join(tmp, "gonly"), "recv", "--listen", "127.0.0.1:0", "--server", ws, "--join", await codeOn(p), "--dest", dest, "--only", "b.txt", "--only", "photos.zip/beach/*"]);
  if ((await go.done) !== 0) throw new Error("halyard recv failed: " + go.err() + go.out());
  same([readFileSync(join(dest, "b.txt"), "utf8"), readFileSync(join(dest, "photos/beach/sun.txt"), "utf8"), existsSync(join(dest, "a.txt"))], ["second", "warm", false]);
  await p.getByTestId("status").filter({ hasText: "Done" }).waitFor({ timeout: 10000 });
  await p.context().close();
});

// ---- What the UI tells users ----

await check("self-host server: no demo limits, honest browser limits", async () => {
  const p = await page("/");
  await p.getByTestId("browser-limits").click();
  const enc = await p.getByTestId("encryption").textContent();
  if (!/Always private/.test(enc ?? "") || !/end-to-end encryption/.test(enc ?? "")) throw new Error("encryption copy: " + enc);
  if (await p.getByTestId("demo-limits").count()) throw new Error("demo limits shown on a self-hosted server");
  if (await p.getByTestId("server-unreachable").count()) throw new Error("server reported unreachable");
  await p.context().close();
});

await check("demo server: limits shown", async () => {
  const dport = await freePort();
  run("halyard-server", ["-profile", "demo", "-listen", `127.0.0.1:${dport}`, "-stun_listen", `127.0.0.1:${await freePort()}`, "-data_dir", join(tmp, "demo"), "-web_dir", join(root, "apps/web/.output/public")]);
  for (let i = 0; !(await fetch(`http://127.0.0.1:${dport}/healthz`).then((r) => r.ok, () => false)); i++) {
    if (i > 100) throw new Error("demo server did not start");
    await Bun.sleep(100);
  }
  const p = await (await browser.newContext()).newPage();
  await p.goto(`http://127.0.0.1:${dport}/send`);
  const text = await p.getByTestId("demo-limits").textContent({ timeout: 10000 });
  if (!/public trial server/.test(text ?? "") || !/per transfer/.test(text ?? "")) throw new Error("demo copy: " + text);
  await p.context().close();
});

await check("unreachable server explained, no LAN-only mode", async () => {
  const ctx = await browser.newContext();
  await ctx.route("**/v1/config", (r) => r.abort());
  await ctx.routeWebSocket(/\/v1\/ws/, (ws) => ws.close());
  const p = await ctx.newPage();
  await p.goto(origin + "/receive");
  const banner = await p.getByTestId("server-unreachable").textContent({ timeout: 10000 });
  if (!/Can't reach the Halyard server/.test(banner ?? "")) throw new Error("banner: " + banner);
  await p.getByTestId("show-code").click();
  const err = await p.getByTestId("error").textContent({ timeout: 10000 });
  if (!/cannot reach the Halyard server/.test(err ?? "")) throw new Error("error: " + err);
  await ctx.close();
});

// ---- Link drops (tus upload / Range download), interrupted and resumed ----

const opfsSize = (p: Page, name: string) =>
  p.evaluate(async (n) => (await (await (await navigator.storage.getDirectory()).getFileHandle(n)).getFile()).size, name);

await check("Go drop → browser, download interrupted and resumed after reload", async () => {
  const data = randomBytes(10 * 1024 * 1024 + 99); // incompressible: the drop is about this big
  const file = join(tmp, "drop-go.bin");
  writeFileSync(file, data);
  const go = run("halyard", ["--state", join(tmp, "gd"), "drop", "send", "--json", "--server", ws, file]);
  if ((await go.done) !== 0) throw new Error("halyard drop send failed: " + go.err() + go.out());
  const link = JSON.parse(go.out()).link as string;
  const id = new URL(link).pathname.split("/").pop()!;
  const p = await (await browser.newContext({ acceptDownloads: true })).newPage();
  // The first download stops after 5 MiB, as a dropped connection would.
  await p.route("**/v1/drops/*", async (route) => {
    const r = await route.fetch();
    await route.fulfill({ status: 200, headers: { "content-type": "application/octet-stream" }, body: (await r.body()).subarray(0, 5 << 20) });
  });
  await p.goto(link);
  await p.getByTestId("error").waitFor({ timeout: 30000 });
  const kept = await opfsSize(p, `drop-down-${id}`);
  if (kept < 4 << 20) throw new Error(`only ${kept} bytes kept after the interruption`);
  await p.unroute("**/v1/drops/*");
  const ranges: string[] = [];
  p.on("request", (r) => r.url().includes("/v1/drops/") && ranges.push(r.headers()["range"] ?? ""));
  await p.reload();
  const dl = p.waitForEvent("download", { timeout: 60000 });
  await p.getByTestId("download").first().click({ timeout: 60000 });
  const got = readFileSync((await (await dl).path())!);
  if (!got.equals(data)) throw new Error(`received ${got.length} bytes, want ${data.length} identical`);
  if (ranges[0] !== `bytes=${kept}-`) throw new Error(`after the reload the browser asked for ${JSON.stringify(ranges[0])}, want bytes=${kept}-`);
  await p.context().close();
});

await check("compressed Go drop opens in the browser", async () => {
  const data = sample(2 * 1024 * 1024);
  const file = join(tmp, "drop-z.bin");
  writeFileSync(file, data);
  const go = run("halyard", ["--state", join(tmp, "gd"), "drop", "send", "--json", "--server", ws, file]);
  if ((await go.done) !== 0) throw new Error("halyard drop send failed: " + go.err());
  const p = await page(new URL(JSON.parse(go.out()).link).pathname + new URL(JSON.parse(go.out()).link).hash);
  const dl = p.waitForEvent("download", { timeout: 60000 });
  await p.getByTestId("download").first().click({ timeout: 60000 });
  if (!readFileSync((await (await dl).path())!).equals(data)) throw new Error("content differs");
  if (!(Number(await p.locator("[data-compressed]").getAttribute("data-compressed")) > 0)) throw new Error("no compressed chunks");
  await p.context().close();
});

await check("browser drop → Go, upload interrupted and resumed after reload", async () => {
  const data = randomBytes(10 * 1024 * 1024 + 5);
  const p = await page("/send");
  await p.getByTestId("files").setInputFiles({ name: "browser-drop.bin", mimeType: "application/octet-stream", buffer: data });
  // The second upload request hangs, as on a stalled connection; then the page reloads.
  let patches = 0;
  let stalled!: () => void;
  const stall = new Promise<void>((r) => (stalled = r));
  await p.route("**/v1/drops/*", async (route) => {
    if (route.request().method() === "PATCH" && ++patches === 2) {
      stalled();
      return; // never answered
    }
    await route.continue();
  });
  await p.getByTestId("create-link").click();
  await stall;
  await p.unrouteAll({ behavior: "ignoreErrors" });
  const offsets: string[] = [];
  p.on("request", (r) => r.method() === "PATCH" && offsets.push(r.headers()["upload-offset"] ?? ""));
  await p.reload();
  await p.getByTestId("resume-upload").click({ timeout: 10000 });
  const link = (await p.getByTestId("drop-link").textContent({ timeout: 60000 }))!.trim();
  if (!(Number(offsets[0]) > 0)) throw new Error(`the resumed upload started at offset ${offsets[0]}`);
  const dest = mkdtempSync(join(tmp, "drop-dest-"));
  const go = run("halyard", ["--state", join(tmp, "gg"), "drop", "get", "--dest", dest, link]);
  if ((await go.done) !== 0) throw new Error("halyard drop get failed: " + go.err() + go.out());
  if (!readFileSync(join(dest, "browser-drop.bin")).equals(data)) throw new Error("Go received different bytes");
  await p.context().close();
});

await browser.close();
for (const c of children) c.kill();
process.exit(failures ? 1 : 0);
