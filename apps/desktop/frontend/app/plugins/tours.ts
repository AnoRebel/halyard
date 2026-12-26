// Registers the desktop app's tours (app/utils/tours.ts).
import { onIOS, onPhone } from "../utils/platform";
import { desktopTours, forPhone } from "../utils/tours";

export default defineNuxtPlugin(() => {
  for (const [capability, steps] of Object.entries(desktopTours)) registerTour(capability, onPhone() ? forPhone(steps, onIOS()) : steps);
});
