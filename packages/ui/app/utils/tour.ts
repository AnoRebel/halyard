// Guided tours on driver.js. Each capability (the app itself: "welcome";
// then send, receive, …) registers its tour when that feature exists, so a
// tour for a missing feature never runs. A tour runs once, until replayed;
// finishing or closing it at any step counts. Steps whose element is not on
// the page are left out.
import { driver, type Driver } from "driver.js";
import "driver.js/dist/driver.css";

export interface TourStep {
  element?: string; // CSS selector; none: a centered step
  title: string; // translation keys
  text: string;
}

const tours = new Map<string, TourStep[]>();
const SEEN = "halyard.tours-seen";

export const registerTour = (capability: string, steps: TourStep[]) => void tours.set(capability, steps);
export const hasTour = (capability: string) => tours.has(capability);

function seen(): string[] {
  try {
    return JSON.parse(localStorage.getItem(SEEN) ?? "[]");
  } catch {
    return [];
  }
}
export const tourSeen = (capability: string) => seen().includes(capability);
const markSeen = (capability: string) => !tourSeen(capability) && localStorage.setItem(SEEN, JSON.stringify([...seen(), capability]));

/** The steps whose element is on the page (and those with none). */
export const presentSteps = (steps: TourStep[], root: ParentNode = document) => steps.filter((s) => !s.element || root.querySelector(s.element));

/**
 * Starts capability's tour unless it ran before (replay: true runs it again).
 * Returns the running tour, or null when there is nothing to show.
 */
export function startTour(capability: string, t: (key: string, params?: Record<string, unknown>) => string, opts: { replay?: boolean } = {}): Driver | null {
  const steps = presentSteps(tours.get(capability) ?? []);
  if (!steps.length || (!opts.replay && tourSeen(capability))) return null;
  const d = driver({
    steps: steps.map((s) => ({ element: s.element, popover: { title: t(s.title), description: t(s.text) } })),
    animate: !matchMedia("(prefers-reduced-motion: reduce)").matches,
    smoothScroll: false,
    allowKeyboardControl: true, // arrows move, Escape closes
    showProgress: true,
    progressText: t("tour.progress", { current: "{{current}}", total: "{{total}}" }),
    nextBtnText: t("tour.next"),
    prevBtnText: t("tour.back"),
    doneBtnText: t("tour.done"),
    closeBtnLabel: t("tour.close"),
    onDestroyed: () => markSeen(capability),
  });
  d.drive();
  return d;
}
