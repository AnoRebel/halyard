// The desktop app's guided tours (packages/ui/app/utils/tour.ts runs them).
// Titles and texts are translation keys under tours.<key>. A step whose
// element isn't on the page is left out; one without an element is centered.
import type { TourStep } from "@halyard/ui/app/utils/tour";

const s = (element: string | undefined, key: string): TourStep => ({ element, title: `tours.${key}.title`, text: `tours.${key}.text` });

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
  // Settings, the first time it opens.
  "desktop-updates": [s("#updates", "desktop-updates")],
};
