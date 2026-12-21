// Feature screens (grants, sync pairs, plugins, stats) arrive with their own
// changes. Each registers a surface keyed by the core capability it needs;
// the start page links only to surfaces whose capability the running core
// reports, so an older halyard daemon never shows a screen it can't serve.
import type { Component } from "vue";

export interface Surface {
  id: string;
  capability: string;
  /** i18n key of the link text */
  title: string;
  icon: Component;
  to: string;
}

const registry: Surface[] = [];

export function registerSurface(s: Surface) {
  const i = registry.findIndex((r) => r.id === s.id);
  if (i >= 0) registry[i] = s;
  else registry.push(s);
}

export const availableSurfaces = (capabilities: readonly string[]) => registry.filter((s) => capabilities.includes(s.capability));
