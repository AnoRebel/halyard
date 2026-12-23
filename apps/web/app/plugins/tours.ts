// The web app's guided tours (see packages/ui/app/utils/tour.ts). Keys are translations.
export default defineNuxtPlugin(() => {
  const s = (element: string | undefined, key: string) => ({ element, title: `tours.${key}.title`, text: `tours.${key}.text` });
  registerTour("welcome", [
    s(undefined, "welcome"),
    s('[data-panel="send"]', "home-send"),
    s('[data-panel="receive"]', "home-receive"),
    s('[data-testid="panel-handle"]', "workspace-move"),
    s('[data-tour="arrange"]', "workspace-arrange"),
    s('[data-testid="browser-limits"]', "limits"),
    s('[data-testid="app-menu"]', "menu"),
  ]);
  registerTour("send", [
    s('[data-tour="files"]', "send-what"),
    s('[data-testid="show-code"]', "show-code"),
    s('[data-testid="code-input"]', "join-code"),
    s('[data-testid="create-link"]', "link"),
    s('[data-testid="browser-limits"]', "encryption"),
  ]);
  registerTour("receive", [s('[data-testid="show-code"]', "receive-code"), s('[data-testid="code-input"]', "receive-join")]);
  // Each start layout, the first time it shows.
  registerTour("layout-hoist", [s(undefined, "layout-hoist"), s('[data-testid="status-strip"]', "layout-status"), s('[data-tour="arrange"]', "layout-switch-web")]);
  registerTour("layout-log", [s(undefined, "layout-log"), s('[data-panel="transfers"]', "layout-ledger"), s('[data-tour="arrange"]', "layout-switch-web")]);
  registerTour("appearance", [s('[data-tour="looks"]', "appearance-looks"), s('[data-tour="mode"]', "appearance-mode"), s('[data-tour="new-look"]', "appearance-new")]);
});
