// Registers the desktop app's tours (app/utils/tours.ts).
import { desktopTours } from "../utils/tours";

export default defineNuxtPlugin(() => {
  for (const [capability, steps] of Object.entries(desktopTours)) registerTour(capability, steps);
});
