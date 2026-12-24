<script setup lang="ts">
// Settings → Receiving: how many transfers run at once. Not shown when an
// older halyard daemon has no such limits.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { onMounted, ref, shallowRef } from "vue";
import { NumberField } from "@crystal-neuo/vue";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import InfoTip from "@halyard/ui/app/components/InfoTip.vue";
import { Service as Sessions } from "#bindings/core";
import type { TransferLimits } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";

const limits = shallowRef<TransferLimits>();
const error = ref("");
onMounted(async () => {
  limits.value = await Sessions.TransferLimits().catch(() => undefined);
});
async function set(over: Partial<TransferLimits>) {
  const before = limits.value!;
  limits.value = { ...before, ...over };
  try {
    limits.value = await Sessions.SetTransferLimits(limits.value);
    error.value = "";
  } catch (e) {
    limits.value = before;
    error.value = e instanceof Error ? e.message : String(e);
  }
}
</script>

<template>
  <div v-if="limits" class="flex flex-col gap-3" data-testid="limit-settings">
    <h3 class="m-0 text-lg font-semibold">{{ $t("desktop.limits.title") }}</h3>
    <div class="flex flex-wrap gap-4">
      <NumberField v-for="k in (['sends', 'receives'] as const)" :key="k" :model-value="limits[k]" :min="0" :max="99" size="sm" :label="String($t(`desktop.limits.${k}`))" :data-testid="`limit-${k}`" @update:model-value="(n: number | null) => n !== null && n !== limits![k] && set({ [k]: n })" />
    </div>
    <div class="m-0 text-sm text-muted">
      {{ $t("desktop.limits.hint") }}
      <InfoTip :about="String($t('desktop.limits.title'))" :text="String($t('desktop.limits.tip'))" />
    </div>
    <ErrorMessage v-if="error" :error="error" />
  </div>
</template>
