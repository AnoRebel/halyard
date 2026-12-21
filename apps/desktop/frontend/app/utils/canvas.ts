// The page background as #rrggbb, from the first of body and html that paints
// one; undefined while neither does (or the colour is translucent).
export function canvasHex(doc: Document = document): string | undefined {
  for (const el of [doc.body, doc.documentElement]) {
    if (!el) continue;
    const m = getComputedStyle(el).backgroundColor.match(/^rgba?\((\d+),\s*(\d+),\s*(\d+)(?:,\s*([\d.]+))?\)$/);
    if (!m || (m[4] !== undefined && Number(m[4]) < 1)) continue;
    return "#" + [m[1], m[2], m[3]].map((n) => Number(n).toString(16).padStart(2, "0")).join("");
  }
  return undefined;
}
