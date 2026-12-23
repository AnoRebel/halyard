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

  it("removes the forms that slipped through before: short IPv6, C:/ and spaced paths, other quotes, tokens, hosts", () => {
    const cases: [string, string][] = [
      ["connect ::1 refused", "::1"],
      ["dial fe80::1%eth0 failed", "fe80::1"],
      ["no route to 2001:db8::1", "2001:db8::1"],
      ["listen [::1]:8080", "8080"],
      ["peer [fd7a:115c:a1e0::b240]:443 gone", "fd7a"],
      ["open C:/Users/ada/notes.txt", "ada"],
      ["open file:///C:/Users/ada/x", "ada"],
      ["open C:\\Users\\Ada Lovelace\\Desktop\\a.pdf", "Lovelace"],
      ["read /home/ada/My Documents/tax.pdf", "Documents"],
      ["read /opt/halyard/state/peers.json", "halyard/state"],
      ["share \\\\nas\\family photos\\2026", "photos"],
      ["named \u201cAda\u2019s laptop\u201d", "Ada"],
      ["named \u2018Ada laptop\u2019", "Ada"],
      ["named 'Ada laptop'", "Ada"],
      ["named `Ada laptop`", "Ada"],
      ['named "Ada\nlaptop"', "Ada"],
      ["token eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJhIn0.sig", "eyJ"],
      ["Authorization: Bearer abc123", "abc123"],
      ["key ab12cd34ef56gh78ij90", "ab12cd34ef56gh78ij90"],
      ["lookup myserver.tail1234.ts.net failed", "tail1234"],
      ["dial relay.example.com:443", "relay"],
      ["dial nas.lan", "nas"],
      ["dial build-box.corp:7000", "build-box"],
    ];
    for (const [text, secret] of cases) expect(redact(text), text).not.toContain(secret);
  });

  it("removes the forms the fourth review found", () => {
    const long = "Ada " + "x".repeat(600);
    const cases: [string, string][] = [
      [`named "${long}"`, "xxxxxxxxxx"],
      ['named "Ada \\"Lovelace\\""', "Lovelace"],
      ["named &quot;Ada&quot;", "Ada"],
      ["named 'Ada\nlaptop'", "laptop"],
      ["device 'Ada' not found", "Ada"],
      ["device 'my-laptop' gone", "my-laptop"],
      ["wrong 'mysecretpassword'", "mysecretpassword"],
      ["open C:\\Program Files (x86)\\Halyard\\x.log", "x86"],
      ["read /home/ada/My Documents (copy)/tax.pdf", "tax.pdf"],
      ["read /home/ada/Ada's/tax.pdf", "tax.pdf"],
      ["read ./notes/ada.txt", "ada.txt"],
      ["read notes/ada/tax.pdf", "tax.pdf"],
      ["share //nas/family/photos", "family"],
      ["peer ::ffff:192.0.2.1 gone", "ffff"],
      ["peer 2001:db8::192.0.2.1 gone", "2001"],
      ["dial foo.ai", "foo"],
      ["dial box.gg", "box"],
      ["dial relay.example.sh", "relay"],
      ["dial my_host.local", "my_host"],
      ["dial tcp: lookup myserver: no such host", "myserver"],
      ["key AbCdEfGh12345678", "AbCdEfGh12345678"],
      ["key ab+cd/ef=12gh34ij56kl78", "ab+cd"],
      ["API_KEY=secretvalue", "secretvalue"],
      ["password: hunter2", "hunter2"],
      ["eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJhIn0.c2ln==", "c2ln"],
    ];
    for (const [text, secret] of cases) expect(redact(text), text).not.toContain(secret);
  });

  it("removes the forms the fifth review found", () => {
    const cases: [string, string][] = [
      ['{"token":"abc123"}', "abc123"],
      ['password="hunter 2"', "hunter"],
      ["Authorization: Basic dXNlcjpwYXNz", "dXNlcjpwYXNz"],
      ["passphrase=correcthorse", "correcthorse"],
      ["eyJhbGciOiJSU0EifQ.aaa.bbb.ccc.ddd", "ddd"],
      ["key ab~cd~ef12gh34ij56", "ab~cd"],
      ["named &#34;Ada&#34;", "Ada"],
      ["named &#39;Ada&#39;", "Ada"],
      ["named \u201eAda\u201c", "Ada"],
      ["named \u00abAda\u00bb", "Ada"],
      ["named 'Ada \\'Lovelace\\''", "Lovelace"],
      ["named 'Ada's laptop'", "laptop"],
      ["named `Ada \\` laptop`", "laptop"],
      ["reading 'Ada laptop'", "Ada"],
      ["dial relay.example.app", "relay"],
      ["dial box.invalid", "box"],
      ["dial myhost.localhost", "myhost"],
      ["dial myserver", "myserver"],
      ["connect nas", "nas"],
      ["no host myserver", "myserver"],
      ["open \\Users\\ada\\x", "ada"],
      ["open ~ada/notes", "ada"],
      ["open ///foo/ada/x", "ada"],
      ["open /My Documents/ada.txt", "Documents"],
      ["open notes/ada/files", "ada"],
      ["peer ::ffff:192.0.2.1%eth0", "eth0"],
      ["accessToken=abc123", "abc123"],
      ['{"clientSecret":"s3cr3t"}', "s3cr3t"],
      ["X-Api-Key: zzz999", "zzz999"],
      ["API_KEY=qqq111", "qqq111"],
      ["Authorization: Basic dXNlcjpwYXNz", "dXNlcjpwYXNz"],
    ];
    for (const [text, secret] of cases) expect(redact(text), text).not.toContain(secret);
  });

  it("keeps the reason after a path and ordinary words that look like keys or hosts", () => {
    expect(redact("open /home/ada/x: permission denied")).toBe("open <path>: permission denied");
    expect(redact("run build.sh and libssl.so")).toBe("run build.sh and libssl.so");
    expect(redact("keyboard: none, author: x, secretary: y")).toBe("keyboard: none, author: x, secretary: y");
    expect(redact("dial tcp: i/o timeout")).toBe("dial tcp: i/o timeout");
  });

  it("keeps a frame's file name when its folders have spaces and brackets", () => {
    const e = new Error("x");
    e.stack = ["Error: x", "    at fn (C:\\Program Files (x86)\\App\\x.js:1:2)", "    at g (src/foo (1).js:3:4)", "    h@https://h.example/_nuxt/entry.js:5:6"].join("\n");
    const { body } = reportText({ app: "web", version: "0.1.0", where: "Send", error: e });
    expect(body).toContain("at fn (x.js:1:2)");
    expect(body).toContain("at g (foo (1).js:3:4)");
    expect(body).toContain("h@entry.js:5:6");
    expect(body).not.toMatch(/Program Files|src\/|h\.example/);
  });

  it("keeps only the file name of a frame, whatever came before it", () => {
    const e = new Error("x");
    e.stack = ["Error: x", "    at fn (src/pages/send.vue:1:2)", "    at g (/home/ada/app/entry.js:3:4)", "    at h (C:\\Users\\ada\\app\\x.js:5:6)"].join("\n");
    const { body } = reportText({ app: "web", version: "0.1.0", where: "Send", error: e });
    expect(body).toContain("send.vue:1:2");
    expect(body).toContain("entry.js:3:4");
    expect(body).toContain("x.js:5:6");
    expect(body).not.toMatch(/ada|src\/pages/);
  });

  it("keeps code words and bundle positions a fix needs", () => {
    expect(redact("Cannot read properties of undefined (reading 'length')")).toContain("'length'");
    expect(redact("state.peers.map is not a function")).toBe("state.peers.map is not a function");
    expect(redact("at entry.C9.js:1:2000")).toBe("at entry.C9.js:1:2000");
    expect(redact("at 12:34:56")).toBe("at 12:34:56");
  });

  it("redacts and shortens the error's name too", () => {
    const e = Object.assign(new Error("x"), { name: "Failed for ada@example.org " + "y".repeat(200) });
    const { title, body } = reportText({ app: "web", version: "0.1.0", where: "Send", error: e });
    expect(title + body).not.toContain("ada@example.org");
    expect(title.length).toBeLessThanOrEqual(120);
    expect(body).not.toContain("y".repeat(61));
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
