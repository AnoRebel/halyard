// The last minute of each running transfer's speed, one sample a second, for
// a sparkline. Sampled here, in the view, so the core and the browser's own
// transfers need no history of their own. A transfer that stops running
// loses its trail.
import { shallowRef } from "vue";
import { useIntervalFn } from "@vueuse/core";

export const TRAIL = 60;

export interface Moving {
  id: string | number;
  bytesPerSecond?: number;
}

/** Appends one sample per running transfer; drops the trails of the rest. */
export function sampleTrails(trails: Readonly<Record<string, number[]>>, running: readonly Moving[]): Record<string, number[]> {
  const next: Record<string, number[]> = {};
  for (const t of running) next[t.id] = [...(trails[t.id] ?? []), t.bytesPerSecond ?? 0].slice(-TRAIL);
  return next;
}

/** running() lists the transfers moving data now; trails[id] is each one's samples, oldest first. */
export function useSpeedTrails(running: () => readonly Moving[]) {
  const trails = shallowRef<Record<string, number[]>>({});
  useIntervalFn(() => (trails.value = sampleTrails(trails.value, running())), 1000);
  return trails;
}
