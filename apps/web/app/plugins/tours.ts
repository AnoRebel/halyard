// The web app's guided tours (see packages/ui/app/utils/tour.ts). Keys are translations.
export default defineNuxtPlugin(() => {
  const s = (element: string | undefined, key: string) => ({ element, title: `tours.${key}.title`, text: `tours.${key}.text` });
  registerTour("welcome", [
    s(undefined, "welcome"),
    s('[data-tour="send"]', "home-send"),
    s('[data-tour="receive"]', "home-receive"),
    s('[data-testid="browser-limits"]', "limits"),
    s('[data-testid="app-menu"]', "menu"),
  ]);
  registerTour("send", [
    s('[data-tour="files"]', "send-what"),
    s('[data-testid="show-code"]', "show-code"),
    s("#join-code", "join-code"),
    s('[data-testid="create-link"]', "link"),
    s('[data-testid="browser-limits"]', "encryption"),
  ]);
  registerTour("receive", [s('[data-testid="show-code"]', "receive-code"), s("#join-code", "receive-join")]);
  registerTour("appearance", [s('[data-tour="looks"]', "appearance-looks"), s('[data-tour="mode"]', "appearance-mode"), s('[data-tour="new-look"]', "appearance-new")]);
});
