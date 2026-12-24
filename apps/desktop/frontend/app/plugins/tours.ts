// Registers the desktop app's tours (app/utils/tours.ts).
import { onAndroid } from "../utils/platform";
import { desktopTours, forPhone } from "../utils/tours";

export default defineNuxtPlugin(() => {
  for (const [capability, steps] of Object.entries(desktopTours)) registerTour(capability, onAndroid() ? forPhone(steps) : steps);
});
