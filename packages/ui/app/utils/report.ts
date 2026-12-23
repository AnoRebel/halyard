// Problem reports: a prefilled GitHub issue with only what a fix needs.
// Everything that could identify a person, a device, a network or a file is
// replaced before the report is shown: addresses, codes, keys, links, paths
// and quoted names. The person sees the report before anything is sent, and
// GitHub lets them edit it again.

export const ISSUES_URL = "https://github.com/AnoRebel/halyard/issues/new";

export interface Report {
  app: "web" | "desktop";
  version: string;
  where: string; // which part of the app failed, e.g. "Send panel"
  page?: string; // the route's name, never its path or query
  error: unknown;
}

// A single-quoted name stays only where JavaScript errors name code that
// way ("reading 'length'"): a fix needs it. Other quoted text is replaced.
const codeName = /^[A-Za-z_$][\w$]*(?:\.[A-Za-z_$][\w$]*)*$/;
// Endings that make a dotted word a host name. File endings (.sh, .so) and
// code words (.map, .length) are left out on purpose.
const tlds = "com|net|org|io|dev|app|co|me|xyz|cloud|info|biz|eu|uk|de|fr|nl|ch|se|no|jp|in|ru|us|ca|au|ai|gg|to|tv|ly|cc|tech|online|site|store|tools|space|website|network|club|mobi|pro|top|live|life|world|digital|systems|zone|host|onion|local|localhost|lan|home|internal|localdomain|invalid|arpa|test|example";
const hex = "[0-9a-f]{1,4}";
const ipv4 = String.raw`(?:\d{1,3}\.){3}\d{1,3}`;
const zone = String.raw`(?:%[\w.]+)?`;
const code = "(?:[mc]?js|ts|vue|css|map|json|wasm|html|go)";
// A path ends at a quote, a bracket that closes it, the line's end, or ": "
// (where an error usually gives its reason).
const pathRest = String.raw`[^\n"\x60<>|]*?(?=: |[\n"\x60<>|]|$)`;
// A name that says it is secret: the word on its own (api_key, API_KEY) or
// as a capitalised part of a longer name (accessToken, X-Api-Key), but not
// inside an ordinary word (keyboard, author, monkey). Case matters here.
const secretWords = ["key", "token", "secret", "passw(?:or)?d", "passphrase", "credentials?", "pwd", "auth", "authorization", "cookie", "session"];
const cap = (w: string) => w[0]!.toUpperCase() + w.slice(1);
const secretKey = String.raw`[\w-]*(?:(?<![A-Za-z])(?:${secretWords.join("|")})(?![a-z])|(?<![A-Za-z])(?:${secretWords.map((w) => w.toUpperCase()).join("|")})(?![A-Z])|(?:${secretWords.map(cap).join("|")})(?![a-z]))[\w-]*`;

