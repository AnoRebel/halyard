<script setup lang="ts">
// Send from the app: files (picker or dropped on the window) or text, to one
// or more devices, in an encryption mode. Unencrypted asks first; the core
// refuses it without that confirmation too. Sessions show in Transfers.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from "vue";
import { useI18n } from "#imports";
import InfoTip from "@halyard/ui/app/components/InfoTip.vue";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import DeviceMark from "@halyard/ui/app/components/DeviceMark.vue";
import RenameField from "@halyard/ui/app/components/RenameField.vue";
import { badName } from "@halyard/ui/app/utils/names";
import { useRouteName } from "@halyard/ui/app/composables/useRouteName";
import { Button, Dialog, SegmentedControl, Select, Textarea } from "@crystal-neuo/vue";
import { formatClock } from "@halyard/ui/app/utils/rate";
import { File, FolderOpen, RefreshCw, X } from "@lucide/vue";
import { Events } from "@wailsio/runtime";
import { Service as Sessions } from "#bindings/core";
import { useMeasureSettings } from "../composables/useMeasureSettings";
import { usePairing } from "../composables/usePairing";
import { useSendDraft } from "../composables/useSendDraft";
import { useShellRequests } from "../composables/useShellRequests";
import { onAndroid } from "../utils/platform";
import type { PeerConnections } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";

// aim: a device to send to (Station's selected device); the others can still be added.
const props = defineProps<{ aim?: string }>();
const { $t } = useI18n();
const { latency } = useMeasureSettings(); // recipients: latency per the setting, never a speed test
const peers = shallowRef<PeerConnections[]>([]);
const looking = ref(true);
const { files, names, text, to, mode, via } = useSendDraft();
const size = ref<number | null>(null); // bytes to send, for the estimate
const confirm = ref(false);
const busy = ref(false);
const error = ref("");
const sent = ref("");

async function look() {
  looking.value = true;
  try {
    peers.value = ((await Sessions.Peers(latency.value, false)) ?? []).filter((p): p is PeerConnections => !!p && p.paired);
    error.value = "";
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    looking.value = false;
  }
}
let off: (() => void) | undefined;
onMounted(() => {
  look();
  off = Events.On("halyard:files-dropped", (ev) => add(((ev.data as string[] | null) ?? []).filter(Boolean)));
});
onBeforeUnmount(() => off?.());
watch(usePairing().paired, look); // a device was just paired

watch(
  () => props.aim,
  (id) => id && (to.value = [id]),
  { immediate: true },
);

const nameTo = (f: string) => names.value[f] ?? base(f);
function checkName(f: string, name: string): string {
  if (badName(name)) return String($t("rename.bad"));
  return files.value.some((x) => x !== f && nameTo(x).toLowerCase() === name.toLowerCase()) ? String($t("rename.taken")) : "";
}
function remove(f: string) {
  files.value = files.value.filter((x) => x !== f);
  names.value = Object.fromEntries(Object.entries(names.value).filter(([k]) => k !== f));
}
const add = (paths: string[]) => (files.value = [...new Set([...files.value, ...paths])]);
// What another app shared with Halyard.
const { shared } = useShellRequests();
watch(
  shared,
  (s) => {
    if (!s) return;
    shared.value = undefined;
    if (s.files.length) add(s.files);
    else {
      files.value = []; // files would go instead of the text
      text.value = s.text;
    }
  },
  { immediate: true },
);
async function pick() {
  add(((await Sessions.PickFiles()) ?? []).filter(Boolean));
}
// A document from another app (Android) is content://…#name, name escaped.
const base = (p: string) => (p.startsWith("content://") && p.includes("#") ? decodeURIComponent(p.slice(p.indexOf("#") + 1)) : (p.split(/[\\/]/).filter(Boolean).pop() ?? p));
const toggle = (id: string) => (to.value = to.value.includes(id) ? to.value.filter((x) => x !== id) : [...to.value, id]);
const nameOf = (id: string) => peers.value.find((p) => p.id === id)?.name || id.slice(0, 9);

