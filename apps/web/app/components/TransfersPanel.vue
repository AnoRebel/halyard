<script setup lang="ts">
// Transfers started in this tab, newest first, with their progress.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { useI18n } from "#imports";
import { Progress as ProgressBar } from "@crystal-neuo/vue";
import { ArrowDownLeft, ArrowUpRight } from "@lucide/vue";
import TransferRate from "@halyard/ui/app/components/TransferRate.vue";
import SpeedLine from "@halyard/ui/app/components/SpeedLine.vue";
import { useSpeedTrails } from "@halyard/ui/app/composables/useSpeedTrails";
import { formatBytes, tabTransfers } from "~/composables/useCodeTransfer";
import { formatTime } from "@halyard/ui/app/utils/dates";

const { $t } = useI18n();
const pct = (p: { bytes: number; total: number } | null) => (p && p.total ? Math.floor((100 * p.bytes) / p.total) : 0);
// The browser's stages as the rate's states: moving data is "running".
const state = (stage: string) => (stage === "transferring" || stage === "uploading" ? "running" : stage === "done" ? "completed" : stage);
// The last minute of each moving transfer's speed, for its line.
const trails = useSpeedTrails(() => tabTransfers.value.filter((t) => state(t.stage) === "running").map((t) => ({ id: t.id, bytesPerSecond: t.rate.bytesPerSecond })));
</script>

<template>
  <div v-if="!tabTransfers.length" class="grid h-full place-content-center gap-1 text-center" data-testid="transfers-empty">
    <p class="font-semibold">{{ $t("home.noTransfers") }}</p>
    <p class="max-w-[44ch] text-sm text-muted">{{ $t("home.noTransfersHint") }}</p>
  </div>
  <ul v-else class="flex flex-col gap-4">
    <li v-for="t in tabTransfers" :key="t.id" class="flex flex-col gap-1.5" data-testid="tab-transfer" :data-stage="t.stage">
      <div class="flex items-center gap-2 text-sm">
        <component :is="t.direction === 'send' ? ArrowUpRight : ArrowDownLeft" :size="16" :stroke-width="1.75" class="text-muted" aria-hidden="true" />
        <span class="font-medium">{{ $t(t.direction === "send" ? "home.sending" : "home.receiving") }}</span>
        <span class="text-muted">{{ formatTime(t.started) }}</span>
        <span class="ml-auto text-muted" aria-live="polite">
          <template v-if="t.stage === 'error'">{{ $t("home.failed", { error: t.error }) }}</template>
          <template v-else-if="t.stage !== 'idle'">{{ $t(`stage.${t.stage}`) }}</template>
        </span>
      </div>
      <ProgressBar v-if="t.progress && t.stage !== 'error'" :value="t.stage === 'done' ? 100 : pct(t.progress)" :max="100" :label="String($t(`stage.${t.stage}`))" />
      <div v-if="t.progress" class="flex gap-3 text-xs text-muted tabular-nums">
        <span data-testid="progress">{{ $t("rate.progress", { done: formatBytes(t.progress.bytes), total: formatBytes(t.progress.total), pct: String(t.stage === "done" ? 100 : pct(t.progress)) }) }}</span>
        <TransferRate :rate="t.rate" :state="state(t.stage)" />
        <SpeedLine v-if="state(t.stage) === 'running'" :samples="trails[t.id] ?? []" />
      </div>
    </li>
  </ul>
</template>
