<script setup lang="ts">
// Transfers in the core (this app's engine or halyard daemon), newest first,
// refreshed every second while shown; pause and resume each one.
// ponytail: polls Sessions(); switch to the shell's event stream if it ever matters.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, nextTick, onMounted, ref, shallowRef, useTemplateRef, watch } from "vue";
import { useIntervalFn, useTimeoutFn } from "@vueuse/core";
import { useI18n } from "#imports";
import { useProblem } from "@halyard/ui/app/composables/useProblem";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import TransferRow, { type RowRecipient } from "@halyard/ui/app/components/TransferRow.vue";
import { useSpeedTrails } from "@halyard/ui/app/composables/useSpeedTrails";
import { useBusy } from "@halyard/ui/app/composables/useBusy";
import type { Rate } from "@halyard/ui/app/utils/rate";
import { groupOf, useTransferList, type ListedTransfer } from "@halyard/ui/app/composables/useTransferList";
import TransferTools from "@halyard/ui/app/components/TransferTools.vue";
import FileChooser from "@halyard/ui/app/components/FileChooser.vue";
import type { ChoosableFile } from "@halyard/ui/app/utils/choose-files";
import { Button, Checkbox, Dialog, Menu } from "@crystal-neuo/vue";
import { Ellipsis, Pause, Play, VenetianMask, X } from "@lucide/vue";
import { Service as Sessions } from "#bindings/core";
import { formatBytes } from "@halyard/ui/app/utils/bytes";
import BackgroundSettings from "./BackgroundSettings.vue";
import { onAndroid } from "../utils/platform";
import { useCapabilities } from "../composables/useCapabilities";
import { useShellRequests } from "../composables/useShellRequests";
import AnswerButtons from "./AnswerButtons.vue";
import { choosable, sessionFiles, zipFiles } from "../utils/files";
import type { SessionInfo } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";

const { $t } = useI18n();
const problem = useProblem();
const android = onAndroid();
const can = useCapabilities();
const list = shallowRef<SessionInfo[]>([]);
const error = ref("");
async function refresh() {
  try {
    list.value = ((await Sessions.Sessions()) ?? []).filter(Boolean) as SessionInfo[];
    error.value = "";
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
  }
}
onMounted(refresh);
// A transfer chosen in the tray or a notification: brought into view and
// marked for a moment, once the list has it.
const { session: wanted, cancel: wantCancel } = useShellRequests();
const marked = ref("");
const { start: unmark } = useTimeoutFn(() => (marked.value = ""), 2500, { immediate: false });
const rows = useTemplateRef<HTMLElement[]>("rows");
watch(
  [wanted, list],
  async ([id, l]) => {
    if (!id || !l.some((s) => s.id === id)) return;
    wanted.value = "";
    marked.value = id;
    tools.reveal(id);
    await nextTick();
    const el = rows.value?.find((r) => r.dataset.id === id);
    el?.scrollIntoView({ block: "nearest" });
    el?.focus({ preventScroll: true });
    unmark();
  },
  { immediate: true },
);
useIntervalFn(refresh, 1000);
// The last minute of each running transfer's speed, for its line.
const trails = useSpeedTrails(() => list.value.filter((s) => s.state === "running").map((s) => ({ id: s.id, bytesPerSecond: s.bytes_per_second })));

