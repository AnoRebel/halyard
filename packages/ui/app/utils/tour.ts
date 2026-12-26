// Guided tours on driver.js. Each capability (the app itself: "welcome";
// then send, receive, …) registers its tour when that feature exists, so a
// tour for a missing feature never runs. A tour runs once, until replayed;
// finishing or closing it at any step counts. Steps whose element is not on
// the page are left out.
import { driver, type Driver } from "driver.js";
import "driver.js/dist/driver.css";
import * as v from "valibot";
import { useIntervalFn, usePreferredReducedMotion } from "@vueuse/core";
import { effectScope } from "vue";
import { readStored, writeStored } from "./stored";

export interface TourStep {
  element?: string; // CSS selector; none: a centered step
  title: string; // translation keys
  text: string;
}

const tours = new Map<string, TourStep[]>();
// One query, made on first use in a scope of its own: one made inside a
// page's scope would stop following the setting when that page unmounts.
let motion: ReturnType<typeof usePreferredReducedMotion> | undefined;
const SEEN = "halyard.tours-seen";
// One tour at a time: one asked for while another runs waits for it.
let running: Driver | null = null;
const waiting: (() => void)[] = [];
let held = false; // something the user has to answer is in front
// The next waiting tour that has something to show (one already seen, or
// whose page is gone, is skipped).
function next() {
  while (waiting.length && !running && !held) waiting.shift()!();
}
/** Takes a running tour off the screen while a dialog asks something; it starts again after. */
export function holdTours(on: boolean) {
  held = on;
  if (on) running?.destroy();
  else next();
}

export const registerTour = (capability: string, steps: TourStep[]) => void tours.set(capability, steps);

const seen = () => readStored(SEEN, v.array(v.string()), []);
export const tourSeen = (capability: string) => seen().includes(capability);
const markSeen = (capability: string) => !tourSeen(capability) && writeStored(SEEN, [...seen(), capability]);

/** The steps whose element is on the page (and those with none). */
export const presentSteps = (steps: TourStep[], root: ParentNode = document) => steps.filter((s) => !s.element || root.querySelector(s.element));

// driver.js notices a control that changes size, not one that something new
// on the page pushes away (an opened link, an error): the highlight follows it.
function follow(d: Driver) {
  let el: Element | undefined;
  let at = "";
  useIntervalFn(() => {
    const now = d.getActiveElement();
    const box = now?.getBoundingClientRect();
    const place = box ? `${box.x} ${box.y}` : "";
    if (now === el && place !== at) d.refresh();
    el = now;
    at = place;
  }, 200);
}

/**
 * Starts capability's tour unless it ran before (replay: true runs it again).
 * Returns the running tour, or null when there is nothing to show yet
 * (nothing new, or it waits for the tour that is running).
 */
export function startTour(capability: string, t: (key: string, params?: Record<string, unknown>) => string, opts: { replay?: boolean; when?: () => boolean } = {}): Driver | null {
  if (running || held) {
    waiting.push(() => startTour(capability, t, opts));
    return null;
  }
  if (opts.when && !opts.when()) return null; // waited, and its moment has passed
  const steps = presentSteps(tours.get(capability) ?? []);
  if (!steps.length || (!opts.replay && tourSeen(capability))) return null;
  const following = effectScope(true);
  const d = driver({
    steps: steps.map((s) => ({ element: s.element, popover: { title: t(s.title), description: t(s.text) } })),
    animate: (motion ??= effectScope(true).run(usePreferredReducedMotion)!).value !== "reduce",
    smoothScroll: false,
    allowKeyboardControl: true, // arrows move, Escape closes
    disableActiveInteraction: true, // the highlighted control explains, it isn't used mid-tour
    showProgress: true,
    progressText: t("tour.progress", { current: "{{current}}", total: "{{total}}" }),
    nextBtnText: t("tour.next"),
    prevBtnText: t("tour.back"),
    doneBtnText: t("tour.done"),
    closeBtnLabel: t("tour.close"),
    onDestroyed: () => {
      following.stop();
      running = null;
      if (held) waiting.unshift(() => startTour(capability, t, opts));
      else markSeen(capability);
      next();
    },
  });
  running = d;
  d.drive();
  following.run(() => follow(d));
  return d;
}
