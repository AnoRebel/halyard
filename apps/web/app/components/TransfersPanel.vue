<script setup lang="ts">
// Transfers started in this tab, newest first, with their progress.
import { Progress as ProgressBar } from "@crystal-neuo/vue";
import { ArrowDownLeft, ArrowUpRight } from "@lucide/vue";
import { formatBytes, tabTransfers } from "~/composables/useCodeTransfer";

const { $t } = useI18n();
const pct = (p: { bytes: number; total: number } | null) => (p && p.total ? Math.floor((100 * p.bytes) / p.total) : 0);
</script>

<template>
  <div v-if="!tabTransfers.length" class="grid h-full place-content-center gap-1 text-center" data-testid="transfers-empty">
    <p class="font-semibold">{{ $t("home.noTransfers") }}</p>
    <p class="max-w-[44ch] text-sm text-muted">{{ $t("home.noTransfersHint") }}</p>
  </div>
  <ul v-else class="flex flex-col gap-4" aria-live="polite">
    <li v-for="t in tabTransfers" :key="t.id" class="flex flex-col gap-1.5" data-testid="tab-transfer" :data-stage="t.stage">
      <div class="flex items-center gap-2 text-sm">
        <component :is="t.direction === 'send' ? ArrowUpRight : ArrowDownLeft" :size="16" :stroke-width="1.75" class="text-muted" aria-hidden="true" />
        <span class="font-medium">{{ $t(t.direction === "send" ? "home.sending" : "home.receiving") }}</span>
        <span class="text-muted">{{ t.started.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }) }}</span>
        <span class="ml-auto text-muted">
          <template v-if="t.stage === 'error'">{{ $t("home.failed", { error: t.error }) }}</template>
          <template v-else-if="t.stage !== 'idle'">{{ $t(`stage.${t.stage}`) }}</template>
        </span>
      </div>
      <ProgressBar v-if="t.progress && t.stage !== 'error'" :value="t.stage === 'done' ? 100 : pct(t.progress)" :max="100" :label="String($t(`stage.${t.stage}`))" />
      <p v-if="t.progress" class="text-xs text-muted tabular-nums">{{ formatBytes(t.progress.bytes) }} / {{ formatBytes(t.progress.total) }}</p>
    </li>
  </ul>
</template>
