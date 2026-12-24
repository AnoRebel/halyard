<script setup lang="ts">
// Transfers in the core (this app's engine or halyard daemon), newest first,
// refreshed every second while shown; pause and resume each one.
// ponytail: polls Sessions(); switch to the shell's event stream if it ever matters.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { nextTick, onMounted, ref, shallowRef, useTemplateRef, watch } from "vue";
import { useIntervalFn, useTimeoutFn } from "@vueuse/core";
import { useI18n } from "#imports";
import { useProblem } from "@halyard/ui/app/composables/useProblem";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import TransferRow, { type RowRecipient } from "@halyard/ui/app/components/TransferRow.vue";
import { useSpeedTrails } from "@halyard/ui/app/composables/useSpeedTrails";
import { useBusy } from "@halyard/ui/app/composables/useBusy";
import type { Rate } from "@halyard/ui/app/utils/rate";
import { Button, Dialog } from "@crystal-neuo/vue";
import { Pause, Play, VenetianMask, X } from "@lucide/vue";
import { Service as Sessions } from "#bindings/core";
import { formatBytes } from "@halyard/ui/app/utils/bytes";
import BackgroundSettings from "./BackgroundSettings.vue";
import { onAndroid } from "../utils/platform";
import { useShellRequests } from "../composables/useShellRequests";
import type { SessionInfo } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";

const { $t } = useI18n();
const problem = useProblem();
const android = onAndroid();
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
const canceling = shallowRef<SessionInfo>();
// Asked for by a notification's button. A transfer that ended meanwhile
// is left alone.
watch(
  [wantCancel, list],
  ([id, l]) => {
    const s = id ? l.find((s) => s.id === id) : undefined;
    if (!s) return;
    wantCancel.value = "";
    if (s.state !== "completed" && s.state !== "declined") canceling.value = s;
  },
  { immediate: true },
);
async function cancel() {
  const s = canceling.value;
  canceling.value = undefined;
  if (!s) return;
  await run(`cancel:${s.id}`, async () => {
    try {
      await Sessions.Cancel(s.id);
      await refresh();
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    }
  });
}

const total = (s: SessionInfo) => (s as unknown as { total_bytes?: number }).total_bytes ?? 0;
// Received files have names; a send is known by its size (as in the tray), text by its kind.
const what = (s: SessionInfo) =>
  String(
    s.paths?.length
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
async function toggle(s: SessionInfo) {
  await run(`toggle:${s.id}`, async () => {
    await (paused(s) ? Sessions.Resume(s.id) : Sessions.Pause(s.id)).catch((e) => (error.value = String(e)));
    await refresh();
  });
}
</script>

<template>
  <BackgroundSettings v-if="android && list.some((s) => s.state === 'running')" hint />
  <ErrorMessage v-if="error" :error="error" />
  <div v-else-if="!list.length" class="grid h-full place-content-center gap-1 text-center" data-testid="transfers-empty">
    <p class="font-semibold">{{ $t("desktop.transfers.none") }}</p>
    <p class="max-w-[44ch] text-sm text-muted">{{ $t("desktop.transfers.noneHint") }}</p>
  </div>
  <ul v-else class="flex flex-col gap-4">
    <li v-for="s in list" :key="s.id" ref="rows" class="session" :class="{ 'is-marked': marked === s.id }" tabindex="-1" data-testid="session" :data-id="s.id" :data-state="s.state">
      <TransferRow
        :direction="s.direction === 'send' ? 'send' : 'receive'"
        :what="what(s)"
        :state="stateOf(s)"
        :state-label="String($t(`desktop.transfers.state.${stateOf(s)}`))"
        :recipients="recipients(s)"
        :samples="trails[s.id] ?? []"
      >
        <template #meta>
          <span v-if="s.anonymous" class="flex shrink-0 items-center gap-1 text-xs text-muted" :title="String($t('desktop.transfers.anonymousHint'))" data-testid="anonymous"><VenetianMask :size="12" :stroke-width="1.75" aria-hidden="true" />{{ $t("desktop.transfers.anonymous") }}</span>
        </template>
        <template #actions>
          <Button v-if="canToggle(s)" variant="ghost" size="sm" :loading="busy === `toggle:${s.id}`" :disabled="!!busy" data-testid="toggle" @click="toggle(s)">
            <component :is="paused(s) ? Play : Pause" :size="14" :stroke-width="1.75" aria-hidden="true" />
            <span class="sr-only">{{ $t(paused(s) ? "desktop.transfers.resume" : "desktop.transfers.pause") }}</span>
          </Button>
          <Button v-if="s.state !== 'completed' && s.state !== 'declined'" variant="ghost" size="sm" :loading="busy === `cancel:${s.id}`" :disabled="!!busy" data-testid="cancel" @click="canceling = s">
            <X :size="14" :stroke-width="1.75" aria-hidden="true" />
            <span class="sr-only">{{ $t("desktop.transfers.cancel") }}</span>
          </Button>
        </template>
        <ErrorMessage v-if="s.state === 'failed'" plain :error="s.error ?? ''" :text="`${s.error ? problem(s.error) + ' ' : ''}${$t(s.direction === 'send' ? 'desktop.transfers.failedHint' : 'desktop.transfers.failedReceiveHint')}`" />
      </TransferRow>
    </li>
  </ul>
  <Dialog
    :open="!!canceling"
    :title="String($t('desktop.transfers.cancelTitle', { what: canceling ? what(canceling) : '' }))"
    :description="String($t(canceling?.direction === 'receive' ? 'desktop.transfers.cancelReceive' : 'desktop.transfers.cancelSend'))"
    variant="destructive"
    :confirm-label="String($t('desktop.transfers.cancelConfirm'))"
    :cancel-label="String($t('desktop.transfers.keep'))"
    @update:open="(o: boolean) => !o && (canceling = undefined)"
    @confirm="cancel"
  />
</template>

<style scoped>
.session { border-radius: 0.5rem; outline: 2px solid transparent; outline-offset: 6px; transition: outline-color var(--motion-duration-base, 200ms); }
.session.is-marked { outline-color: var(--accent-primary-base); }
@media (prefers-reduced-motion: reduce) { .session { transition: none; } }
</style>
