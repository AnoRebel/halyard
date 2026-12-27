// The desktop app's Settings sections. One with a capability shows only when
// the running core reports it, so an older halyard daemon never shows a
// screen it can't serve.
import type { Component } from "vue";
import { ArrowDownToLine, BatteryCharging, ChartNoAxesColumn, FolderKey, FolderSync, LayoutDashboard, Lock, MonitorSmartphone, Network, Palette, Power, Puzzle, RefreshCw } from "@lucide/vue";

export interface Section {
  id: string;
  title: string; // translation key
  icon: Component;
  capability?: string;
  desktop?: true; // not on phones (utils/platform.ts)
  android?: true; // only on Android
}

export const GROUPS: { id: string; sections: Section[] }[] = [
  {
    id: "app",
    sections: [
      { id: "general", title: "desktop.settings.general", icon: Power, desktop: true },
      { id: "appearance", title: "desktop.appearance", icon: Palette },
      { id: "workspace", title: "settings.workspace", icon: LayoutDashboard },
      { id: "updates", title: "desktop.updatesTitle", icon: RefreshCw },
      { id: "lock", title: "desktop.lock.title", icon: Lock, android: true },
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
      { id: "devices", title: "desktop.devices.title", icon: MonitorSmartphone },
      { id: "grants", title: "desktop.grants.title", icon: FolderKey, capability: "grants" },
      { id: "sync", title: "desktop.sync.title", icon: FolderSync, capability: "sync" },
    ],
  },
  {
    id: "more",
    sections: [
      { id: "plugins", title: "desktop.plugins.title", icon: Puzzle, capability: "plugins" },
      { id: "stats", title: "desktop.stats.title", icon: ChartNoAxesColumn, capability: "stats" },
    ],
  },
];

/** Where 0.1.0's sections went. */
export const MOVED = { startup: "general", visibility: "receiving", server: "connections" };

/** The groups to list: what the core and this system offer, and the open section whatever it offers (it says why it's empty). */
export const shownGroups = (capabilities: readonly string[], open?: string, android = false, phone = android) =>
  GROUPS.map((g) => ({ ...g, sections: g.sections.filter((s) => s.id === open || (!(phone && s.desktop) && !(s.android && !android) && (!s.capability || capabilities.includes(s.capability)))) })).filter((g) => g.sections.length);