// The size of what would be sent: files measured by the core, text locally.
watch(
  [files, text],
  async ([fs, t]) => {
    if (!fs.length) return void (size.value = t.trim() ? new TextEncoder().encode(t).length : null);
    try {
      size.value = await Sessions.Size(fs);
    } catch {
      size.value = null;
    }
  },
  { immediate: true },
);
const pathLabel = useRouteName();
const chosen = computed(() => peers.value.filter((p) => to.value.includes(p.id) && (p.connections?.length ?? 0) > 0));
const viaOptions = (p: PeerConnections) => [
  { value: "auto", label: String($t("desktop.send.auto")) },
  ...(p.connections ?? []).flatMap((c) =>
    c ? [{ value: c.name, label: c.measurement?.latencyMs ? `${pathLabel(c.name)} (${c.measurement.latencyMs.toFixed(1)} ms)` : pathLabel(c.name) }] : [],
  ),
];
// About how long, from the latest speed test of the chosen connection (or,
// when automatic, of the first one that has been tested). Nothing without both.
function estimate(p: PeerConnections) {
  const cs = (p.connections ?? []).filter((c) => !!c);
  const c = via.value[p.id] ? cs.find((c) => c.name === via.value[p.id]) : cs.find((c) => c.measurement?.bytesPerSecond);
  const bps = c?.measurement?.bytesPerSecond;
  if (!size.value || !bps || !c) return "";
  return String($t("desktop.send.estimate", { time: formatClock(Math.max(1, Math.round(size.value / bps))), path: pathLabel(c.name) }));
}

const what = computed(() => (files.value.length ? "files" : text.value.trim() ? "text" : ""));
const ready = computed(() => !!what.value && to.value.length > 0 && !busy.value);
// While the devices load, one chosen earlier has no name yet: just "Send".
const label = computed(() =>
  to.value.length === 1 && looking.value && !peers.value.length ? $t("desktop.send.send") : to.value.length === 1 ? $t("desktop.send.to", { name: nameOf(to.value[0]!) }) : to.value.length ? $t("desktop.send.toMany", { n: to.value.length }) : $t("desktop.send.send"),
);
const modes = computed(() => ["e2e", "transport", "none"].map((value) => ({ value, label: String($t(`desktop.send.mode.${value}`)) })));

