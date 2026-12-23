import { startTour } from "../utils/tour";

/** Starts a capability's tour with the app's translations (see utils/tour.ts). */
export function useTour() {
  const { $t } = useI18n();
  return (capability: string, opts?: { replay?: boolean; when?: () => boolean }) => startTour(capability, (k, p) => String($t(k, p as Record<string, string>)), opts);
}
