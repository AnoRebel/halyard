import { describe, expect, it } from "vitest";
import { issueUrl, platform, redact, reportText } from "../app/utils/report";

describe("problem reports", () => {
  it("removes anything that could identify a person, device, network or file", () => {
    const private_ = [
      "ada@example.org",
      "192.168.1.20:47474",
      "fd7a:115c:a1e0:ab12:4843:cd96:6258:b240",
      "https://relay.example.com/v1/ws?token=abc",
      "wss://relay.example.com/v1/ws",
      "halyard1:eyJ2IjoxLCJhIjpbIjEwLjAuMC4yIl19",
      "halyard://receive?c=17-4821-7703&s=x",
      "17-4821-7703",
      "4821-7703",
      "dlva-gdcj-4jrh-4re7-qanv-w2hn-7f55-p3hz",
      "un24lb5vabn5pj3thj7mxshg7urzelib",
      "/home/ada/Documents/tax-2026.pdf",
      "C:\\Users\\ada\\Desktop\\plan.docx",
      "~/secret.txt",
      "c2VjcmV0LWtleS1tYXRlcmlhbC1zaG91bGQtbmV2ZXItbGVhaw==",
      '"Ada\'s laptop"',
    ];
    const out = redact(`failed: ${private_.join(" | ")}`);
    for (const p of private_) expect(out).not.toContain(p.replace(/^"|"$/g, ""));
    expect(out).toContain("<email>");
    expect(out).toContain("<ip>");
    expect(out).toContain("<code>");
    expect(out).toContain("<path>");
  });

  it("keeps what a fix needs: the error, where, the version, the bundle frames", () => {
    const e = new TypeError("Cannot read properties of undefined (reading 'length')");
    e.stack = [
      "TypeError: Cannot read properties of undefined (reading 'length')",
      "    at setup (http://127.0.0.1:8080/_nuxt/DesktopStation.Bx1.js:12:345)",
      "    at callWithErrorHandling (wails://wails/assets/_nuxt/entry.C9.js:1:2000)",
    ].join("\n");
    const { title, body } = reportText({ app: "desktop", version: "0.1.0", where: "Station", page: "index", error: e }, "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/605.1.15 Version/18 Safari/605");
    expect(title).toBe("desktop: TypeError in Station");
    expect(body).toContain("desktop 0.1.0");
    expect(body).toContain("(reading 'length')");
    expect(body).toContain("at setup (DesktopStation.Bx1.js:12:345)");
    expect(body).toContain("entry.C9.js:1:2000");
    expect(body).toContain("Linux, Safari/WebKit 18");
    expect(body).not.toMatch(/127\.0\.0\.1|wails:\/\//);
  });

  it("reports the OS and browser family with only the major version", () => {
    expect(platform("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0.6778.86 Safari/537.36 Edg/131.0.2903.70")).toBe("Windows, Edge 131");
    expect(platform("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7; rv:133.0) Gecko/20100101 Firefox/133.0")).toBe("macOS, Firefox 133");
  });

  it("builds a new-issue link that stays short, leaving the stack out if it must", () => {
    const e = new Error("boom");
    e.stack = "Error: boom\n" + Array.from({ length: 15 }, (_, i) => `    at f${i} (http://x/_nuxt/${"a".repeat(600)}.js:1:${i})`).join("\n");
    const url = issueUrl({ app: "web", version: "0.1.0", where: "Send", error: e });
    expect(url.startsWith("https://github.com/AnoRebel/halyard/issues/new?")).toBe(true);
    expect(url.length).toBeLessThanOrEqual(7500);
    const body = new URL(url).searchParams.get("body")!;
    expect(body).toContain("Error: boom");
    expect(new URL(url).searchParams.get("labels")).toBe("bug");
  });
});
