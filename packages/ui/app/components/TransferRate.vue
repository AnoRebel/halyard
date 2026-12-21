<script setup lang="ts">
// A transfer's speed: "12.3 MB/s, 0:42 left" while it runs, its average once
// done, and nothing while it warms up, waits or is paused.
import { computed } from "vue";
import { formatClock, formatSpeed, type Rate } from "../utils/rate";

const props = defineProps<{ rate: Rate; state: string }>();
const text = computed(() => {
  const r = props.rate;
  if (props.state === "running" && r.bytesPerSecond) {
    const speed = formatSpeed(r.bytesPerSecond);
    return r.etaSeconds ? ["rate.running", { speed, eta: formatClock(r.etaSeconds) }] : ["rate.speed", { speed }];
  }
  if (props.state === "completed" && r.averageBytesPerSecond) return ["rate.average", { speed: formatSpeed(r.averageBytesPerSecond) }];
  return undefined;
});
</script>

<template>
  <span v-if="text" class="tabular-nums" data-testid="rate">{{ $t(text[0] as string, text[1] as Record<string, string>) }}</span>
</template>
