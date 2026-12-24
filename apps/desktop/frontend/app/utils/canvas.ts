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

// The same in a translucent window, whose background is see-through: read
// with data-window off for a moment (nothing paints in between).
export function solidCanvasHex(root: HTMLElement = document.documentElement): string | undefined {
  const kind = root.dataset.window;
  if (kind === undefined) return canvasHex(root.ownerDocument);
  delete root.dataset.window;
  try {
    return canvasHex(root.ownerDocument);
  } finally {
    root.dataset.window = kind;
  }
}

/** The opacity (percent) at which every built-in look but Dimmed (90) keeps its text at WCAG AA over anything. */
export const READABLE_OPACITY = 85;

/** Shows a translucent window's page background at percent opacity (0: the look's default); window.css reads it. */
export function showOpacity(percent: number) {
  const style = document.documentElement.style;
  if (percent) style.setProperty("--window-chosen", `${percent}%`);
  else style.removeProperty("--window-chosen");
}
