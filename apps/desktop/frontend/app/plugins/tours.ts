// The desktop app's guided tour (see packages/ui/app/utils/tour.ts). Keys are translations.
export default defineNuxtPlugin(() => {
  const s = (element: string | undefined, key: string) => ({ element, title: `tours.${key}.title`, text: `tours.${key}.text` });
  registerTour("workspace", [
    s('[data-panel="transfers"]', "desktop-transfers"),
    s('[data-testid="panel-handle"]', "workspace-move"),
    s('[data-tour="arrange"]', "workspace-arrange"),
    s('[data-testid="open-settings"]', "desktop-settings"),
  ]);
});
