// The desktop app's guided tours (packages/ui/app/utils/tour.ts runs them).
// Titles and texts are translation keys under tours.<key>. A step whose
// element isn't on the page is left out; one without an element is centered.
import type { TourStep } from "@halyard/ui/app/utils/tour";

const s = (element: string | undefined, key: string): TourStep => ({ element, title: `tours.${key}.title`, text: `tours.${key}.text` });

// On a phone there is no window to drop files on and no tray.
const phone: Record<string, string | undefined> = { "tours.desktop-drop.text": "tours.android-drop.text", "tours.desktop-tray.text": undefined };
export const forPhone = (steps: TourStep[], ios = false): TourStep[] =>
  steps.flatMap((step) => {
    if (!(step.text in phone)) return [step];
    const text = ios && step.text === "tours.desktop-drop.text" ? "tours.ios-drop.text" : phone[step.text];
    return text ? [{ ...step, text }] : [];
  });

export const desktopTours: Record<string, TourStep[]> = {
  // The start page, first run (Help → Take the tour replays it).
  workspace: [
    s('[data-tour="drop"]', "desktop-drop"),
    s('[data-tour="encryption"]', "desktop-encryption"),
    s('[data-panel="receive"]', "desktop-receive"),
    s('[data-panel="transfers"]', "desktop-transfers"),
    s('[data-panel="devices"]', "desktop-devices"), // when the Devices panel is shown
    s(undefined, "desktop-tray"),
    s('[data-testid="panel-handle"]', "workspace-move"),
    s('[data-tour="arrange"]', "workspace-arrange"),
    s('[data-testid="help-menu"]', "desktop-help"),
    s('[data-testid="open-settings"]', "desktop-settings"),
  ],
  // Each start layout, the first time it shows.
  "layout-hoist": [s(undefined, "layout-hoist"), s('[data-testid="status-strip"]', "layout-status"), s('[data-tour="arrange"]', "layout-switch")],
  "layout-log": [s(undefined, "layout-log"), s('[data-panel="transfers"]', "layout-ledger"), s('[data-tour="arrange"]', "layout-switch")],
  "layout-station": [s(undefined, "layout-station"), s('[data-tour="station-devices"]', "station-devices"), s('[data-tour="station-detail"]', "station-detail"), s('[data-tour="arrange"]', "layout-switch")],
  // Settings, the first time it opens (wide windows: the list is a drop-down otherwise).
  settings: [s('[data-tour="settings-nav"]', "desktop-settings-nav")],
  "desktop-updates": [s("#updates", "desktop-updates")],
  // Its Shared folders and Synced folders, the first time each opens (only
  // where the core offers them: the steps' elements exist only then).
  "desktop-grants": [s('[data-tour="grant-add"]', "desktop-grant-add"), s('[data-tour="grant-list"]', "desktop-grant-list")],
  "desktop-sync": [s('[data-tour="sync-add"]', "desktop-sync-add"), s('[data-tour="sync-list"]', "desktop-sync-list"), s('[data-tour="sync-choose"]', "desktop-sync-choose")],
  "desktop-devices": [s('[data-testid="pair-open"]', "desktop-devices-pair"), s('[data-tour="device-folders"]', "desktop-devices-folders")],
  "desktop-plugins": [s('[data-tour="plugin-install"]', "desktop-plugin-install"), s('[data-tour="plugin-list"]', "desktop-plugin-list")],
  // The first receive or drop link (app/components/LinkPanel.vue).
  "desktop-anonymous": [s('[data-tour="link-anonymous"]', "desktop-anonymous")],
  // The charts step shows only once there are transfers to chart.
  "desktop-stats": [s('[data-tour="stats-settings"]', "desktop-stats-settings"), s('[data-tour="stats-totals"]', "desktop-stats-totals"), s('[data-tour="stats-charts"]', "desktop-stats-charts")],
};
