// The desktop app's Settings sections. One with a capability shows only when
// the running core reports it, so an older halyard daemon never shows a
// screen it can't serve.
import type { Component } from "vue";
import { ArrowDownToLine, BatteryCharging, ChartNoAxesColumn, FolderKey, FolderSync, LayoutDashboard, Network, Palette, Power, Puzzle, RefreshCw } from "@lucide/vue";

export interface Section {
  id: string;
  title: string; // translation key
  icon: Component;
  capability?: string;
  desktop?: true; // not on Android (utils/platform.ts)
  android?: true; // only there
}

export const GROUPS: { id: string; sections: Section[] }[] = [
  {
    id: "app",
    sections: [
      { id: "general", title: "desktop.settings.general", icon: Power, desktop: true },
      { id: "appearance", title: "desktop.appearance", icon: Palette },
      { id: "workspace", title: "settings.workspace", icon: LayoutDashboard },
      { id: "updates", title: "desktop.updatesTitle", icon: RefreshCw, desktop: true },
    ],
  },
  {
    id: "transfers",
    sections: [
      { id: "receiving", title: "desktop.receive.settingsTitle", icon: ArrowDownToLine },
      { id: "background", title: "desktop.background.title", icon: BatteryCharging, android: true },
      { id: "connections", title: "desktop.settings.connections", icon: Network },
    ],
  },
  {
    id: "folders",
    sections: [
      { id: "grants", title: "desktop.grants.title", icon: FolderKey, capability: "grants", desktop: true },
      { id: "sync", title: "desktop.sync.title", icon: FolderSync, capability: "sync", desktop: true },
    ],
  },
  {
    id: "more",
    sections: [
      { id: "plugins", title: "desktop.plugins.title", icon: Puzzle, capability: "plugins", desktop: true },
      { id: "stats", title: "desktop.stats.title", icon: ChartNoAxesColumn, capability: "stats" },
    ],
  },
];

/** Where 0.1.0's sections went. */
export const MOVED = { startup: "general", visibility: "receiving", server: "connections", devices: "connections" };

/** The groups to list: what the core and this system offer, and the open section whatever it offers (it says why it's empty). */
export const shownGroups = (capabilities: readonly string[], open?: string, android = false) =>
  GROUPS.map((g) => ({ ...g, sections: g.sections.filter((s) => s.id === open || (!(android ? s.desktop : s.android) && (!s.capability || capabilities.includes(s.capability)))) })).filter((g) => g.sections.length);
