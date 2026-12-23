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

// Code-like single-quoted words ('length', 'state.peers') stay: JavaScript
// errors name properties that way, and a fix needs them.
const codeWord = /^[\w$.[\]-]{1,60}$/;
const tlds = "com|net|org|io|dev|app|co|me|xyz|cloud|info|biz|eu|uk|de|local|lan|home|internal|localdomain|arpa|test|example";
const hex = "[0-9a-f]{1,4}";

const rules: [RegExp, string | ((m: string, ...g: string[]) => string)][] = [
  [/halyard1:[\w.~+/=-]+/g, "<ticket>"],
  [/halyard:\/\/\S+/g, "<link>"],
  [/\bBearer\s+\S+/gi, "Bearer <token>"],
  [/\beyJ[\w-]*\.[\w-]*\.[\w-]*/g, "<token>"],
  [/[\w.+-]+@[\w-]+(\.[\w-]+)+/g, "<email>"],
  [/\b(?:https?|wss?|file):\/\/\S+/gi, "<url>"],
  [/\[[0-9a-f:.]+(?:%[\w.]+)?\](?::\d+)?/gi, "<ip>"],
  [/\b(?:\d{1,3}\.){3}\d{1,3}(?::\d+)?\b/g, "<ip>"],
  [new RegExp(`(?<![\\w:])(?:(?:${hex}:){3,7}${hex}|(?:${hex}(?::${hex})*)?::(?:${hex}(?::${hex})*)?)(?:%[\\w.]+)?(?![\\w:])`, "gi"), "<ip>"],
  // A path runs to the next quote, bracket or line end, spaces included.
  [/(?:\b[A-Za-z]:[\\/]|\\\\)[^\n"'`<>|()]*/g, "<path>"],
  [/(?:~|(?<![\w.:/<>])\/[\w.-]+)\/[^\n"'`<>|()]*/g, "<path>"],
  [new RegExp(`\\b(?:[a-z0-9-]+\\.)+(?:${tlds})\\b(?::\\d+)?`, "gi"), "<host>"],
  // A host with a port, but not a bundle file's position (entry.js:12).
  [/\b(?:[a-z0-9-]+\.)+(?!(?:[mc]?js|ts|vue|css|map|json|wasm|html|go)\b)[a-z][a-z0-9-]*:\d+\b/gi, "<host>"],
  [/\b\d{1,4}(?:-\d{4}){1,2}\b/g, "<code>"],
  [/\b[a-z2-7]{4}(?:-[a-z2-7]{4}){3,}\b/g, "<device>"],
  [/\b[a-z2-7]{24,}\b/g, "<device>"],
  [/\b[A-Za-z0-9+/_-]{32,}={0,2}/g, "<token>"],
  [/\b(?=[\w-]*\d)(?=[\w-]*[A-Za-z])[\w-]{20,}\b/g, "<token>"],
  [/"[^"]{1,500}"/g, '"<text>"'],
  [/[\u201c\u201e][^\u201d]{1,500}\u201d/g, "\u201c<text>\u201d"],
  [/[\u2018\u201a][^\u2019]{1,500}\u2019/g, "\u2018<text>\u2019"],
  [/`[^`]{1,500}`/g, "`<text>`"],
  [/'([^'\n]{1,200})'/g, (m, inner) => (codeWord.test(inner) ? m : "'<text>'")],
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
    .map((l) => redact(l.trim().replace(/\b(?:https?|file|wails|tauri):\/\/[^\s)]*\/([^/\s)]+:\d+:\d+)/g, "$1")))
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
