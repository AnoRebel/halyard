import { Shell } from "#bindings/shell";
import { watch } from "vue";
import { resolveClock } from "@halyard/ui/app/utils/dates";

// Tell the shell how the page shows times (Settings → Appearance → Time
// format, "system" resolved here), so the tray shows them the same way; it
// keeps the last one for the next start.
export default defineNuxtPlugin(() => {
  watch(() => resolveClock(), (clock) => Shell.SetClock(clock).catch(() => {}), { immediate: true });
});
