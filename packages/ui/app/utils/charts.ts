// Charts: a small series spec turned into a TanStack Charts definition. The
// charts code loads only when a chart shows (buildChart imports it), so a
// screen without one doesn't pay for it. Colours are CSS variables: a look or
// mode change repaints without rebuilding.
import type { ChartDefinition } from "@tanstack/vue-charts";

/** A series' colour: a look role. Without one, series take --ts-chart-1… in order. */
export type Tone = "sail" | "success" | "warning" | "danger" | "muted";
// The look's own variables (the Tailwind --color-* names are inline-only, not emitted).
export const TONES: Record<Tone, string> = {
  sail: "var(--accent-primary-base)",
  success: "var(--state-success-content)",
  warning: "var(--state-warning-content)",
  danger: "var(--state-danger-content)",
  muted: "var(--content-secondary)",
};

export interface ChartSeries {
  name: string;
  tone?: Tone;
  points: readonly { x: string | number; y: number }[];
}

export interface ChartSpec {
  kind: "bar" | "line";
  series: readonly ChartSeries[];
  /** Axis titles and tick labels. A string x is a category (a day); a number x is continuous (a time). */
  x: { label: string; format?: (v: string | number) => string };
  y: { label: string; format?: (n: number) => string };
  /** A sparkline: no axes, grid, legend or points. */
  bare?: boolean;
}

const fmtX = (spec: ChartSpec, v: string | number) => spec.x.format?.(v) ?? String(v);
const fmtY = (spec: ChartSpec, n: number) => spec.y.format?.(n) ?? String(n);

/** The same values as a table (one row per x, one column per series), for screen readers and copying. */
export function chartTable(spec: ChartSpec): { head: string[]; rows: string[][] } {
  const xs: (string | number)[] = [];
  for (const s of spec.series) for (const p of s.points) if (!xs.includes(p.x)) xs.push(p.x);
  if (typeof xs[0] === "number") (xs as number[]).sort((a, b) => a - b);
  return {
    head: [spec.x.label, ...spec.series.map((s) => s.name)],
    rows: xs.map((x) => [fmtX(spec, x), ...spec.series.map((s) => {
      const p = s.points.find((q) => q.x === x);
      return p ? fmtY(spec, p.y) : "";
    })]),
  };
}

export const hasData = (spec: ChartSpec) => spec.series.some((s) => s.points.length > 0);

export async function buildChart(spec: ChartSpec): Promise<ChartDefinition> {
  const [{ barY, colorLegend, defineChart, group, lineY }, { scaleLinear }, { scaleBand }, { scalePoint }, { scaleOrdinal }] = await Promise.all([
    import("@tanstack/charts"),
    import("@tanstack/charts/scales/linear"),
    import("@tanstack/charts/scales/band"),
    import("@tanstack/charts/scales/point"),
    import("@tanstack/charts/scales/ordinal"),
  ]);
  const rows = spec.series.flatMap((s) => s.points.map((p) => ({ x: p.x, y: p.y, series: s.name })));
  const xs = [...new Set(rows.map((r) => r.x))];
  const numeric = typeof xs[0] === "number";
  const names = spec.series.map((s) => s.name);
  const color = scaleOrdinal<string, string>()
    .domain(names)
    .range(spec.series.map((s, i) => (s.tone ? TONES[s.tone] : `var(--ts-chart-${(i % 6) + 1})`)));
  const several = names.length > 1;
  const mark =
    spec.kind === "bar"
      ? barY(rows, { x: "x", y: "y", z: "series", color: "series", inset: 1, ...(several ? { layout: group({ padding: 0.1 }) } : {}) })
      : lineY(rows, { x: "x", y: "y", z: "series", color: "series", points: !spec.bare && rows.length <= 60 });
  const x =
    spec.kind === "bar"
      ? () => scaleBand<string | number>().domain(xs).padding(0.2)
      : numeric
        ? scaleLinear
        : () => scalePoint<string | number>().padding(0.2);
  return defineChart({
    marks: [mark],
    scales: {
      x: { scale: x, axis: spec.bare ? false : { label: spec.x.label, ticks: { format: (v: string | number) => fmtX(spec, v) } } },
      y: { scale: scaleLinear, nice: true, grid: !spec.bare, axis: spec.bare ? false : { label: spec.y.label, ticks: { format: (n: number) => fmtY(spec, n) } } },
    },
    color: { scale: color, ...(several && !spec.bare ? { legend: colorLegend() } : {}) },
  });
}
