<script setup lang="ts">
// A chart with a required accessible name and the same values in a visually
// hidden table. The charts code and the Vue Chart load only when a chart has
// data to show. Colours come from the look (--ts-chart-* below), so light and
// dark modes and custom looks apply without rebuilding the chart.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, defineAsyncComponent, shallowRef, watch } from "vue";
import type { ChartDefinition } from "@tanstack/vue-charts";
import { buildChart, chartTable, hasData, type ChartSpec } from "../utils/charts";

const props = defineProps<{ spec: ChartSpec; label: string; height?: number }>();
const Chart = defineAsyncComponent(() => import("@tanstack/vue-charts").then((m) => m.Chart));

const definition = shallowRef<ChartDefinition | null>(null);
const table = computed(() => chartTable(props.spec));
watch(
  () => props.spec,
  async (spec) => {
    if (!hasData(spec)) return (definition.value = null);
    const d = await buildChart(spec);
    if (spec === props.spec) definition.value = d; // a newer spec may have arrived meanwhile
  },
  { immediate: true },
);
</script>

<template>
  <figure v-if="hasData(spec)" class="chart-frame m-0" data-testid="chart">
    <Chart v-if="definition" :definition="definition" :aria-label="label" :height="height ?? (spec.bare ? 40 : 220)" :initial-width="spec.bare ? 160 : 480" />
    <table class="sr-only" data-testid="chart-table">
      <caption>{{ label }}</caption>
      <thead>
        <tr>
          <th v-for="h in table.head" :key="h" scope="col">{{ h }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="(r, i) in table.rows" :key="i">
          <th scope="row">{{ r[0] }}</th>
          <td v-for="(c, j) in r.slice(1)" :key="j">{{ c }}</td>
        </tr>
      </tbody>
    </table>
  </figure>
</template>

<style scoped>
/* The look's roles as the chart palette; text and grid follow the ink. */
.chart-frame {
  color: var(--content-secondary);
  --ts-chart-1: var(--accent-primary-base);
  --ts-chart-2: var(--state-warning-content);
  --ts-chart-3: var(--state-success-content);
  --ts-chart-4: var(--state-danger-content);
  --ts-chart-5: var(--content-primary);
  --ts-chart-6: var(--content-secondary);
}
</style>
