<script setup lang="ts">
// A paired device as a tile: its mark, its name, and its quickest measured
// connection. Station's device list; pressing it aims the send pad there.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed } from "vue";
import { useI18n } from "#imports";
import DeviceMark from "@halyard/ui/app/components/DeviceMark.vue";
import { useRouteName } from "@halyard/ui/app/composables/useRouteName";
import type { PeerConnections } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";

const props = defineProps<{ peer: PeerConnections; selected?: boolean }>();
defineEmits<{ select: [] }>();
const { $t } = useI18n();
const routeName = useRouteName();
// The connection with the lowest measured latency, else the first one.
const best = computed(() => {
  const cs = (props.peer.connections ?? []).filter((c) => !!c);
  return [...cs].filter((c) => c.measurement?.latencyMs).sort((a, b) => a.measurement!.latencyMs! - b.measurement!.latencyMs!)[0] ?? cs[0];
});
</script>

<template>
  <button type="button" class="device-tile flex w-full items-center gap-3 rounded-lg px-3 py-2.5 text-left" :aria-pressed="selected" data-testid="device-tile" @click="$emit('select')">
    <DeviceMark :id="peer.id" />
    <span class="flex min-w-0 flex-col">
      <span class="truncate text-sm font-medium">{{ peer.name || peer.id.slice(0, 9) }}</span>
      <span class="truncate text-xs text-muted tabular-nums" data-testid="tile-route">
        <template v-if="best">{{ routeName(best.name) }}<template v-if="best.measurement?.latencyMs">, {{ $t("desktop.devices.latency", { ms: best.measurement.latencyMs.toFixed(1) }) }}</template></template>
        <template v-else>{{ $t("desktop.devices.noConnections") }}</template>
      </span>
    </span>
  </button>
</template>

<style scoped>
.device-tile {
  border: 1px solid var(--border-subtle);
  background: var(--surface-raised);
  color: var(--content-primary);
  transition:
    border-color var(--motion-duration-fast, 120ms),
    box-shadow var(--motion-duration-fast, 120ms);
}
.device-tile:hover {
  border-color: var(--border-default);
}
.device-tile[aria-pressed="true"] {
  border-color: var(--accent-primary-base);
  box-shadow: inset 0 0 0 1px var(--accent-primary-base);
}
.device-tile:focus-visible {
  outline: 2px solid var(--accent-primary-base);
  outline-offset: 2px;
}
.device-tile:active {
  transform: translateY(1px);
}
@media (prefers-reduced-motion: reduce) {
  .device-tile {
    transition: none;
  }
  .device-tile:active {
    transform: none;
  }
}
</style>
