<script setup lang="ts">
// Paired devices and each way to reach them, with latency and speed. Latency
// (and a speed test, if the user turned it on) is measured as the list
// loads; "Test speed" runs a speed test on one connection or all of them.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { onMounted, ref, shallowRef, watch } from "vue";
import { useI18n } from "#imports";
import InfoTip from "@halyard/ui/app/components/InfoTip.vue";
import { useProblem } from "@halyard/ui/app/composables/useProblem";
import ErrorBoundary from "@halyard/ui/app/components/ErrorBoundary.vue";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import DeviceMark from "@halyard/ui/app/components/DeviceMark.vue";
import PeerHistory from "./PeerHistory.vue";
import DeviceFolders from "./DeviceFolders.vue";
import { useRouteName } from "@halyard/ui/app/composables/useRouteName";
import { Button, Dialog, Skeleton, SkeletonGroup } from "@crystal-neuo/vue";
import { ChartLine, Gauge, Plus, RefreshCw, Unlink } from "@lucide/vue";
import { Service as Sessions } from "#bindings/core";
import { formatSpeed } from "@halyard/ui/app/utils/rate";
import { useMeasureSettings } from "../composables/useMeasureSettings";
import { usePairing } from "../composables/usePairing";
import type { GrantInfo, SyncInfo } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/daemon/models";
import type { Connection, PeerConnections } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";

const props = defineProps<{ folders?: boolean }>(); // also show what is shared and synced with each device
const emit = defineEmits<{ manage: [section: "grants" | "sync"]; ready: [] }>();
const { $t } = useI18n();
const problem = useProblem();
const { latency, speed } = useMeasureSettings();
const pairing = usePairing();
const devices = shallowRef<PeerConnections[]>([]);
const loading = ref(false);
const testing = ref(""); // "peer" or "peer/connection" while a test runs
const error = ref(""); // the list couldn't be read: shown instead of it
const failed = ref(""); // a test or unpair failed: shown above the list, which stays
const history = ref(""); // the device whose history shows
const tested = ref(0); // bumps after a test, so an open history reloads

async function load() {
  loading.value = true;
  try {
    devices.value = ((await Sessions.Peers(latency.value, speed.value)) ?? []).filter((p): p is PeerConnections => !!p && p.paired);
    error.value = "";
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    loading.value = false;
  }
}
const grants = shallowRef<GrantInfo[] | null>(null);
const syncs = shallowRef<SyncInfo[] | null>(null);
async function loadFolders() {
  const caps = (await Sessions.Capabilities().catch(() => null)) ?? [];
  if (caps.includes("grants")) grants.value = ((await Sessions.Grants().catch(() => null)) ?? []).filter((g): g is GrantInfo => !!g);
  if (caps.includes("sync")) syncs.value = ((await Sessions.Syncs().catch(() => null)) ?? []).filter((p): p is SyncInfo => !!p);
}
onMounted(async () => {
  if (props.folders) void loadFolders();
  await load();
  emit("ready");
});
watch(pairing.paired, load); // a device was just paired

async function test(p: PeerConnections, connection = "") {
  testing.value = connection ? `${p.id}/${connection}` : p.id;
  failed.value = "";
  try {
    const results = (await Sessions.TestPeer(p.id, connection)) ?? [];
    // Fold the results into the list (a new array, so the view updates).
    devices.value = devices.value.map((d) =>
      d.id !== p.id
        ? d
        : {
            ...d,
            connections: (d.connections ?? []).map((c) => {
              const r = results.find((r) => r?.connection === c?.name);
              return r && c ? { ...c, measurement: r.measurement ?? c.measurement, error: r.error ?? "" } : c;
            }),
          },
    );
  } catch (e) {
    failed.value = e instanceof Error ? e.message : String(e);
  } finally {
    testing.value = "";
    tested.value++;
  }
}

// Unpairing asks first; the list drops the device once it's done.
const removing = shallowRef<PeerConnections | null>(null);
const removingName = () => removing.value?.name || removing.value?.id.slice(0, 9) || "";
async function remove() {
  const p = removing.value;
  removing.value = null;
  if (!p) return;
  failed.value = "";
  testing.value = `remove:${p.id}`; // its Unpair spins; the rest wait
  try {
    await Sessions.RemovePeer(p.id);
    devices.value = devices.value.filter((d) => d.id !== p.id);
  } catch (e) {
    failed.value = e instanceof Error ? e.message : String(e);
  } finally {
    testing.value = "";
  }
}

const label = useRouteName();
const busy = (p: PeerConnections, c?: Connection | null) => testing.value === p.id || (!!c && testing.value === `${p.id}/${c.name}`);
</script>

