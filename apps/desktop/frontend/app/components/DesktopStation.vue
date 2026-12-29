<script setup lang="ts">
// Station: the start page with your devices first. Paired devices as tiles;
// the one chosen is where the send pad aims, and beside it are its
// connections (route, latency, speed) and its speed history. Transfers sit
// below. Without paired devices it explains pairing instead.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, nextTick, onMounted, ref, shallowRef, watch } from "vue";
import { useI18n } from "#imports";
import { useProblem } from "@halyard/ui/app/composables/useProblem";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { Button, Skeleton, SkeletonGroup } from "@crystal-neuo/vue";
import { ArrowLeftRight, Plus, Send } from "@lucide/vue";
import { useRouteName } from "@halyard/ui/app/composables/useRouteName";
import { formatSpeed } from "@halyard/ui/app/utils/rate";
import { Service as Sessions } from "#bindings/core";
import ErrorBoundary from "@halyard/ui/app/components/ErrorBoundary.vue";
import DesktopSendPanel from "./DesktopSendPanel.vue";
import DesktopTransfersPanel from "./DesktopTransfersPanel.vue";
import DeviceTile from "./DeviceTile.vue";
import PeerHistory from "./PeerHistory.vue";
import RequestList from "./RequestList.vue";
import { useMeasureSettings } from "../composables/useMeasureSettings";
import { usePairing } from "../composables/usePairing";
import type { PeerConnections } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";

const { $t } = useI18n();
const problem = useProblem();
const routeName = useRouteName();
const { latency } = useMeasureSettings();
const pairing = usePairing();
const devices = shallowRef<PeerConnections[]>([]);
const loading = ref(true);
const error = ref("");
const measureError = ref("");
// ready: the devices are on screen (once), for Station's tour.
const emit = defineEmits<{ ready: [] }>();
let announced = false;
const picked = ref("");

// The tiles show at once; latency (probing an offline device can take a
// few seconds) fills in after.
const list = async (measure: boolean) => {
  devices.value = ((await Sessions.Peers(measure, false)) ?? []).filter((p): p is PeerConnections => !!p && p.paired);
  // Aim at a reachable device first.
  if (!devices.value.some((d) => d.id === picked.value)) picked.value = (devices.value.find((d) => d.connections?.length) ?? devices.value[0])?.id ?? "";
};
const message = (e: unknown) => (e instanceof Error ? e.message : String(e));
// Only failing to list devices replaces the page; a failed latency check
// keeps the devices on screen and says so.
async function load() {
  loading.value = true;
  try {
    await list(false);
    error.value = "";
  } catch (e) {
    error.value = message(e);
    return;
  } finally {
    loading.value = false;
  }
  await nextTick();
  if (!announced) {
    announced = true;
    emit("ready");
  }
  if (!latency.value) return;
  try {
    await list(true);
    measureError.value = "";
  } catch (e) {
    measureError.value = message(e);
  }
}
onMounted(load);
watch(pairing.paired, load); // a device was just paired

const device = computed(() => devices.value.find((d) => d.id === picked.value));
const name = (p: PeerConnections) => p.name || p.id.slice(0, 9);
</script>