const rules: [RegExp, string | ((m: string, ...g: string[]) => string)][] = [
  [/halyard1:[\w.~+/=-]+/g, "<ticket>"],
  [/halyard:\/\/\S+/g, "<link>"],
  [/\b(Bearer|Basic|Digest)\s+\S+/gi, "$1 <token>"],
  [/\beyJ[\w-]*(?:\.[\w-]*){2,4}=*/g, "<token>"],
  // key=value and key: value where the key says it is secret, quoted or not.
  [new RegExp(String.raw`(["']?)\b(${secretKey})\1(\s*[=:]\s*)(?!<)(?:"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|[^\s,;}]+)`, "g"), "$1$2$1$3<secret>"],
  [/[\w.+-]+@[\w-]+(\.[\w-]+)+/g, "<email>"],
  [/\b(?:https?|wss?|file):\/\/\S+/gi, "<url>"],
  [/\[[0-9a-f:.]+(?:%[\w.]+)?\](?::\d+)?/gi, "<ip>"],
  [new RegExp(String.raw`(?<![\w:])(?:[0-9a-f]{0,4}:){2,6}${ipv4}${zone}\b`, "gi"), "<ip>"],
  [new RegExp(String.raw`\b${ipv4}(?::\d+)?\b`, "g"), "<ip>"],
  [new RegExp(String.raw`(?<![\w:])(?:(?:${hex}:){3,7}${hex}|(?:${hex}(?::${hex})*)?::(?:${hex}(?::${hex})*)?)${zone}(?![\w:])`, "gi"), "<ip>"],
  [new RegExp(String.raw`(?:\b[A-Za-z]:[\\/]|\\\\|(?<![\w\\])\\(?=[\w.-]+\\)|(?<![:\w/])\/\/(?=[\w.-]+\/))${pathRest}`, "g"), "<path>"],
  [new RegExp(String.raw`(?:~[\w.-]*|(?<![\w.:<>])\/+[\w.-]+(?: [\w.-]+)*)\/${pathRest}`, "g"), "<path>"],
  [/(?<![\w<.])\.{1,2}[\\/][^\s"`<>|]+/g, "<path>"],
  [/\b[\w.-]+(?:[\\/][\w.-]+)+\.[a-z0-9]{1,8}\b/gi, "<path>"],
  [/\b[\w.-]+(?:\/[\w.-]+){2,}/g, "<path>"],
  [/\b(lookup|resolve|resolving|dial|connect(?:ing)?(?: to)?|ping|host)\s+(?!(?:tcp|udp|quic|ip[46]?|to|failed|error|is|was|not|unreachable|refused)\b)(?!<)[\w.-]+/gi, "$1 <host>"],
  [new RegExp(String.raw`\b(?:[\w-]+\.)+(?:${tlds})\b(?::\d+)?`, "gi"), "<host>"],
  // A host with a port, but not a bundle file's position (entry.js:12).
  [new RegExp(String.raw`\b(?:[\w-]+\.)+(?!${code}\b)[a-z][\w-]*:\d+\b`, "gi"), "<host>"],
  [/\b\d{1,4}(?:-\d{4}){1,2}\b/g, "<code>"],
  [/\b[a-z2-7]{4}(?:-[a-z2-7]{4}){3,}\b/g, "<device>"],
  [/\b[a-z2-7]{24,}\b/g, "<device>"],
  [/\b[A-Za-z0-9+/_-]{32,}={0,2}/g, "<token>"],
  [/(?<![\w+/=~-])(?=[\w+/=~-]*\d)(?=[\w+/=~-]*[A-Za-z])[\w+/=~-]{16,}/g, "<token>"],
  [/"(?:[^"\\]|\\.)*"/g, '"<text>"'],
  [/&quot;[\s\S]*?&quot;/g, "&quot;<text>&quot;"],
  [/&#34;[\s\S]*?&#34;/g, "&#34;<text>&#34;"],
  [/&#39;[\s\S]*?&#39;/g, "&#39;<text>&#39;"],
  [/\u201e[^\u201c\u201d]*[\u201c\u201d]/g, "\u201e<text>\u201c"],
  [/\u201c[^\u201d]*\u201d/g, "\u201c<text>\u201d"],
  [/[\u2018\u201a][^\u2019]*\u2019/g, "\u2018<text>\u2019"],
  [/\u00ab[^\u00bb]*\u00bb/g, "\u00ab<text>\u00bb"],
  [/\u2039[^\u203a]*\u203a/g, "\u2039<text>\u203a"],
  [/`(?:[^`\\]|\\.)*`/g, "`<text>`"],
  [/(\b(?:reading|setting|property)\s+)?'((?:[^'\\]|\\.)*)'/g, (m, pre, inner) => (pre && codeName.test(inner) ? m : `${pre ?? ""}'<text>'`)],
  // What follows an apostrophe inside a single-quoted name ('Ada's laptop').
  [/'<text>'[^'\n]{1,80}'/g, "'<text>'"],
];

/**
 * Replaces what it recognises as private (addresses, hosts, links, codes,
 * keys, paths, quoted text) in text meant for a public issue. It can't
 * recognise everything: the person reads the report before posting it.
 */
export function redact(text: string): string {
  return rules.reduce((t, [re, to]) => t.replace(re, to as string), text);
}

// A stack frame keeps its function and the file name and position of its
// location; the folders, host or address before the file name are dropped,
// spaces and brackets in them included.
function frame(line: string): string {
  const l = line.trim();
  const at = /:\d+:\d+\)?$/.exec(l);
  if (!at) return redact(l);
  const loc = l.endsWith(")") ? l.indexOf(" (") + 2 : Math.max(l.indexOf("@") + 1, /^at\s+/.test(l) ? l.indexOf(" ") + 1 : 0);
  if (loc <= 1 && !l.startsWith("at ") && !l.includes("@")) return redact(l);
  const where = l.slice(loc, at.index);
  const file = where.slice(Math.max(where.lastIndexOf("/"), where.lastIndexOf("\\")) + 1);
  return `${redact(l.slice(0, loc))}${redact(file)}${l.slice(at.index)}`;
}

function frames(stack: string): string {
  return stack.split("\n").slice(1, 16).map(frame).join("\n");
}

const field = (e: unknown, k: "name" | "message" | "stack") => (e && typeof e === "object" && k in e ? String((e as Record<string, unknown>)[k] ?? "") : k === "message" ? String(e) : "");

// The operating system and browser family with its major version only.
export function platform(ua = typeof navigator === "undefined" ? "" : navigator.userAgent): string {
  const os = /Windows/.test(ua) ? "Windows" : /Android/.test(ua) ? "Android" : /iPhone|iPad/.test(ua) ? "iOS" : /Mac OS X/.test(ua) ? "macOS" : /Linux/.test(ua) ? "Linux" : "unknown";
  const b = ["Edg", "Firefox", "Chrome", "Version"].map((n) => ua.match(new RegExp(`(${n})/(\\d+)`))).find(Boolean);
  const name = !b ? "unknown" : b[1] === "Edg" ? "Edge" : b[1] === "Version" ? "Safari/WebKit" : b[1];
  return `${os}, ${name}${b ? " " + b[2] : ""}`;
}

/** The issue's title and body, already redacted. */
export function reportText(r: Report, ua?: string, withStack = true): { title: string; body: string } {
  const message = redact(field(r.error, "message")).slice(0, 300);
  const name = redact(field(r.error, "name") || "Error").slice(0, 60);
  const stack = withStack ? frames(field(r.error, "stack")) : "";
  const body = [
    "## What happened",
    "",
    "<!-- What were you doing when it failed? Leave out names, codes and addresses. -->",
    "",
    "## Error",
    "",
    `- App: ${r.app} ${r.version || "unknown version"}`,
    `- Where: ${redact(r.where)}${r.page ? ` (page: ${redact(r.page)})` : ""}`,
    `- Platform: ${platform(ua)}`,
    `- Error: ${name}: ${message}`,
    ...(stack ? ["", "```", stack, "```"] : []),
    "",
    "_Made by Halyard's report button: addresses, codes, keys, links, paths and quoted names were removed before it was shown._",
  ].join("\n");
  return { title: `${r.app}: ${name} in ${redact(r.where)}`.slice(0, 120), body };
}

/** The new-issue link, kept short enough for every browser. */
export function issueUrl(r: Report, ua?: string): string {
  const url = (withStack: boolean) => {
    const { title, body } = reportText(r, ua, withStack);
    return `${ISSUES_URL}?${new URLSearchParams({ title, labels: "bug", body })}`;
  };
  const full = url(true);
  return full.length <= 7500 ? full : url(false); // too long for some browsers: leave the stack out
}
