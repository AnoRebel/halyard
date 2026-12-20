// Browser ↔ Go one-shot code transfers through a real halyard-server, over
// WebRTC. Covers server-and-web-app 4.3 and discovery-and-transports 5.2.
// Needs bin/halyard and bin/halyard-server (bun run build:cli build:server)
// and the web build (bun run build:web).
// Usage: bun tests/e2e/code-transfer.ts
// HALYARD_CHROMIUM=/path/to/chrome uses an installed browser instead of
// Playwright's own (`bunx playwright install chromium-headless-shell`).
import { spawn, type ChildProcess } from "node:child_process";
import { randomBytes } from "node:crypto";
import { mkdtempSync, readFileSync, writeFileSync } from "node:fs";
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
  for (let o = 0; o < size; o += 4096) (o / 4096) % 3 ? b.fill(`halyard ${o} `, o, Math.min(o + 4096, size)) : randomBytes(Math.min(4096, size - o)).copy(b, o);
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
  const go = run("halyard", ["--state", join(tmp, "gr"), "recv", "--server", ws, "--join", code, "--dest", dest]);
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

await browser.close();
for (const c of children) c.kill();
process.exit(failures ? 1 : 0);
