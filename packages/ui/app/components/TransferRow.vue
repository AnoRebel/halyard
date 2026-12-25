<script setup lang="ts">
// One transfer, the same in every layout and app: what it is and its state on
// the first line, then one line per recipient with how it travels (route and
// encryption), its progress, and its speed and time left (or its average).
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { useI18n } from "#imports";
import { Progress as ProgressBar } from "@crystal-neuo/vue";
import { ArrowDownLeft, ArrowUpRight } from "@lucide/vue";
import DeviceMark from "./DeviceMark.vue";
import SpeedLine from "./SpeedLine.vue";
import TransferRate from "./TransferRate.vue";
import TransferTime from "./TransferTime.vue";
import { useRouteName } from "../composables/useRouteName";
import { formatBytes } from "../utils/bytes";
import type { Rate } from "../utils/rate";

export interface RowRecipient {
  key: string;
  id?: string; // a device: shows its mark
  name?: string;
  route?: string; // "lan", "relay", "webrtc", …
  mode?: string; // "e2e", "transport" or "none"
  state: string; // as TransferRate reads it: running, completed, …
  done: number;
  total: number;
  rate: Rate;
  label?: string; // its own state, when it differs from the transfer's (one failed in a send to several)
  detail?: string; // more about that state, as a tooltip
}

defineProps<{
  direction: "send" | "receive";
  what: string;
  started?: Date | string | null; // when data first moved
  ended?: Date | string | null;
  state: string;
  stateLabel: string;
  recipients: RowRecipient[];
  samples?: number[]; // the last minute's speed, while running
}>();
const { $t } = useI18n();
const routeName = useRouteName();
const pct = (r: RowRecipient) => (r.state === "completed" ? 100 : r.total ? Math.min(100, Math.floor((100 * r.done) / r.total)) : 0);
const shows = (r: RowRecipient) => r.total > 0 && r.state !== "failed" && r.state !== "declined";
</script>

<template>
  <div class="transfer-row flex flex-col gap-2">
    <div class="flex items-center gap-2 text-sm">
      <slot name="lead" />
      <component :is="direction === 'send' ? ArrowUpRight : ArrowDownLeft" :size="16" :stroke-width="1.75" class="shrink-0 text-muted" aria-hidden="true" />
      <span class="min-w-0 truncate font-medium">{{ what }}</span>
      <slot name="meta" />
      <span class="ml-auto flex shrink-0 items-center gap-2 text-muted">
        <SpeedLine v-if="state === 'running' && samples" :samples="samples" />
        <span aria-live="polite" data-testid="state">{{ stateLabel }}</span>
      </span>
      <slot name="actions" />
    </div>
    <ul v-if="recipients.length" class="m-0 flex list-none flex-col gap-2 p-0">
      <li v-for="r in recipients" :key="r.key" class="flex flex-col gap-1" data-testid="recipient-row" :data-route="r.route">
        <div class="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-muted">
          <DeviceMark v-if="r.id" :id="r.id" />
          <span v-if="r.name" class="font-medium text-fg">{{ r.name }}</span>
          <span v-if="r.route" class="transfer-chip" data-testid="path">{{ routeName(r.route) }}</span>
          <span v-if="r.mode" class="transfer-chip" :class="{ 'is-plain': r.mode === 'none' }" data-testid="mode">{{ $t(`encryption.${r.mode}`) }}</span>
          <span v-if="r.label" class="font-medium" :class="r.state === 'failed' || r.state === 'declined' ? 'text-danger' : 'text-fg'" :title="r.detail" data-testid="recipient-state">{{ r.label }}</span>
          <TransferRate class="ml-auto" :rate="r.rate" :state="r.state" />
        </div>
        <template v-if="shows(r)">
          <ProgressBar :value="pct(r)" :max="100" :label="r.name ? `${what}: ${r.name}` : what" />
          <p class="m-0 text-xs text-muted tabular-nums" data-testid="progress">
            {{ $t("rate.progress", { done: formatBytes(r.state === "completed" ? r.total : Math.min(r.total, r.done)), total: formatBytes(r.total), pct: String(pct(r)) }) }}
          </p>
        </template>
      </li>
    </ul>
    <div v-if="started" class="-mt-1 text-xs"><TransferTime :started="started" :ended="ended" /></div>
    <slot />
  </div>
</template>

<style scoped>
.transfer-chip {
  border: 1px solid var(--border-subtle);
  border-radius: 999px;
  padding: 0 0.5rem;
  line-height: 1.25rem;
  white-space: nowrap;
}
.transfer-chip.is-plain {
  border-color: color-mix(in oklab, var(--state-warning-content) 60%, transparent);
}
/* A new transfer slides in once; rows that update stay still. */
@media (prefers-reduced-motion: no-preference) {
  .transfer-row {
    animation: transfer-in var(--motion-duration-base, 200ms) var(--motion-easing-emphasized, ease-out) both;
  }
}
@keyframes transfer-in {
  from {
    opacity: 0;
    transform: translateY(-4px);
  }
}
</style>