async function send(unencrypted = false) {
  if (!ready.value) return;
  if (mode.value === "none" && !unencrypted) {
    confirm.value = true;
    return;
  }
  busy.value = true;
  error.value = sent.value = "";
  try {
    await Sessions.Send({ paths: files.value, names: names.value, text: files.value.length ? "" : text.value, to: to.value, mode: mode.value, unencrypted, via: via.value });
    sent.value = String(to.value.length === 1 ? $t("desktop.send.sendingTo", { name: nameOf(to.value[0]!) }) : $t("desktop.send.sendingToMany", { n: to.value.length }));
    files.value = [];
    names.value = {};
    text.value = "";
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <div class="flex flex-col gap-4" data-testid="send-panel">
    <div class="send-drop flex flex-col gap-2 rounded-lg p-3" data-file-drop-target data-testid="send-drop" data-tour="drop">
      <div v-if="files.length" class="flex flex-col gap-1">
        <div v-for="f in files" :key="f" class="flex items-center gap-2 text-sm">
          <File :size="16" :stroke-width="1.75" class="shrink-0 text-muted" aria-hidden="true" />
          <RenameField :name="nameTo(f)" :disabled="busy" :check="(n) => checkName(f, n)" @rename="(n) => (names = { ...names, [f]: n })">
            <span class="min-w-0 truncate font-medium" :title="f">{{ nameTo(f) }}</span>
          </RenameField>
          <Button variant="ghost" size="sm" class="ml-auto" @click="remove(f)">
            <X :size="14" :stroke-width="1.75" aria-hidden="true" /><span class="sr-only">{{ $t("desktop.send.remove", { name: nameTo(f) }) }}</span>
          </Button>
        </div>
      </div>
      <p v-else class="m-0 text-sm text-muted">{{ $t(onAndroid() ? "desktop.send.share" : "desktop.send.drop") }}</p>
      <Button variant="secondary" size="sm" class="self-start" data-testid="pick-files" data-reveal="files" @click="pick">
        <FolderOpen :size="14" :stroke-width="1.75" aria-hidden="true" />{{ $t("desktop.send.choose") }}
      </Button>
    </div>
    <Textarea v-if="!files.length" v-model="text" data-reveal="text" :label="String($t('desktop.send.text'))" :rows="3" />

    <section class="flex flex-col gap-2" :aria-label="String($t('desktop.send.toLabel'))">
      <div class="flex items-center gap-2">
        <h3 class="m-0 text-sm font-semibold">{{ $t("desktop.send.toLabel") }}</h3>
        <Button variant="ghost" size="sm" class="ml-auto" :disabled="looking" @click="look">
          <RefreshCw :size="14" :stroke-width="1.75" :class="{ 'motion-safe:animate-spin': looking }" aria-hidden="true" /><span class="sr-only">{{ $t("desktop.send.refresh") }}</span>
        </Button>
      </div>
      <div v-if="looking && !peers.length" class="flex gap-2" aria-busy="true">
        <span v-for="i in 3" :key="i" class="send-skeleton h-9 w-32 rounded-lg" />
      </div>
      <p v-else-if="!peers.length" class="m-0 text-sm text-muted" data-testid="no-peers">{{ $t("desktop.send.noPeers") }}</p>
      <div v-else class="flex flex-wrap gap-2">
        <button
          v-for="p in peers"
          :key="p.id"
          type="button"
          class="send-peer flex items-center gap-2 rounded-lg px-2.5 py-1.5 text-sm"
          :aria-pressed="to.includes(p.id)"
          data-testid="peer"
          @click="toggle(p.id)"
        >
          <DeviceMark :id="p.id" />
          <span class="font-medium">{{ p.name || p.id.slice(0, 9) }}</span>
          <span v-if="p.sources?.length" class="text-xs text-muted">{{ p.sources.map(pathLabel).join(", ") }}</span>
        </button>
      </div>
    </section>

    <div v-if="chosen.length" class="flex flex-col gap-2" data-testid="via">
      <div v-for="p in chosen" :key="p.id" class="flex flex-wrap items-end gap-3">
        <Select
          :model-value="via[p.id] ?? 'auto'"
          :label="String($t('desktop.send.viaLabel', { name: p.name || p.id.slice(0, 9) }))"
          :options="viaOptions(p)"
          size="sm"
          :data-testid="`via-${p.id}`"
          @update:model-value="(v: string) => (via = v === 'auto' ? Object.fromEntries(Object.entries(via).filter(([k]) => k !== p.id)) : { ...via, [p.id]: v })"
        />
        <p v-if="estimate(p)" class="m-0 pb-1.5 text-xs text-muted tabular-nums" data-testid="estimate">{{ estimate(p) }}</p>
      </div>
    </div>

    <SegmentedControl v-model="mode" :label="String($t('desktop.send.modeLabel'))" :options="modes" size="sm" data-tour="encryption" />
    <div class="m-0 text-xs text-muted -mt-2">
      {{ $t(`desktop.send.modeHint.${mode}`) }}
      <InfoTip :about="String($t(`desktop.send.mode.${mode}`))" :text="String($t(`desktop.send.modeTip.${mode}`))" />
    </div>

    <div class="flex items-center gap-3">
      <Button :loading="busy" :disabled="!ready" data-testid="send" @click="send()">{{ label }}</Button>
      <p v-if="sent" class="m-0 text-sm text-muted" role="status">{{ sent }}</p>
    </div>
    <ErrorMessage v-if="error" :error="error" />

    <Dialog
      v-model:open="confirm"
      variant="destructive"
      :title="String($t('desktop.send.unencryptedTitle'))"
      :description="String($t('desktop.send.unencryptedText'))"
      :confirm-label="String($t('desktop.send.unencryptedConfirm'))"
      :cancel-label="String($t('desktop.send.cancel'))"
      @confirm="send(true)"
    />
  </div>
</template>

<style>
.send-drop { border: 1.5px dashed var(--border-default); transition: border-color var(--motion-duration-fast, 120ms), background-color var(--motion-duration-fast, 120ms); }
/* Wails adds this class while files are dragged over a drop target. */
.send-drop.file-drop-target-active { border-color: var(--accent-primary-base); background: color-mix(in oklab, var(--accent-primary-base) 8%, transparent); }
.send-peer { border: 1px solid var(--border-subtle); background: var(--surface-raised); color: var(--content-primary); transition: border-color var(--motion-duration-fast, 120ms), box-shadow var(--motion-duration-fast, 120ms); }
.send-peer:hover { border-color: var(--border-default); }
.send-peer[aria-pressed="true"] { border-color: var(--accent-primary-base); box-shadow: inset 0 0 0 1px var(--accent-primary-base); }
.send-peer:focus-visible { outline: 2px solid var(--accent-primary-base); outline-offset: 2px; }
.send-peer:active { transform: translateY(1px); }
@media (prefers-reduced-motion: reduce) { .send-drop, .send-peer { transition: none; } .send-peer:active { transform: none; } }
.send-skeleton { background: var(--surface-raised-3, var(--border-subtle)); opacity: .6; }
</style>
