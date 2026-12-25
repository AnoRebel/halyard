<script setup lang="ts">
// One transfer in a small window: what, to which devices, Send, then its
// progress. Always end to end encrypted; the Send panel has the other choices.
// A device that isn't found can be chosen too: the core then waits for it.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from "vue";
import { useIntervalFn, useTimeoutFn } from "@vueuse/core";
import { useI18n } from "#imports";
import { Button, Textarea } from "@crystal-neuo/vue";
import DeviceMark from "@halyard/ui/app/components/DeviceMark.vue";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import TransferRow from "@halyard/ui/app/components/TransferRow.vue";
import { useRouteName } from "@halyard/ui/app/composables/useRouteName";
import { Check, File, FolderOpen, RefreshCw, X } from "@lucide/vue";
import { Events } from "@wailsio/runtime";
import { Service as Sessions } from "#bindings/core";
import { Service as Links } from "#bindings/links";
import { Service as Quick } from "#bindings/quick";
import { isHere, usePeerSearch } from "../composables/usePeerSearch";
import { useSessionRow } from "../composables/useSessionRow";
import { useShellRequests } from "../composables/useShellRequests";
import { fileName } from "../utils/files";
import { onAndroid } from "../utils/platform";
import type { SessionInfo } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";

const SHOWN = 4; // files listed by name; the rest are counted
const CLOSE_AFTER = 2500;

const emit = defineEmits<{ close: [] }>();
const android = onAndroid();
const { $t } = useI18n();
const routeName = useRouteName();
const { peers, looking, error: searchError, look } = usePeerSearch();
const { what, stateOf, recipients } = useSessionRow();
const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

const files = ref<string[]>([]);
const text = ref("");
const to = ref<string[]>([]);
const busy = ref(false);
const error = ref("");
const session = shallowRef<SessionInfo>();

async function take() {
  const added = ((await Quick.Take().catch(() => null)) ?? []).filter(Boolean);
  if (added.length && session.value) again(); // the one before goes on by itself
  add(added);
}
const add = (paths: string[]) => (files.value = [...new Set([...files.value, ...paths])]);
async function pick() {
  try {
    add(((await Sessions.PickFiles()) ?? []).filter(Boolean));
  } catch (e) {
    error.value = message(e);
  }
}
// On Android: what was shared, before the page opened or while it is open.
const { shared } = useShellRequests();
function takeShared() {
  const s = shared.value;
  if (!s) return;
  shared.value = undefined;
  if (session.value) again();
  if (s.text && !s.files.length) files.value = []; // files would go instead of the text
  add(s.files);
  if (s.text) text.value = s.text;
  if (s.to) to.value = [s.to];
}
let offs: (() => void)[] = [];
onMounted(() => {
  offs = [
    Events.On("halyard:quick", take),
    Events.On("halyard:shared", async () => {
      const s = await Links.TakeShared().catch(() => null);
      if (s?.quick) shared.value = { files: s.files ?? [], text: s.text, to: s.to };
      takeShared();
    }),
  ];
  takeShared();
  void take();
  void look();
});
onBeforeUnmount(() => offs.forEach((off) => off()));

const groups = computed(() =>
  [
    { key: "here", list: peers.value.filter(isHere) },
    { key: "away", list: peers.value.filter((p) => !isHere(p)) },
  ].filter((g) => g.list.length),
);
// With one device there is nothing to choose.
const only = () => (peers.value.length === 1 ? [peers.value[0]!.id] : []);
const known = (id: string) => peers.value.some((p) => p.id === id);
watch(peers, () => {
  to.value = to.value.filter(known); // another app can name any device
  if (!to.value.length) to.value = only();
});
const nameOf = (id: string) => peers.value.find((p) => p.id === id)?.name || id.slice(0, 9);
const toggle = (id: string) => (to.value = to.value.includes(id) ? to.value.filter((x) => x !== id) : [...to.value, id]);
const away = computed(() => to.value.filter((id) => !groups.value.some((g) => g.key === "here" && g.list.some((p) => p.id === id))));
const ready = computed(() => (files.value.length > 0 || !!text.value.trim()) && to.value.length > 0 && to.value.every(known) && !busy.value);
const label = computed(() =>
  String(
    !looking.value && away.value.length && away.value.length === to.value.length
      ? $t("desktop.quick.sendLater")
      : to.value.length === 1
        ? $t("desktop.send.to", { name: nameOf(to.value[0]!) })
        : to.value.length
          ? $t("desktop.send.toMany", { n: to.value.length })
          : $t("desktop.send.send"),
  ),
);

