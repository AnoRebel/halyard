<script setup lang="ts">
// A paired device's kept test results as two charts, latency and speed, with
// one line per connection. The engine keeps the last 50 per connection.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onMounted, ref, shallowRef, watch } from "vue";
import { useI18n } from "#imports";
import ChartFrame from "@halyard/ui/app/components/ChartFrame.vue";
import { hasData, type ChartSeries, type ChartSpec } from "@halyard/ui/app/utils/charts";
import { formatDateTime, formatTime } from "@halyard/ui/app/utils/dates";
import { formatSpeed } from "@halyard/ui/app/utils/rate";
import { Service as Sessions } from "#bindings/core";
import type { HistoryEntry } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";

const props = defineProps<{ peer: string; name: string; refresh?: number }>();
const { $t, $has } = useI18n();
const entries = shallowRef<HistoryEntry[]>([]);
const loaded = ref(false);
const error = ref("");

async function load() {
  try {
    entries.value = ((await Sessions.PeerHistory(props.peer)) ?? []).filter((e): e is HistoryEntry => !!e);
    error.value = "";
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    loaded.value = true;
  }
}
onMounted(load);
watch(() => props.refresh, load); // a test just ran

const label = (name: string) => String($has(`desktop.path.${name}`) ? $t(`desktop.path.${name}`) : name);
function series(pick: (e: HistoryEntry) => number | undefined): ChartSeries[] {
  const by = new Map<string, { x: number; y: number }[]>();
  for (const e of entries.value) {
    const y = pick(e);
    if (!y) continue; // a latency-only test has no speed
    const list = by.get(e.connection) ?? [];
    list.push({ x: new Date(e.at).getTime(), y });
    by.set(e.connection, list);
  }
  return [...by].map(([name, points]) => ({ name: label(name), points }));
}
// Ticks show the time; the table (and screen readers) get the date too.
const x = { label: String($t("desktop.devices.when")), format: (v: string | number) => formatTime(Number(v)) };
const latency = computed<ChartSpec>(() => ({
  kind: "line",
  series: series((e) => e.latencyMs),
  x,
  y: { label: String($t("desktop.devices.latencyAxis")), format: (n) => `${n.toFixed(1)} ms` },
}));
const speed = computed<ChartSpec>(() => ({
  kind: "line",
  series: series((e) => e.bytesPerSecond),
  x,
  y: { label: String($t("desktop.devices.speedAxis")), format: (n) => `${formatSpeed(n)}/s` },
}));
const since = computed(() => (entries.value[0] ? formatDateTime(entries.value[0].at) : ""));
</script>

<template>
  <section class="flex flex-col gap-3" data-testid="peer-history" :aria-label="String($t('desktop.devices.historyOf', { name }))">
    <p v-if="error" class="m-0 text-xs text-danger" role="alert">{{ error }}</p>
    <p v-else-if="loaded && !hasData(latency)" class="m-0 text-xs text-muted" data-testid="history-empty">{{ $t("desktop.devices.historyNone") }}</p>
    <template v-else-if="loaded">
      <p class="m-0 text-xs text-muted">{{ $t("desktop.devices.historySince", { when: since }) }}</p>
      <ChartFrame :spec="latency" :label="String($t('desktop.devices.latencyChart', { name }))" :height="140" data-testid="history-latency" />
      <ChartFrame :spec="speed" :label="String($t('desktop.devices.speedChart', { name }))" :height="140" data-testid="history-speed" />
      <p v-if="!hasData(speed)" class="m-0 text-xs text-muted" data-testid="history-no-speed">{{ $t("desktop.devices.historyNoSpeed") }}</p>
    </template>
  </section>
</template>
