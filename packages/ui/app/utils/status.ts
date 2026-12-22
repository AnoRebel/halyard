// The status strip's facts, from what is moving now. Both apps hand over
// their running transfers in this shape.
import { formatClock, formatSpeed } from "./rate";

export interface Moving {
  routes: string[]; // raw route names, one per recipient
  bytesPerSecond?: number;
  etaSeconds?: number;
}

// The app's $t, loosely: only string keys and string parameters are passed.
type T = (key: string) => unknown;

export function statusItems(t: T, routeName: (r: string) => string, connection: string, moving: Moving[]) {
  const label = (k: string) => String(t(`workspace.status.${k}`));
  const routes = [...new Set(moving.flatMap((m) => m.routes).filter(Boolean))].map(routeName);
  const speed = moving.reduce((n, m) => n + (m.bytesPerSecond ?? 0), 0);
  const left = Math.max(0, ...moving.map((m) => m.etaSeconds ?? 0));
  const none = label("none");
  return [
    { key: "connection", label: label("connection"), value: connection || none },
    { key: "running", label: label("running"), value: moving.length ? String(moving.length) : label("idle") },
    { key: "routes", label: label("routes"), value: routes.join(", ") || none },
    { key: "speed", label: label("speed"), value: speed ? `${formatSpeed(speed)}/s` : none },
    { key: "left", label: label("left"), value: left ? formatClock(left) : none },
  ];
}