async function send() {
  if (!ready.value) return;
  busy.value = true;
  error.value = "";
  try {
    session.value = await Sessions.Send({ paths: files.value, text: files.value.length ? "" : text.value, to: to.value, mode: "e2e", unencrypted: false, wait: away.value.length > 0 });
  } catch (e) {
    error.value = message(e);
  } finally {
    busy.value = false;
  }
}

// ponytail: polls like Transfers does; one event stream for both if it ever matters.
useIntervalFn(async () => {
  const id = session.value?.id;
  if (!id) return;
  const s = ((await Sessions.Sessions().catch(() => null)) ?? []).find((s) => s?.id === id);
  if (s && session.value?.id === id) session.value = s;
}, 500);
const waitsFor = computed(() => (session.value && stateOf(session.value) === "waiting" ? session.value.peers.filter((p) => p.state === "waiting") : []));
const state = computed(() => session.value?.state ?? "");
const close = () => emit("close");
const { start, stop } = useTimeoutFn(close, CLOSE_AFTER, { immediate: false });
watch(state, (s) => (s === "completed" ? start() : stop()));
const ended = computed(() => ["completed", "partial", "declined", "failed", "paused"].includes(state.value));
async function retry() {
  busy.value = true;
  error.value = "";
  try {
    session.value = await Sessions.Resume(session.value!.id);
  } catch (e) {
    error.value = message(e);
  } finally {
    busy.value = false;
  }
}
function again() {
  session.value = undefined;
  files.value = [];
  to.value = only(); // not the last ones: this may be for someone else
  text.value = error.value = "";
}
</script>

