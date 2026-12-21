<script setup lang="ts">
// This device's transfer statistics: whether they're kept, the totals, and
// the latest runs; clear them all. Rows never hold names, devices or
// content. Hidden (with a note) when the core doesn't offer statistics,
// e.g. an older halyard daemon.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onMounted, ref, shallowRef } from "vue";
import { useI18n } from "#imports";
import { dayKey, formatDateTime, formatDayKey } from "@halyard/ui/app/utils/dates";
import ChartFrame from "@halyard/ui/app/components/ChartFrame.vue";
import type { ChartSpec } from "@halyard/ui/app/utils/charts";
import { Alert, Button, Checkbox, Dialog } from "@crystal-neuo/vue";
import { formatBytes } from "@halyard/ui/app/utils/bytes";
import { Service as Core } from "#bindings/core";
import type { Stats } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/daemon/models";

const { $t } = useI18n();
const emit = defineEmits<{ ready: [] }>(); // shown and loaded: the page may start its tour
const offered = ref<boolean | null>(null);
const data = shallowRef<Stats | null>(null);
const error = ref("");
const busy = ref(false);
const clearing = ref(false);
const saved = ref(""); // the file the last export wrote

async function run(change?: () => Promise<unknown>) {
  busy.value = true;
  try {
    if (change) await change();
    data.value = await Core.Stats();
    error.value = "";
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    busy.value = false;
  }
}
onMounted(async () => {
  offered.value = ((await Core.Capabilities().catch(() => null)) ?? []).includes("stats");
  if (!offered.value) return;
  await run();
  emit("ready");
});