// Pause, resume and cancel each show a spinner on their button until the core answers.
const { busy, run } = useBusy();
// Cancelling deletes what the session saved, so it asks first.
const canceling = shallowRef<SessionInfo[]>([]);
// Asked for by a notification's button. A transfer that ended meanwhile
// is left alone.
watch(
  [wantCancel, list],
  ([id, l]) => {
    const s = id ? l.find((s) => s.id === id) : undefined;
    if (!s) return;
    wantCancel.value = "";
    if (!ended(s)) canceling.value = [s];
  },
  { immediate: true },
);
const ended = (s: SessionInfo) => ["completed", "partial", "declined"].includes(s.state);
// Runs one call per transfer. One that fails is reported and doesn't stop the rest.
async function each(key: string, ids: string[], call: (id: string) => PromiseLike<unknown>) {
  await run(key, async () => {
    const failed: string[] = [];
    for (const id of ids) {
      try {
        await call(id);
      } catch (e) {
        failed.push(e instanceof Error ? e.message : String(e));
      }
    }
    await refresh();
    if (failed.length) actionError.value = failed[0]!;
  });
}
const actionError = ref(""); // the last button's; the list's own error comes and goes with the poll
function cancel() {
  const l = canceling.value;
  canceling.value = [];
  if (l.length) void each(l.length === 1 ? `cancel:${l[0]!.id}` : "all:cancel", l.map((s) => s.id), Sessions.Cancel);
}
const forget = (s: SessionInfo) => each(`forget:${s.id}`, [s.id], Sessions.Forget);
const clearFinished = () => each("clear", [""], Sessions.Forget);

const total = (s: SessionInfo) => (s as unknown as { total_bytes?: number }).total_bytes ?? 0;
// Its files' names; text by its kind, and one from an older core by its size.
const what = (s: SessionInfo) =>
  String(
    s.names?.length
      ? s.names.length === 1
        ? s.names[0]
        : $t("desktop.transfers.andMore", { name: s.names[0]!, n: s.names.length - 1 })
      : s.paths?.length
      ? s.paths.length === 1
        ? s.paths[0]!.split("/").pop()
        : $t("desktop.transfers.files", { n: s.paths.length })
      : s.text
        ? $t("desktop.transfers.text")
        : formatBytes(total(s)),
  );
// The core's speed: the session's while it runs, the fastest recipient's average once done.
const rate = (s: SessionInfo): Rate =>
  s.state === "completed"
    ? { averageBytesPerSecond: Math.max(0, ...s.peers.map((p) => p.average_bytes_per_second ?? 0)) }
    : { bytesPerSecond: s.bytes_per_second, etaSeconds: s.eta_seconds };
// What a transfer is doing: one that only waits for its devices says so.
const stateOf = (s: SessionInfo) => {
  if (s.state !== "running" || s.direction !== "send") return s.state;
  const left = s.peers.filter((p) => p.state !== "completed" && p.state !== "declined");
  return left.length && left.every((p) => p.state === "waiting" || p.state === "held") ? left[0]!.state : s.state;
};
// One line per recipient: its own route, progress and speed. A transfer with
// one recipient uses the session's figures, which are the same.
const recipients = (s: SessionInfo): RowRecipient[] =>
  s.peers.map((p) => {
    const one = s.peers.length === 1;
    const state = one ? stateOf(s) : p.state;
    return {
      key: p.id,
      id: p.id,
      name: p.name || p.id.slice(0, 9),
      route: p.path,
      mode: s.mode,
      state,
      done: p.bytes,
      total: total(s),
      // In a send to several, a recipient whose state differs says so.
      label: !one && p.state !== stateOf(s) ? String($t(`desktop.transfers.state.${p.state}`)) : undefined,
      detail: p.error ? problem(p.error) : undefined,
      rate: one
        ? rate(s)
        : state === "completed"
          ? { averageBytesPerSecond: p.average_bytes_per_second }
          : { bytesPerSecond: p.bytes_per_second, etaSeconds: p.eta_seconds },
    };
  });
// Failed sends can be resumed too: resume tries the recipients again.
const paused = (s: SessionInfo) => s.state === "paused" || (s.state === "failed" && s.direction === "send");
// Only the sender can stop and go on: a receive starts again when the sender reconnects.
const canToggle = (s: SessionInfo) => s.direction === "send" && (s.state === "running" || s.state === "queued" || s.state === "waiting" || paused(s));
const toggle = (s: SessionInfo) => each(`toggle:${s.id}`, [s.id], paused(s) ? Sessions.Resume : Sessions.Pause);

