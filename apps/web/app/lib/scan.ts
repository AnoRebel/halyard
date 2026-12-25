// One-time codes, typed or scanned.

/** A one-time code as parseCode reads it: digits and hyphens, 9 to 12 digits. */
export const isCode = (c: string) => /^[\d-]+$/.test(c) && c.replace(/\D/g, "").length >= 9 && c.replace(/\D/g, "").length <= 12;

/** The code in scanned text: a link with #c=CODE, or the code itself; "" if neither is a code. */
export function codeFromScan(text: string): string {
  const t = text.trim();
  let c = t;
  try {
    c = new URLSearchParams(new URL(t).hash.slice(1)).get("c") ?? "";
  } catch {
    /* not a link: maybe the code itself */
  }
  return isCode(c) ? c : "";
}
