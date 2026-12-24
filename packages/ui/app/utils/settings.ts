// The sections of a Settings page (components/SettingsLayout.vue).
import type { Component } from "vue";

export interface SettingsItem {
  id: string; // the #hash and the slot's name
  label: string;
  icon: Component;
}
export interface SettingsGroup {
  id: string;
  label: string;
  items: SettingsItem[];
}

/** The section a #hash opens: its own, the one an older link's hash moved to, or none. */
export function sectionOf(hash: string, ids: readonly string[], moved: Record<string, string> = {}): string | undefined {
  const id = hash.replace(/^#/, "");
  const to = Object.hasOwn(moved, id) ? moved[id]! : id;
  return ids.includes(to) ? to : undefined;
}