const settings = computed(() => data.value?.settings ?? { enabled: false, include_anonymous: false });
const set = (over: Partial<typeof settings.value>) => run(() => Core.SetStatsSettings({ ...settings.value, ...over }));
const clear = () => {
  clearing.value = false;
  return run(() => Core.ClearStats());
};
async function exportAs(format: "csv" | "json") {
  saved.value = "";
  try {
    saved.value = await Core.ExportStats(format); // "" when the user cancelled
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
}
const recent = computed(() => [...(data.value?.rows ?? [])].reverse().slice(0, 10));
const when = (iso: string) => formatDateTime(iso);

// Charts: bytes per local day (the last 30 days that had transfers), and how runs ended.
const perDay = computed<ChartSpec>(() => {
  const by = new Map<string, { send: number; receive: number }>();
  for (const r of data.value?.rows ?? []) {
    const k = dayKey(r.end);
    const e = by.get(k) ?? { send: 0, receive: 0 };
    if (r.direction === "send" || r.direction === "receive") e[r.direction] += r.bytes;
    by.set(k, e);
  }
  const days = [...by.keys()].sort().slice(-30);
  const series = (dir: "send" | "receive", tone: "sail" | "muted") => ({ name: String($t(`desktop.stats.dir.${dir}`)), tone, points: days.map((k) => ({ x: k, y: by.get(k)![dir] })) });
  return {
    kind: "bar",
    series: [series("send", "sail"), series("receive", "muted")],
    x: { label: String($t("desktop.stats.day")), format: (k) => formatDayKey(String(k)) },
    y: { label: String($t("desktop.stats.bytes")), format: formatBytes },
  };
});
const byResult = computed<ChartSpec>(() => {
  const n = new Map<string, number>();
  for (const r of data.value?.rows ?? []) n.set(r.result, (n.get(r.result) ?? 0) + 1);
  return {
    kind: "bar",
    series: [{ name: String($t("desktop.stats.transfers")), points: [...n].map(([res, c]) => ({ x: String($t(`desktop.stats.result.${res}`)), y: c })) }],
    x: { label: String($t("desktop.stats.resultAxis")) },
    y: { label: String($t("desktop.stats.transfers")), format: (c) => (Number.isInteger(c) ? String(c) : "") },
  };
});
const seconds = (ms: number) => (ms < 1000 ? "<1 s" : `${Math.round(ms / 1000)} s`);
</script>

<template>
  <p v-if="offered === false" class="m-0 text-sm text-muted" data-testid="stats-unavailable">{{ $t("desktop.stats.unavailable") }}</p>
  <div v-else-if="offered && data" class="flex flex-col gap-6" data-testid="stats-view">
    <Alert v-if="error" variant="danger" role="alert">{{ error }}</Alert>

    <section class="flex flex-col gap-3" data-tour="stats-settings" :aria-label="String($t('desktop.stats.keepTitle'))">
      <p class="m-0 max-w-prose text-sm text-muted">{{ $t("desktop.stats.what") }}</p>
      <Checkbox :checked="settings.enabled" :disabled="busy" :label="String($t('desktop.stats.keep'))" data-testid="stats-on" @update:checked="(v: boolean) => set({ enabled: v })" />
      <Checkbox
        :checked="settings.include_anonymous"
        :disabled="busy || !settings.enabled"
        :label="String($t('desktop.stats.anonymous'))"
        data-testid="stats-anonymous"
        @update:checked="(v: boolean) => set({ include_anonymous: v })"
      />
    </section>

    <section class="flex flex-col gap-3" data-tour="stats-totals" :aria-label="String($t('desktop.stats.totalsTitle'))">
      <h2 class="m-0 text-lg font-semibold">{{ $t("desktop.stats.totalsTitle") }}</h2>
      <dl class="m-0 grid grid-cols-2 gap-x-6 gap-y-1 text-sm sm:grid-cols-4" data-testid="stats-totals">
        <div><dt class="text-muted">{{ $t("desktop.stats.transfers") }}</dt><dd class="m-0 tabular-nums" data-testid="stats-sessions">{{ data.totals.sessions }}</dd></div>
        <div><dt class="text-muted">{{ $t("desktop.stats.failed") }}</dt><dd class="m-0 tabular-nums" data-testid="stats-failed">{{ data.totals.failed }}</dd></div>
        <div><dt class="text-muted">{{ $t("desktop.stats.sent") }}</dt><dd class="m-0 tabular-nums" data-testid="stats-sent">{{ formatBytes(data.totals.bytes_sent) }}</dd></div>
        <div><dt class="text-muted">{{ $t("desktop.stats.received") }}</dt><dd class="m-0 tabular-nums" data-testid="stats-received">{{ formatBytes(data.totals.bytes_received) }}</dd></div>
      </dl>
      <div v-if="data.rows.length" class="grid gap-4 lg:grid-cols-2" data-testid="stats-charts" data-tour="stats-charts">
        <ChartFrame :spec="perDay" :label="String($t('desktop.stats.perDay'))" data-testid="stats-per-day" />
        <ChartFrame :spec="byResult" :label="String($t('desktop.stats.byResult'))" data-testid="stats-by-result" />
      </div>
      <p v-if="!data.rows.length" class="m-0 text-sm text-muted" data-testid="stats-empty">{{ $t(settings.enabled ? "desktop.stats.emptyOn" : "desktop.stats.emptyOff") }}</p>
      <ul v-else class="m-0 flex list-none flex-col gap-1 p-0 text-sm" data-testid="stats-rows">
        <li v-for="(r, i) in recent" :key="i" class="flex flex-wrap gap-x-3">
          <span class="text-muted">{{ when(r.end) }}</span>
          <span>{{ $t(`desktop.stats.dir.${r.direction}`) }}</span>
          <span class="tabular-nums">{{ formatBytes(r.bytes) }}</span>
          <span class="text-muted tabular-nums">{{ seconds(r.duration_ms) }}</span>
          <span class="text-muted">{{ r.path }}</span>
          <span v-if="r.anonymous" class="text-muted">{{ $t("desktop.stats.anon") }}</span>
          <span :class="r.result === 'completed' ? 'text-muted' : 'text-danger'">{{ $t(`desktop.stats.result.${r.result}`) }}</span>
        </li>
      </ul>
      <div v-if="data.rows.length" class="flex flex-wrap items-center gap-2">
        <Button variant="secondary" size="sm" :disabled="busy" data-testid="stats-export-csv" @click="exportAs('csv')">{{ $t("desktop.stats.exportCsv") }}</Button>
        <Button variant="secondary" size="sm" :disabled="busy" data-testid="stats-export-json" @click="exportAs('json')">{{ $t("desktop.stats.exportJson") }}</Button>
        <Button variant="ghost" size="sm" class="ml-auto" :disabled="busy" data-testid="stats-clear" @click="clearing = true">{{ $t("desktop.stats.clear") }}</Button>
      </div>
      <p v-if="saved" class="m-0 text-sm text-muted" role="status" data-testid="stats-saved">{{ $t("desktop.stats.saved", { path: saved }) }}</p>
    </section>

    <Dialog
      :open="clearing"
      variant="destructive"
      :title="String($t('desktop.stats.clearTitle'))"
      :description="String($t('desktop.stats.clearText', { n: data.rows.length }))"
      :confirm-label="String($t('desktop.stats.clear'))"
      :cancel-label="String($t('desktop.send.cancel'))"
      @update:open="(v: boolean) => !v && (clearing = false)"
      @confirm="clear"
    />
  </div>
</template>