<template>
  <div class="flex h-full flex-col gap-3">
    <div class="flex flex-wrap items-center gap-2">
      <div class="flex min-w-48 flex-1 items-center gap-2">
        <p class="m-0 min-w-0 text-sm text-muted">{{ $t("desktop.devices.hint") }}</p>
        <InfoTip :about="String($t('desktop.devices.test'))" :text="String($t('desktop.devices.speedTip'))" />
      </div>
      <Button class="ml-auto shrink-0 whitespace-nowrap" variant="secondary" size="sm" data-testid="pair-open" @click="pairing.show('show')">
        <Plus :size="14" :stroke-width="1.75" aria-hidden="true" />{{ $t("desktop.pair.open") }}
      </Button>
      <Button variant="ghost" size="sm" :disabled="loading" data-testid="devices-refresh" @click="load">
        <RefreshCw :size="14" :stroke-width="1.75" aria-hidden="true" />
        <span class="sr-only">{{ $t("desktop.devices.refresh") }}</span>
      </Button>
    </div>
    <ErrorMessage v-if="failed && !error" :error="failed" data-testid="devices-failed" />
    <ErrorMessage v-if="error" :error="error" />
    <div v-else-if="!devices.length && !loading" class="grid flex-1 place-content-center gap-1 text-center" data-testid="devices-empty">
      <p class="font-semibold">{{ $t("desktop.devices.none") }}</p>
      <p class="max-w-[44ch] text-sm text-muted">{{ $t("desktop.devices.noneHint") }}</p>
    </div>
    <SkeletonGroup v-else-if="loading && !devices.length" :label="String($t('desktop.devices.loading'))" data-testid="devices-loading">
      <Skeleton variant="text" :lines="2" />
      <Skeleton variant="text" :lines="2" />
    </SkeletonGroup>
    <ul v-else class="flex flex-col gap-4" aria-live="polite" :aria-busy="loading">
      <li v-for="p in devices" :key="p.id" class="flex flex-col gap-1.5" data-testid="device">
        <ErrorBoundary :where="String($t('errors.device'))">
        <div class="flex items-center gap-2 text-sm">
          <DeviceMark :id="p.id" />
          <span class="min-w-0 truncate font-medium">{{ p.name || p.id.slice(0, 9) }}</span>
          <Button class="ml-auto" variant="secondary" size="sm" :disabled="!!testing || !p.connections?.length" data-testid="test-all" @click="test(p)">
            <Gauge :size="14" :stroke-width="1.75" aria-hidden="true" />{{ $t(busy(p) ? "desktop.devices.testing" : "desktop.devices.testAll") }}
          </Button>
          <Button
            variant="ghost"
            size="sm"
            :aria-expanded="history === p.id"
            :title="String($t('desktop.devices.history'))"
            data-testid="history-toggle"
            @click="history = history === p.id ? '' : p.id"
          >
            <ChartLine :size="14" :stroke-width="1.75" aria-hidden="true" />
            <span class="sr-only">{{ $t("desktop.devices.historyOf", { name: p.name || p.id.slice(0, 9) }) }}</span>
          </Button>
          <Button variant="ghost" size="sm" :loading="testing === `remove:${p.id}`" :disabled="!!testing" :title="String($t('desktop.devices.remove'))" data-testid="unpair" @click="removing = p">
            <Unlink :size="14" :stroke-width="1.75" aria-hidden="true" />
            <span class="sr-only">{{ $t("desktop.devices.removeLabel", { name: p.name || p.id.slice(0, 9) }) }}</span>
          </Button>
        </div>
        <p v-if="!p.connections?.length" class="m-0 text-xs text-muted">{{ $t("desktop.devices.noConnections") }}</p>
        <ul v-else class="flex flex-col gap-1 border-l border-line pl-3">
          <li v-for="c in p.connections.filter(Boolean)" :key="c!.name" class="flex items-center gap-3 text-xs" data-testid="connection" :data-name="c!.name">
            <span class="w-28 shrink-0 text-muted">{{ label(c!.name) }}</span>
            <template v-if="c!.measurement">
              <span class="tabular-nums" data-testid="latency">{{ $t("desktop.devices.latency", { ms: (c!.measurement.latencyMs ?? 0).toFixed(1) }) }}</span>
              <span v-if="c!.measurement.bytesPerSecond" class="tabular-nums" data-testid="speed">{{ $t("desktop.devices.speed", { speed: formatSpeed(c!.measurement.bytesPerSecond) }) }}</span>
            </template>
            <!-- A refusal after an earlier result (one speed test per 30 s) keeps that result and says why. -->
            <span v-if="c!.error" :class="['min-w-0 truncate', c!.measurement ? 'text-muted' : 'text-danger']" :title="problem(c!.error)" data-testid="conn-error">{{ c!.measurement ? problem(c!.error) : $t("desktop.devices.unreachable") }}</span>
            <span v-else-if="!c!.measurement" class="text-muted">{{ $t("desktop.devices.notMeasured") }}</span>
            <Button class="ml-auto" variant="ghost" size="sm" :disabled="!!testing" data-testid="test-one" @click="test(p, c!.name)">
              {{ $t(busy(p, c) ? "desktop.devices.testing" : "desktop.devices.test") }}
            </Button>
          </li>
        </ul>
        <DeviceFolders v-if="folders" :peer="p.id" :name="p.name || p.id.slice(0, 9)" :grants="grants" :syncs="syncs" @manage="(s) => emit('manage', s)" />
        <PeerHistory v-if="history === p.id" class="border-l border-line pl-3" :peer="p.id" :name="p.name || p.id.slice(0, 9)" :refresh="tested" />
        </ErrorBoundary>
      </li>
    </ul>

    <Dialog
      :open="!!removing"
      variant="destructive"
      :title="String($t('desktop.devices.removeTitle', { name: removingName() }))"
      :description="String($t('desktop.devices.removeText', { name: removingName() }))"
      :confirm-label="String($t('desktop.devices.remove'))"
      :cancel-label="String($t('desktop.send.cancel'))"
      @update:open="(v: boolean) => !v && (removing = null)"
      @confirm="remove"
    />
  </div>
</template>
