<script setup lang="ts">
// Transfers in the core (this app's engine or halyard daemon), newest first,
// refreshed every second while shown; pause and resume each one.
// ponytail: polls Sessions(); switch to the shell's event stream if it ever matters.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { onMounted, ref, shallowRef } from "vue";
import { useIntervalFn } from "@vueuse/core";
import { useI18n } from "#imports";
import DeviceMark from "@halyard/ui/app/components/DeviceMark.vue";
import TransferRate from "@halyard/ui/app/components/TransferRate.vue";
import SpeedLine from "@halyard/ui/app/components/SpeedLine.vue";
import { useSpeedTrails } from "@halyard/ui/app/composables/useSpeedTrails";
import { useBusy } from "@halyard/ui/app/composables/useBusy";
import type { Rate } from "@halyard/ui/app/utils/rate";
import { Button, Dialog, Progress as ProgressBar } from "@crystal-neuo/vue";
import { ArrowDownLeft, ArrowUpRight, Pause, Play, VenetianMask, X } from "@lucide/vue";
import { Service as Sessions } from "#bindings/core";
import { formatBytes } from "@halyard/ui/app/utils/bytes";
import type { SessionInfo } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";

const { $t, $has } = useI18n();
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
useIntervalFn(refresh, 1000);
// The last minute of each running transfer's speed, for its line.
const trails = useSpeedTrails(() => list.value.filter((s) => s.state === "running").map((s) => ({ id: s.id, bytesPerSecond: s.bytes_per_second })));

// Pause, resume and cancel each show a spinner on their button until the core answers.
const { busy, run } = useBusy();
// Cancelling deletes what the session saved, so it asks first.
const canceling = shallowRef<SessionInfo>();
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
const done = (s: SessionInfo) => s.peers.reduce((n, p) => n + p.bytes, 0);
const pct = (s: SessionInfo) => (total(s) && s.peers.length ? Math.min(100, Math.floor((100 * done(s)) / (total(s) * s.peers.length))) : 0);
// "120.0 MB of 200.0 MB (60%)": per recipient, averaged when there are several.
const progress = (s: SessionInfo) => {
  const n = Math.max(1, s.peers.length);
  const p = s.state === "completed" ? 100 : pct(s);
  return { done: formatBytes(s.state === "completed" ? total(s) : Math.min(total(s), Math.round(done(s) / n))), total: formatBytes(total(s)), pct: String(p) };
};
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
// The transport path(s) in use, e.g. "Local network" or "Relay".
const via = (s: SessionInfo) => [...new Set(s.peers.map((p) => p.path || "").filter(Boolean))].map((p) => ($has(`desktop.path.${p}`) ? $t(`desktop.path.${p}`) : p)).join(", ");
// The core's speed: the session's while it runs, the fastest recipient's average once done.
const rate = (s: SessionInfo): Rate =>
  s.state === "completed"
    ? { averageBytesPerSecond: Math.max(0, ...s.peers.map((p) => p.average_bytes_per_second ?? 0)) }
    : { bytesPerSecond: s.bytes_per_second, etaSeconds: s.eta_seconds };
const who = (s: SessionInfo) => s.peers.map((p) => p.name || p.id.slice(0, 9)).join(", ");
// Failed sends can be resumed too: resume tries the recipients again.
const paused = (s: SessionInfo) => s.state === "paused" || (s.state === "failed" && s.direction === "send");
const canToggle = (s: SessionInfo) => s.state === "running" || s.state === "waiting" || paused(s);
async function toggle(s: SessionInfo) {
  await run(`toggle:${s.id}`, async () => {
    await (paused(s) ? Sessions.Resume(s.id) : Sessions.Pause(s.id)).catch((e) => (error.value = String(e)));
    await refresh();
  });
}
</script>

<template>
  <p v-if="error" class="text-sm text-danger" role="alert">{{ error }}</p>
  <div v-else-if="!list.length" class="grid h-full place-content-center gap-1 text-center" data-testid="transfers-empty">
    <p class="font-semibold">{{ $t("desktop.transfers.none") }}</p>
    <p class="max-w-[44ch] text-sm text-muted">{{ $t("desktop.transfers.noneHint") }}</p>
  </div>
  <ul v-else class="flex flex-col gap-4" aria-live="polite">
    <li v-for="s in list" :key="s.id" class="flex flex-col gap-1.5" data-testid="session" :data-state="s.state">
      <div class="flex items-center gap-2 text-sm">
        <component :is="s.direction === 'send' ? ArrowUpRight : ArrowDownLeft" :size="16" :stroke-width="1.75" class="shrink-0 text-muted" aria-hidden="true" />
        <span class="min-w-0 truncate font-medium">{{ what(s) }}</span>
        <span class="flex min-w-0 items-center gap-1.5 text-muted"><DeviceMark v-for="p in s.peers.slice(0, 3)" :id="p.id" :key="p.id" /><span class="truncate">{{ who(s) }}</span><span v-if="via(s)" class="shrink-0 text-xs" data-testid="path">{{ $t("desktop.transfers.via", { path: via(s) }) }}</span><span v-if="s.anonymous" class="flex shrink-0 items-center gap-1 text-xs" :title="String($t('desktop.transfers.anonymousHint'))" data-testid="anonymous"><VenetianMask :size="12" :stroke-width="1.75" aria-hidden="true" />{{ $t("desktop.transfers.anonymous") }}</span></span>
        <span class="ml-auto flex shrink-0 items-baseline gap-2 text-muted">
          <SpeedLine v-if="s.state === 'running'" class="self-center" :samples="trails[s.id] ?? []" />
          <TransferRate class="text-xs" :rate="rate(s)" :state="s.state" />
          <span>{{ $t(`desktop.transfers.state.${s.state}`) }}</span>
        </span>
        <Button v-if="canToggle(s)" variant="ghost" size="sm" :loading="busy === `toggle:${s.id}`" :disabled="!!busy" data-testid="toggle" @click="toggle(s)">
          <component :is="paused(s) ? Play : Pause" :size="14" :stroke-width="1.75" aria-hidden="true" />
          <span class="sr-only">{{ $t(paused(s) ? "desktop.transfers.resume" : "desktop.transfers.pause") }}</span>
        </Button>
        <Button v-if="s.state !== 'completed' && s.state !== 'declined'" variant="ghost" size="sm" :loading="busy === `cancel:${s.id}`" :disabled="!!busy" data-testid="cancel" @click="canceling = s">
          <X :size="14" :stroke-width="1.75" aria-hidden="true" />
          <span class="sr-only">{{ $t("desktop.transfers.cancel") }}</span>
        </Button>
      </div>
      <template v-if="total(s) && s.state !== 'failed' && s.state !== 'declined'">
        <ProgressBar :value="s.state === 'completed' ? 100 : pct(s)" :max="100" :label="what(s)" />
        <p class="m-0 text-xs text-muted tabular-nums" data-testid="progress">{{ $t("rate.progress", progress(s)) }}</p>
      </template>
      <!-- The core's error is worded for the CLI ("run halyard resume …"): shown as a tooltip only. -->
      <p v-if="s.state === 'failed'" class="text-xs text-muted" :title="s.error">{{ $t("desktop.transfers.failedHint") }}</p>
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
