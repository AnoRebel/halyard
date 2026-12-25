<script setup lang="ts">
// How long a transfer took. Pointing at it, or tapping it, says when it
// started and ended. One that hasn't ended says when it started.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed } from "vue";
import { useI18n } from "#imports";
import { Popover } from "@crystal-neuo/vue";
import { formatMoment, formatTaken, formatTime } from "../utils/dates";

type When = Date | string | null;
const props = defineProps<{ started?: When; ended?: When }>();
const { $t } = useI18n();
const took = computed(() => (props.started && props.ended ? formatTaken(props.started, props.ended) || String($t("times.instant")) : ""));
const start = computed(() => (props.started ? String($t("times.started", { time: formatMoment(props.started) })) : ""));
const end = computed(() => (props.ended ? String($t("times.ended", { time: formatMoment(props.ended) })) : ""));
</script>

<template>
  <Popover v-if="took" class="transfer-time" size="sm" trigger-variant="ghost" data-testid="took">
    <template #trigger><span :title="`${start}\n${end}`">{{ $t("times.took", { time: took }) }}</span></template>
    <p class="m-0 text-sm tabular-nums" data-testid="times">{{ start }}<br />{{ end }}</p>
  </Popover>
  <span v-else-if="started" class="text-xs text-muted" :title="start" data-testid="started">{{ $t("times.started", { time: formatTime(started) }) }}</span>
</template>

<style>
/* Reads as the text around it; the dotted line says there is more. */
.transfer-time { display: inline-block; }
.transfer-time > .cn-button { min-width: 0; min-height: 1.5rem; height: auto; padding: 0 0.125rem; border: 0; border-radius: 4px; background: transparent; box-shadow: none; font-size: 0.75rem; font-weight: 400; color: var(--content-secondary); text-decoration: underline dotted; text-underline-offset: 3px; }
.transfer-time > .cn-button:hover { color: var(--content-primary); }
@media (pointer: coarse) { .transfer-time > .cn-button { min-height: 2.75rem; } }
</style>