// Which goes first, for one that hasn't ended.
const PRIORITIES = ["high", "normal", "low"] as const;
const waiting = (s: SessionInfo) => s.state === "queued" || s.state === "held";
const prioritize = (s: SessionInfo, priority: string, top = false) => each(`priority:${s.id}`, [s.id], (id) => Sessions.SetPriority(id, priority, top));
// The same for the selected ones.
const queueable = computed(() => (can("queue") ? (tools.selected as (ListedTransfer & { s: SessionInfo })[]).filter((t) => !ended(t.s)).map((t) => t.id) : []));
const menuAll = computed(() =>
  PRIORITIES.map((p) => ({ label: String($t(`desktop.transfers.priority.${p}`)), onSelect: () => void each("all:priority", queueable.value, (id) => Sessions.SetPriority(id, p, false)) })),
);
const menu = (s: SessionInfo) => [
  { type: "heading" as const, label: String($t("desktop.transfers.priority.title")) },
  ...PRIORITIES.map((p) => ({ type: "radio" as const, label: String($t(`desktop.transfers.priority.${p}`)), checked: (s.priority || "normal") === p, onSelect: () => void prioritize(s, p) })),
  ...(waiting(s) ? [{ separator: true as const }, { label: String($t("desktop.transfers.priority.top")), onSelect: () => void prioritize(s, "", true) }] : []),
];

// Search, filters and a selection, once the list is long.
const tools = useTransferList(() =>
  list.value.map((s): ListedTransfer & { s: SessionInfo } => ({
    id: s.id,
    direction: s.direction === "send" ? "send" : "receive",
    group: groupOf(s.state),
    text: [what(s), ...(s.names ?? []), ...s.peers.map((p) => p.name || p.id), $t(`desktop.transfers.state.${stateOf(s)}`)].join(" "),
    size: total(s),
    devices: s.peers.map((p) => p.name || p.id.slice(0, 9)),
    s,
  })),
);
const shown = computed(() => (tools.shown as (ListedTransfer & { s: SessionInfo })[]).map((t) => t.s));
const actions = computed(() => {
  const l = (tools.selected as (ListedTransfer & { s: SessionInfo })[]).map((t) => t.s);
  const act = (id: string, label: string, on: (s: SessionInfo) => boolean, danger = false) => ({ id, label: String($t(`desktop.transfers.${label}`)), ids: l.filter(on).map((s) => s.id), danger });
  return [
    act("pause", "pause", (s) => canToggle(s) && !paused(s)),
    act("resume", "resume", (s) => canToggle(s) && paused(s)),
    ...(can("queue") ? [act("forget", "remove", ended)] : []),
    act("cancel", "cancel", (s) => !ended(s), true),
  ];
});
function act(id: string, ids: string[]) {
  if (id === "cancel") canceling.value = list.value.filter((s) => ids.includes(s.id));
  else void each(`all:${id}`, ids, { pause: Sessions.Pause, resume: Sessions.Resume, forget: Sessions.Forget }[id]!);
}

// Getting files that were left out, while the sender still has them.
const choosing = shallowRef<SessionInfo>();
const files = shallowRef<ChoosableFile[]>([]);
const chooseMore = (s: SessionInfo) =>
  run(`more:${s.id}`, async () => {
    actionError.value = "";
    try {
      files.value = await sessionFiles(s.id);
      choosing.value = s;
    } catch (e) {
      actionError.value = e instanceof Error ? e.message : String(e);
    }
  });
</script>

