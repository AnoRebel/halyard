<script setup lang="ts">
// A running transfer's speed over the last minute, as a small line. It is
// decorative: the speed is also given as text beside it, and a table that
// changes every second would keep screen readers talking.
import { computed, defineAsyncComponent } from "vue";
// Loaded when the first line draws, so a start page with nothing running
// doesn't fetch the chart library.
const ChartFrame = defineAsyncComponent(() => import("./ChartFrame.vue"));
import type { ChartSpec } from "../utils/charts";

const props = defineProps<{ samples: readonly number[] }>();
const spec = computed<ChartSpec>(() => ({
  kind: "line",
  bare: true,
  series: [{ name: "speed", tone: "sail", points: props.samples.map((y, x) => ({ x, y })) }],
  x: { label: "" },
  y: { label: "" },
}));
</script>

<template>
  <div v-if="samples.length >= 2" class="speed-line" aria-hidden="true" data-testid="speed-line">
    <ChartFrame :spec="spec" label="" :height="20" />
  </div>
</template>

<style scoped>
.speed-line {
  width: 5rem;
  flex-shrink: 0;
}
</style>
