<script setup lang="ts">
// This device's transfer statistics: whether they're kept, the totals, and
// the latest runs; clear them all. Rows never hold names, devices or
// content. Hidden (with a note) when the core doesn't offer statistics,
// e.g. an older halyard daemon.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { useRouteName } from "@halyard/ui/app/composables/useRouteName";
import { computed, onMounted, ref, shallowRef, watch } from "vue";
import { useI18n } from "#imports";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { dayKey, formatDateTime, formatDayKey } from "@halyard/ui/app/utils/dates";
import ChartFrame from "@halyard/ui/app/components/ChartFrame.vue";
import type { ChartSpec } from "@halyard/ui/app/utils/charts";
import { Button, Checkbox, Dialog, Input, Pagination, Select, Table } from "@crystal-neuo/vue";
import { formatBytes } from "@halyard/ui/app/utils/bytes";
import { Service as Core } from "#bindings/core";
import type { Stats } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/daemon/models";

const { $t } = useI18n();
const routeName = useRouteName();
const emit = defineEmits<{ ready: [] }>(); // shown and loaded: the page may start its tour
const offered = ref<boolean | null>(null);
const data = shallowRef<Stats | null>(null);
const error = ref("");
const busy = ref(false);
const doing = ref(""); // "csv", "json" or "clear" while it runs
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
  doing.value = "clear";
  return run(() => Core.ClearStats()).finally(() => (doing.value = ""));
};
async function exportAs(format: "csv" | "json") {
  saved.value = "";
  busy.value = true;
  doing.value = format;
  try {
    saved.value = await Core.ExportStats(format); // "" when the user cancelled
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    busy.value = false;
    doing.value = "";
  }
}
// The table: every recorded run, newest first, searched and filtered, 10 to a page.
const PAGE = 10;
const query = ref("");
const direction = ref("all");
const result = ref("all");
const path = ref("all");
const page = ref(1);
const rows = computed(() =>
  [...(data.value?.rows ?? [])].sort((a, b) => Date.parse(b.end) - Date.parse(a.end)).map((r) => {
    const dir = String($t(`desktop.stats.dir.${r.direction}`));
    return {
      raw: r,
      when: when(r.end),
      direction: r.anonymous ? String($t("desktop.stats.anonDir", { dir })) : dir,
      size: formatBytes(r.bytes),
      duration: seconds(r.duration_ms),
      path: routeName(r.path),
      result: String($t(`desktop.stats.result.${r.result}`)),
    };
  }),
);
const matching = computed(() => {
  const q = query.value.trim().toLowerCase();
  return rows.value.filter(
    (r) =>
      (direction.value === "all" || r.raw.direction === direction.value) &&
      (result.value === "all" || r.raw.result === result.value) &&
      (path.value === "all" || r.raw.path === path.value) &&
      (!q || [r.when, r.direction, r.path, r.result].some((v) => (v ?? "").toLowerCase().includes(q))),
  );
});
watch([query, direction, result, path], () => (page.value = 1)); // a new search starts on page 1
const pages = computed(() => Math.max(1, Math.ceil(matching.value.length / PAGE)));
const shown = computed(() => matching.value.slice((page.value - 1) * PAGE, page.value * PAGE).map(({ raw: _, ...cells }) => cells));
const columns = computed(() =>
  (["when", "direction", "size", "duration", "path", "result"] as const).map((key) => ({ key, header: String($t(`desktop.stats.col.${key}`)) })),
);
const any = computed(() => ({ value: "all", label: String($t("desktop.stats.any")) }));
const directionOptions = computed(() => [any.value, ...["send", "receive"].map((v) => ({ value: v, label: String($t(`desktop.stats.dir.${v}`)) }))]);
const resultOptions = computed(() => [any.value, ...["completed", "failed", "declined"].map((v) => ({ value: v, label: String($t(`desktop.stats.result.${v}`)) }))]);
const pathOptions = computed(() => [any.value, ...[...new Set((data.value?.rows ?? []).map((r) => r.path).filter((p): p is string => !!p))].sort().map((v) => ({ value: v, label: routeName(v) }))]);
const pagerLabels = computed(() => ({
  nav: String($t("pager.nav")),
  first: String($t("pager.first")),
  previous: String($t("pager.previous")),
  next: String($t("pager.next")),
  last: String($t("pager.last")),
  page: (n: number) => String($t("pager.page", { n })),
}));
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
    <ErrorMessage v-if="error" :error="error" />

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
      <h3 class="m-0 text-lg font-semibold">{{ $t("desktop.stats.totalsTitle") }}</h3>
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
      <section v-else class="flex flex-col gap-3" data-testid="stats-table">
        <div class="flex flex-wrap items-start gap-3">
          <Input v-model="query" type="search" size="sm" class="min-w-48 flex-1" :label="String($t('desktop.stats.search'))" :hint="String($t('desktop.stats.searchHint'))" data-testid="stats-search" />
          <Select v-model="direction" size="sm" :label="String($t('desktop.stats.filterDirection'))" :options="directionOptions" data-testid="stats-filter-direction" />
          <Select v-model="result" size="sm" :label="String($t('desktop.stats.filterResult'))" :options="resultOptions" data-testid="stats-filter-result" />
          <Select v-model="path" size="sm" :label="String($t('desktop.stats.filterPath'))" :options="pathOptions" data-testid="stats-filter-path" />
        </div>
        <p v-if="!matching.length" class="m-0 text-sm text-muted" role="status" data-testid="stats-no-match">{{ $t("desktop.stats.noMatch") }}</p>
        <template v-else>
          <div class="overflow-x-auto">
            <Table size="sm" :columns="columns" :rows="shown" :caption="String($t('desktop.stats.tableCaption'))" class="tabular-nums" data-testid="stats-rows" />
          </div>
          <div class="flex flex-wrap items-center gap-3">
            <span class="text-sm text-muted tabular-nums" role="status" data-testid="stats-showing">{{
              $t("desktop.stats.showing", { from: (page - 1) * PAGE + 1, to: Math.min(page * PAGE, matching.length), n: matching.length })
            }}</span>
            <Pagination v-if="pages > 1" v-model:page="page" :page-count="pages" size="sm" class="ml-auto" :labels="pagerLabels" data-testid="stats-pages" />
          </div>
        </template>
      </section>
      <div v-if="data.rows.length" class="flex flex-wrap items-center gap-2">
        <Button variant="secondary" size="sm" :loading="doing === 'csv'" :disabled="busy" data-testid="stats-export-csv" @click="exportAs('csv')">{{ $t("desktop.stats.exportCsv") }}</Button>
        <Button variant="secondary" size="sm" :loading="doing === 'json'" :disabled="busy" data-testid="stats-export-json" @click="exportAs('json')">{{ $t("desktop.stats.exportJson") }}</Button>
        <Button variant="ghost" size="sm" class="ml-auto" :loading="doing === 'clear'" :disabled="busy" data-testid="stats-clear" @click="clearing = true">{{ $t("desktop.stats.clear") }}</Button>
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