<template>
  <BackgroundSettings v-if="android && list.some((s) => s.state === 'running')" hint />
  <ErrorMessage v-if="error" :error="error" />
  <div v-else-if="!list.length" class="grid h-full place-content-center gap-1 text-center" data-testid="transfers-empty">
    <p class="font-semibold">{{ $t("desktop.transfers.none") }}</p>
    <p class="max-w-[44ch] text-sm text-muted">{{ $t("desktop.transfers.noneHint") }}</p>
  </div>
  <div v-else class="flex flex-col gap-4">
  <TransferTools v-if="tools.many" :list="tools" :actions="actions" :clearable="can('queue')" :busy="busy" @act="act" @clear="clearFinished">
    <template #actions><Menu v-if="queueable.length" :items="menuAll" :label="String($t('transferList.action', { action: String($t('desktop.transfers.priority.title')), n: queueable.length }))" trigger-variant="secondary" data-testid="all-priority" /></template>
  </TransferTools>
  <ErrorMessage v-if="actionError" :error="actionError" data-testid="action-error" />
  <ul class="m-0 flex list-none flex-col gap-4 p-0">
    <li v-for="s in shown" :key="s.id" ref="rows" class="session" :class="{ 'is-marked': marked === s.id }" tabindex="-1" data-testid="session" :data-id="s.id" :data-state="s.state">
      <TransferRow
        :direction="s.direction === 'send' ? 'send' : 'receive'"
        :what="what(s)"
        :state="stateOf(s)"
        :state-label="String($t(`desktop.transfers.state.${stateOf(s)}`))"
        :recipients="recipients(s)"
        :samples="trails[s.id] ?? []"
        :started="s.started_at"
        :ended="s.ended_at"
      >
        <template v-if="tools.many && tools.selecting" #lead>
          <Checkbox size="sm" class="pick" :label="String($t('transferList.pick', { what: what(s) }))" :checked="tools.picked.has(s.id)" data-testid="pick" @update:checked="(on) => tools.select(s.id, on)" />
        </template>
        <template #meta>
          <span v-if="s.anonymous" class="flex shrink-0 items-center gap-1 text-xs text-muted" :title="String($t('desktop.transfers.anonymousHint'))" data-testid="anonymous"><VenetianMask :size="12" :stroke-width="1.75" aria-hidden="true" />{{ $t("desktop.transfers.anonymous") }}</span>
        </template>
        <template #actions>
          <Button v-if="canToggle(s)" variant="ghost" size="sm" :loading="busy === `toggle:${s.id}`" :disabled="!!busy" data-testid="toggle" @click="toggle(s)">
            <component :is="paused(s) ? Play : Pause" :size="14" :stroke-width="1.75" aria-hidden="true" />
            <span class="sr-only">{{ $t(paused(s) ? "desktop.transfers.resume" : "desktop.transfers.pause") }}</span>
          </Button>
          <Menu v-if="!ended(s) && s.state !== 'asking' && can('queue')" :items="menu(s)" trigger-variant="ghost" class="more" data-testid="priority">
            <template #trigger><Ellipsis :size="14" :stroke-width="1.75" aria-hidden="true" /><span class="sr-only">{{ $t("desktop.transfers.priority.title") }}</span></template>
          </Menu>
          <Button v-if="!ended(s) && s.state !== 'asking'" variant="ghost" size="sm" :loading="busy === `cancel:${s.id}`" :disabled="!!busy" data-testid="cancel" @click="canceling = [s]">
            <X :size="14" :stroke-width="1.75" aria-hidden="true" />
            <span class="sr-only">{{ $t("desktop.transfers.cancel") }}</span>
          </Button>
          <Button v-else-if="ended(s) && can('queue')" variant="ghost" size="sm" :title="String($t('desktop.transfers.removeHint'))" :loading="busy === `forget:${s.id}`" :disabled="!!busy" data-testid="forget" @click="forget(s)">
            <X :size="14" :stroke-width="1.75" aria-hidden="true" />
            <span class="sr-only">{{ $t("desktop.transfers.remove") }}</span>
          </Button>
        </template>
        <ErrorMessage v-if="s.state === 'failed'" plain :error="s.error ?? ''" :text="`${s.error ? problem(s.error) + ' ' : ''}${$t(s.direction === 'send' ? 'desktop.transfers.failedHint' : 'desktop.transfers.failedReceiveHint')}`" />
        <AnswerButtons v-if="s.state === 'asking'" :session="s.id" :name="s.peers[0]?.name || (s.peers[0]?.id.slice(0, 9) ?? '')" :choose="can('choose') && choosable(s)" @answered="refresh" />
        <div v-if="s.left" class="flex flex-wrap items-center gap-2 text-xs text-muted" data-testid="left">
          {{ $t(s.direction === "send" ? "desktop.transfers.leftBySome" : "desktop.transfers.left", { n: s.left }) }}
          <Button v-if="s.can_fetch && can('choose')" variant="secondary" size="sm" :loading="busy === `more:${s.id}`" :disabled="!!busy" data-testid="get-more" @click="chooseMore(s)">{{ $t("desktop.transfers.getMore") }}</Button>
        </div>
        <p v-if="s.state === 'paused' && s.direction === 'receive'" class="m-0 text-xs text-muted" data-testid="receive-paused">{{ $t("desktop.transfers.failedReceiveHint") }}</p>
        <p v-if="s.interrupted && waiting(s)" class="m-0 text-xs text-muted" data-testid="interrupted">{{ $t("desktop.transfers.interrupted") }}</p>
        <p v-else-if="waiting(s) && s.priority && s.priority !== 'normal'" class="m-0 text-xs text-muted">{{ $t(`desktop.transfers.priority.is.${s.priority}`) }}</p>
        <ErrorMessage v-if="s.error && ended(s) && s.state !== 'declined'" plain :error="s.error" data-testid="problems" />
      </TransferRow>
    </li>
  </ul>
  <Button v-if="tools.shown.length < tools.matching.length" variant="secondary" size="sm" class="self-center" data-testid="more" @click="tools.more()">{{ $t("transferList.more") }}</Button>
  </div>
  <FileChooser
    :open="!!choosing"
    :title="String($t('desktop.transfers.getMoreTitle'))"
    :action="String($t('desktop.transfers.getThem'))"
    :files="files"
    :inside="(file) => zipFiles(choosing!.id, file)"
    :take="async (c) => { await Sessions.FetchMore(choosing!.id, c); await refresh(); }"
    @update:open="(o: boolean) => !o && (choosing = undefined)"
  />
  <Dialog
    :open="canceling.length > 0"
    :title="String(canceling.length > 1 ? $t('desktop.transfers.cancelMany', { n: canceling.length }) : $t('desktop.transfers.cancelTitle', { what: canceling[0] ? what(canceling[0]) : '' }))"
    :description="String($t(canceling.every((s) => s.direction === 'receive') ? 'desktop.transfers.cancelReceive' : canceling.some((s) => s.direction === 'receive') ? 'desktop.transfers.cancelBoth' : 'desktop.transfers.cancelSend'))"
    variant="destructive"
    :confirm-label="String($t('desktop.transfers.cancelConfirm'))"
    :cancel-label="String($t('desktop.transfers.keep'))"
    @update:open="(o: boolean) => !o && (canceling = [])"
    @confirm="cancel"
  />
</template>

<style scoped>
.session { border-radius: 0.5rem; outline: 2px solid transparent; outline-offset: 6px; transition: outline-color var(--motion-duration-base, 200ms); }
.pick :deep(.cn-choice__label) { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
/* Menu has no size: its button as small as the ones beside it. */
.more :deep(.cn-button) { min-height: 0; height: 1.875rem; padding-inline: 0.75rem; }
@media (pointer: coarse) { .more :deep(.cn-button) { min-height: 2.75rem; } }
.session.is-marked { outline-color: var(--accent-primary-base); }
@media (prefers-reduced-motion: reduce) { .session { transition: none; } }
</style>
