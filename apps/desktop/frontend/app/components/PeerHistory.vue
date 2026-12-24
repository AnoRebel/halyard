<script setup lang="ts">
// A paired device's kept test results as two charts, latency and speed, with
// one line per connection. The engine keeps the last 50 per connection.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onMounted, ref, shallowRef, watch } from "vue";
import { useI18n } from "#imports";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import ChartFrame from "@halyard/ui/app/components/ChartFrame.vue";
import { hasData, type ChartSeries, type ChartSpec } from "@halyard/ui/app/utils/charts";
import { formatDateTime, formatTick } from "@halyard/ui/app/utils/dates";
import { formatSpeed } from "@halyard/ui/app/utils/rate";
import { Service as Sessions } from "#bindings/core";
import type { HistoryEntry } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";
import { Skeleton } from "@crystal-neuo/vue";
import { useRouteName } from "@halyard/ui/app/composables/useRouteName";

const props = defineProps<{ peer: string; name: string; refresh?: number }>();
const { $t } = useI18n();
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

const label = useRouteName();
// Both charts list every connection in the same order, so each keeps its colour
// in both (a connection with no speed test has an empty line in the speed chart).
const connections = computed(() => [...new Set(entries.value.map((e) => e.connection))]);
function series(pick: (e: HistoryEntry) => number | undefined): ChartSeries[] {
  return connections.value.map((c) => ({
    name: label(c),
    points: entries.value
      .filter((e) => e.connection === c && pick(e)) // a latency-only test has no speed
      .map((e) => ({ x: new Date(e.at).getTime(), y: pick(e)! })),
  }));
}
// Ticks are as precise as the span needs; the table (and screen readers) get the same.
const span = computed(() => (entries.value.length ? new Date(entries.value.at(-1)!.at).getTime() - new Date(entries.value[0]!.at).getTime() : 0));
const x = computed(() => ({ label: String($t("desktop.devices.when")), format: (v: string | number) => formatTick(Number(v), span.value) }));
const latency = computed<ChartSpec>(() => ({
  kind: "line",
  series: series((e) => e.latencyMs),
  x: x.value,
  y: { label: String($t("desktop.devices.latencyAxis")), format: (n) => `${n.toFixed(1)} ms` },
}));
const speed = computed<ChartSpec>(() => ({
  kind: "line",
  series: series((e) => e.bytesPerSecond),
  x: x.value,
  y: { label: String($t("desktop.devices.speedAxis")), format: (n) => `${formatSpeed(n)}/s` },
}));
const since = computed(() => (entries.value[0] ? formatDateTime(entries.value[0].at) : ""));
</script>

<template>
  <section class="flex flex-col gap-3" data-testid="peer-history" :aria-busy="!loaded && !error" :aria-label="String($t('desktop.devices.historyOf', { name }))">
    <ErrorMessage v-if="error" :error="error" />
    <p v-else-if="loaded && !hasData(latency)" class="m-0 text-xs text-muted" data-testid="history-empty">{{ $t("desktop.devices.historyNone") }}</p>
    <template v-else-if="loaded">
      <p class="m-0 text-xs text-muted">{{ $t("desktop.devices.historySince", { when: since }) }}</p>
      <ChartFrame :spec="latency" :label="String($t('desktop.devices.latencyChart', { name }))" :height="140" data-testid="history-latency" />
      <ChartFrame :spec="speed" :label="String($t('desktop.devices.speedChart', { name }))" :height="140" data-testid="history-speed" />
      <p v-if="!hasData(speed)" class="m-0 text-xs text-muted" data-testid="history-no-speed">{{ $t("desktop.devices.historyNoSpeed") }}</p>
    </template>
    <Skeleton v-else variant="block" class="h-36" aria-hidden="true" data-testid="history-loading" />
  </section>
</template>