<template>
  <div v-if="session" class="flex min-h-0 flex-1 flex-col gap-4" data-testid="quick-progress">
    <div class="min-h-0 flex-1 overflow-y-auto">
      <TransferRow
        direction="send"
        :what="what(session)"
        :state="stateOf(session)"
        :state-label="String($t(`desktop.transfers.state.${stateOf(session)}`))"
        :recipients="recipients(session)"
        :started="session.started_at"
        :ended="session.ended_at"
      >
        <ErrorMessage v-if="state === 'failed' && session.error" plain :error="session.error" />
      </TransferRow>
      <p v-if="waitsFor.length" class="mt-3 mb-0 text-sm text-muted" data-testid="quick-waiting">{{ waitsFor.length === 1 ? $t("desktop.quick.wait", { name: nameOf(waitsFor[0]!.id) }) : $t("desktop.quick.waitMany", { n: waitsFor.length }) }}</p>
      <p v-if="state === 'completed'" class="mt-3 mb-0 text-sm text-muted" role="status">{{ $t("desktop.quick.sent") }}</p>
    </div>
    <ErrorMessage v-if="error" :error="error" />
    <div class="flex flex-wrap gap-2">
      <Button v-if="state === 'failed'" :loading="busy" data-testid="quick-retry" @click="retry">{{ $t("desktop.quick.again") }}</Button>
      <Button :variant="state === 'failed' ? 'secondary' : 'primary'" data-testid="quick-close" @click="close">{{ $t(ended ? "desktop.quick.close" : "desktop.quick.background") }}</Button>
      <Button variant="ghost" data-testid="quick-another" @click="again">{{ $t("desktop.quick.another") }}</Button>
    </div>
  </div>

  <form v-else class="flex min-h-0 flex-1 flex-col gap-4" data-testid="quick-form" @submit.prevent="send">
    <div class="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-0.5">
      <div class="quick-drop flex flex-col gap-2 rounded-lg p-3" data-file-drop-target>
        <ul v-if="files.length" class="m-0 flex list-none flex-col gap-1 p-0">
          <li v-for="f in files.slice(0, SHOWN)" :key="f" class="flex items-center gap-2 text-sm" data-testid="quick-file">
            <File :size="16" :stroke-width="1.75" class="shrink-0 text-muted" aria-hidden="true" />
            <span class="min-w-0 truncate font-medium" :title="fileName(f)">{{ fileName(f) }}</span>
            <Button type="button" variant="ghost" size="sm" class="ml-auto" @click="files = files.filter((x) => x !== f)">
              <X :size="14" :stroke-width="1.75" aria-hidden="true" /><span class="sr-only">{{ $t("desktop.send.remove", { name: fileName(f) }) }}</span>
            </Button>
          </li>
          <li v-if="files.length > SHOWN" class="text-sm text-muted">{{ $t("desktop.quick.more", { n: files.length - SHOWN }) }}</li>
        </ul>
        <p v-else class="m-0 text-sm text-muted">{{ $t(android ? "desktop.quick.choose" : "desktop.quick.drop") }}</p>
        <Button type="button" variant="secondary" size="sm" class="self-start" data-testid="quick-pick" @click="pick">
          <FolderOpen :size="14" :stroke-width="1.75" aria-hidden="true" />{{ $t("desktop.send.choose") }}
        </Button>
      </div>
      <Textarea v-if="!files.length" v-model="text" :label="String($t('desktop.quick.textLabel'))" :rows="2" />

      <section class="flex flex-col gap-3" :aria-label="String($t('desktop.send.toLabel'))">
        <div class="flex items-center gap-2">
          <h2 class="m-0 text-sm font-semibold">{{ $t("desktop.send.toLabel") }}</h2>
          <Button type="button" variant="ghost" size="sm" class="ml-auto" :disabled="looking" @click="look">
            <RefreshCw :size="14" :stroke-width="1.75" :class="{ 'motion-safe:animate-spin': looking }" aria-hidden="true" /><span class="sr-only">{{ $t("desktop.send.refresh") }}</span>
          </Button>
        </div>
        <p v-if="looking && !peers.length" class="m-0 text-sm text-muted" role="status">{{ $t("desktop.quick.looking") }}</p>
        <p v-else-if="!peers.length && !searchError" class="m-0 text-sm text-muted" data-testid="quick-none">{{ $t("desktop.send.noPeers") }}</p>
        <div v-for="g in groups" :key="g.key" class="flex flex-col gap-1.5" :data-testid="`quick-${g.key}`">
          <h3 class="m-0 text-xs font-medium text-muted">{{ $t(`desktop.quick.${g.key === "away" && looking ? "looking" : g.key}`) }}</h3>
          <button v-for="p in g.list" :key="p.id" type="button" class="quick-peer flex items-center gap-2 rounded-lg px-3 py-2 text-left text-sm" :aria-pressed="to.includes(p.id)" data-testid="quick-peer" @click="toggle(p.id)">
            <DeviceMark :id="p.id" />
            <span class="min-w-0 truncate font-medium">{{ p.name || p.id.slice(0, 9) }}</span>
            <span v-if="g.key === 'here'" class="truncate text-xs text-muted">{{ p.sources.filter((s) => s !== "manual").map(routeName).join(", ") }}</span>
            <Check v-if="to.includes(p.id)" :size="16" :stroke-width="2" class="quick-check ml-auto shrink-0" aria-hidden="true" />
          </button>
        </div>
      </section>
    </div>

    <p v-if="away.length && !looking" class="m-0 text-xs text-muted" role="status" data-testid="quick-away-note">{{ away.length === 1 ? $t("desktop.quick.wait", { name: nameOf(away[0]!) }) : $t("desktop.quick.waitMany", { n: away.length }) }}</p>
    <ErrorMessage v-if="error || searchError" :error="error || searchError" />
    <Button type="submit" :loading="busy" :disabled="!ready" data-testid="quick-send">{{ label }}</Button>
  </form>
</template>

<style>
.quick-drop { border: 1.5px dashed var(--border-default); transition: border-color var(--motion-duration-fast, 120ms), background-color var(--motion-duration-fast, 120ms); }
/* Wails adds this class while files are dragged over a drop target. */
.quick-drop.file-drop-target-active { border-color: var(--accent-primary-base); background: color-mix(in oklab, var(--accent-primary-base) 8%, transparent); }
.quick-peer { min-height: 2.75rem; border: 1px solid var(--border-subtle); background: var(--surface-raised); color: var(--content-primary); transition: border-color var(--motion-duration-fast, 120ms); }
.quick-peer:hover { border-color: var(--border-default); }
.quick-peer[aria-pressed="true"] { border-color: var(--accent-primary-base); box-shadow: inset 0 0 0 1px var(--accent-primary-base); }
.quick-peer:focus-visible { outline: 2px solid var(--accent-primary-base); outline-offset: 2px; }
.quick-check { color: var(--accent-primary-base); }
@media (prefers-reduced-motion: reduce) { .quick-drop, .quick-peer { transition: none; } }
</style>