<template>
  <div class="flex flex-col gap-3" data-testid="layout-station">
    <div class="hidden lg:contents"><ErrorBoundary :where="String($t('home.receive'))"><RequestList /></ErrorBoundary></div>
    <ErrorMessage v-if="error" :error="error" />
    <SkeletonGroup v-else-if="loading && !devices.length" :label="String($t('desktop.devices.loading'))">
      <Skeleton variant="text" :lines="3" />
    </SkeletonGroup>
    <section v-else-if="!devices.length" class="grid place-items-center gap-3 rounded-lg border border-dashed border-line-soft px-6 py-16 text-center" data-testid="station-empty">
      <p class="m-0 font-semibold">{{ $t("desktop.station.empty") }}</p>
      <p class="m-0 max-w-[48ch] text-sm text-muted">{{ $t("desktop.station.emptyHint") }}</p>
      <Button variant="primary" data-testid="station-pair" @click="pairing.show('show')">
        <Plus :size="16" :stroke-width="1.75" aria-hidden="true" />{{ $t("desktop.pair.open") }}
      </Button>
    </section>

    <div v-else class="grid gap-3 lg:grid-cols-12">
      <nav class="flex flex-col gap-2 lg:col-span-3" :aria-label="String($t('desktop.devices.title'))" data-tour="station-devices">
        <ErrorBoundary v-for="p in devices" :key="p.id" :where="String($t('errors.device'))" corner><DeviceTile :peer="p" :selected="p.id === picked" @select="picked = p.id" /></ErrorBoundary>
        <p v-if="measureError" class="m-0 text-xs text-muted" data-testid="measure-error">{{ $t("desktop.station.measureFailed", { error: problem(measureError) }) }}</p>
        <Button variant="ghost" size="sm" class="self-start" data-testid="pair-open" @click="pairing.show('show')">
          <Plus :size="14" :stroke-width="1.75" aria-hidden="true" />{{ $t("desktop.pair.open") }}
        </Button>
      </nav>

      <section class="station-card flex min-w-0 flex-col lg:col-span-5" data-panel="send" :aria-label="String($t('desktop.station.sendTo', { name: device ? name(device) : '' }))">
        <header class="flex h-11 items-center gap-2 border-b border-line-soft px-4">
          <Send :size="16" :stroke-width="1.75" class="text-muted" aria-hidden="true" />
          <h2 class="m-0 truncate text-[0.9375rem] font-semibold">{{ $t("desktop.station.sendTo", { name: device ? name(device) : "" }) }}</h2>
        </header>
        <div class="p-4"><ErrorBoundary :where="String($t('home.send'))"><DesktopSendPanel :aim="picked" /></ErrorBoundary></div>
      </section>

      <section v-if="device" class="station-card flex min-w-0 flex-col gap-3 p-4 lg:col-span-4" data-testid="station-detail" data-tour="station-detail" :aria-label="name(device)">
        <h2 class="m-0 text-[0.9375rem] font-semibold">{{ $t("desktop.station.connections") }}</h2>
        <p v-if="!device.connections?.length" class="m-0 text-sm text-muted">{{ $t("desktop.devices.noConnections") }}</p>
        <ul v-else class="m-0 flex list-none flex-col gap-1.5 p-0">
          <li v-for="c in device.connections.filter(Boolean)" :key="c!.name" class="flex items-center gap-3 text-sm" data-testid="station-connection">
            <span class="min-w-28 text-muted">{{ routeName(c!.name) }}</span>
            <span v-if="c!.measurement?.latencyMs" class="tabular-nums">{{ $t("desktop.devices.latency", { ms: c!.measurement.latencyMs.toFixed(1) }) }}</span>
            <span v-if="c!.measurement?.bytesPerSecond" class="tabular-nums">{{ $t("desktop.devices.speed", { speed: formatSpeed(c!.measurement.bytesPerSecond) }) }}</span>
            <span v-if="!c!.measurement" class="text-muted">{{ $t("desktop.devices.notMeasured") }}</span>
          </li>
        </ul>
        <ErrorBoundary :where="String($t('desktop.devices.history'))"><PeerHistory :key="device.id" :peer="device.id" :name="name(device)" /></ErrorBoundary>
      </section>
    </div>

    <section class="station-card flex flex-col" data-panel="transfers">
      <header class="flex h-11 items-center gap-2 border-b border-line-soft px-4">
        <ArrowLeftRight :size="16" :stroke-width="1.75" class="text-muted" aria-hidden="true" />
        <h2 class="m-0 text-[0.9375rem] font-semibold">{{ $t("home.transfers") }}</h2>
      </header>
      <div class="min-h-40 p-4"><ErrorBoundary :where="String($t('home.transfers'))"><DesktopTransfersPanel /></ErrorBoundary></div>
    </section>
  </div>
</template>

<style scoped>
.station-card {
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg, 12px);
  background: var(--surface-raised);
}
</style>
