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
const tlds = "com|net|org|io|dev|co|me|xyz|cloud|info|biz|eu|uk|de|fr|nl|ch|se|no|jp|in|ru|us|ca|au|ai|gg|sh|so|to|tv|ly|cc|tech|online|site|store|tools|space|website|onion|local|lan|home|internal|localdomain|arpa|test|example";
const hex = "[0-9a-f]{1,4}";
const ipv4 = String.raw`(?:\d{1,3}\.){3}\d{1,3}`;
const code = "(?:[mc]?js|ts|vue|css|map|json|wasm|html|go)";

const rules: [RegExp, string | ((m: string, ...g: string[]) => string)][] = [
  [/halyard1:[\w.~+/=-]+/g, "<ticket>"],
  [/halyard:\/\/\S+/g, "<link>"],
  [/\bBearer\s+\S+/gi, "Bearer <token>"],
  [/\beyJ[\w-]*\.[\w-]*\.[\w-]*=*/g, "<token>"],
  // key=value and key: value where the key says it is secret.
  [/\b([\w-]*(?:key|token|secret|passw(?:or)?d|pwd|auth\w*|cookie|session)[\w-]*)(\s*[=:]\s*)(?!<)[^\s,;]+/gi, "$1$2<secret>"],
  [/[\w.+-]+@[\w-]+(\.[\w-]+)+/g, "<email>"],
  [/\b(?:https?|wss?|file):\/\/\S+/gi, "<url>"],
  [/\[[0-9a-f:.]+(?:%[\w.]+)?\](?::\d+)?/gi, "<ip>"],
  [new RegExp(String.raw`(?<![\w:])(?:[0-9a-f]{0,4}:){2,6}${ipv4}\b`, "gi"), "<ip>"],
  [new RegExp(String.raw`\b${ipv4}(?::\d+)?\b`, "g"), "<ip>"],
  [new RegExp(String.raw`(?<![\w:])(?:(?:${hex}:){3,7}${hex}|(?:${hex}(?::${hex})*)?::(?:${hex}(?::${hex})*)?)(?:%[\w.]+)?(?![\w:])`, "gi"), "<ip>"],
  // A path runs to the next double quote, backtick or line end: spaces,
  // brackets and apostrophes in folder names don't end it.
  [/(?:\b[A-Za-z]:[\\/]|\\\\|(?<![:\w/])\/\/(?=[\w.-]+\/))[^\n"`<>|]*/g, "<path>"],
  [/(?:~|(?<![\w.:/<>])\/[\w.-]+)\/[^\n"`<>|]*/g, "<path>"],
  [/(?<![\w<.])\.{1,2}[\\/][^\s"`<>|]+/g, "<path>"],
  [/\b[\w.-]+(?:[\\/][\w.-]+)+\.[a-z0-9]{1,8}\b/gi, "<path>"],
  [/\b(lookup|resolve|resolving)\s+(?!<)[\w.-]+/gi, "$1 <host>"],
  [new RegExp(String.raw`\b(?:[\w-]+\.)+(?:${tlds})\b(?::\d+)?`, "gi"), "<host>"],
  // A host with a port, but not a bundle file's position (entry.js:12).
  [new RegExp(String.raw`\b(?:[\w-]+\.)+(?!${code}\b)[a-z][\w-]*:\d+\b`, "gi"), "<host>"],
  [/\b\d{1,4}(?:-\d{4}){1,2}\b/g, "<code>"],
  [/\b[a-z2-7]{4}(?:-[a-z2-7]{4}){3,}\b/g, "<device>"],
  [/\b[a-z2-7]{24,}\b/g, "<device>"],
  [/\b[A-Za-z0-9+/_-]{32,}={0,2}/g, "<token>"],
  [/(?<![\w+/=-])(?=[\w+/=-]*\d)(?=[\w+/=-]*[A-Za-z])[\w+/=-]{16,}/g, "<token>"],
  [/"(?:[^"\\]|\\.)*"/g, '"<text>"'],
  [/&quot;[\s\S]*?&quot;/g, "&quot;<text>&quot;"],
  [/[\u201c\u201e][^\u201d]*\u201d/g, "\u201c<text>\u201d"],
  [/[\u2018\u201a][^\u2019]*\u2019/g, "\u2018<text>\u2019"],
  [/`[^`]*`/g, "`<text>`"],
  [/(\b(?:reading|setting|property|module|export|method|function)\s+)?'([^']*)'/g, (m, pre, inner) => (pre && codeName.test(inner) ? m : `${pre ?? ""}'<text>'`)],
];

/** Removes anything private from text meant for a public issue. */
export function redact(text: string): string {
  return rules.reduce((t, [re, to]) => t.replace(re, to as string), text);
}

// Stack frames keep only the bundle file and position (no host, no folders),
// then the rest of the frame is redacted like any text.
function frames(stack: string): string {
  return stack
    .split("\n")
    .slice(1, 16)
    // Any URL or folder before a file's position is dropped: only the file name stays.
    .map((l) => redact(l.trim().replace(/[^\s(]*[\\/]([^\\/\s()]+:\d+:\d+)/g, "$1")))
    .join("\n");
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
