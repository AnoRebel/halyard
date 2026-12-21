import { Events } from "@wailsio/runtime";
import { Service as Core } from "#bindings/core";
import { startThemeSync } from "../utils/theme-sync";

// Custom looks sync with paired devices where the user turned it on
// (Settings, Appearance).
export default defineNuxtPlugin(() => {
  startThemeSync(Core, (name, f) => Events.On(name, f));
});
