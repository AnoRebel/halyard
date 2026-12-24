<script setup lang="ts">
// Settings → Receiving: whether devices that aren't paired see this one
// (the local-network announcement and identity probes), and showing a hidden
// device for ten minutes, e.g. to pair. The tray offers the same; each tells
// the other (Shell.VisibilityChanged, the halyard:visibility event).
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { useTimeoutFn } from "@vueuse/core";
import { useI18n } from "#imports";
import InfoTip from "@halyard/ui/app/components/InfoTip.vue";
import { formatTime, msUntil } from "@halyard/ui/app/utils/dates";
import { Button, Checkbox } from "@crystal-neuo/vue";
import { Events } from "@wailsio/runtime";
import { Service as Core } from "#bindings/core";
import { Shell } from "#bindings/shell";
import type { Visibility } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";
import { useReceiveSettings } from "../composables/useReceiveSettings";
import { useBusy } from "@halyard/ui/app/composables/useBusy";

const { $t } = useI18n();
const { hidden, setHidden, load } = useReceiveSettings();
const vis = ref<Visibility | null>(null);
const refresh = async () => {
  vis.value = await Core.Visibility().catch(() => null);
};
let off: (() => void) | undefined;
const wait = ref(0);
const hideAgain = useTimeoutFn(refresh, wait, { immediate: false }); // hidden again then
onMounted(async () => {
  off = Events.On("halyard:visibility", async () => {
    await load();
    await refresh();
  });
  await load();
  await refresh();
});
onBeforeUnmount(() => off?.());
const until = computed(() => formatTime(vis.value?.until));
async function changed() {
  await refresh();
  hideAgain.stop();
  const ms = vis.value?.until ? msUntil(vis.value.until) : 0;
  if (ms > 0) {
    wait.value = ms + 1000;
    hideAgain.start();
  }
  Shell.VisibilityChanged().catch(() => {});
}
// One change at a time; the pressed button spins until it's applied.
const { busy, run } = useBusy();
async function setVisible(on: boolean) {
  await run("visible", async () => {
    await setHidden(!on);
    if (on) await Core.ShowFor(0).catch(() => {}); // nothing left to time out
    await changed();
  });
}
async function showFor(minutes: number) {
  await run(minutes ? "show" : "hide", async () => {
    await Core.ShowFor(minutes).catch(() => {});
    await changed();
  });
}
</script>

<template>
  <div class="flex flex-col gap-3" data-testid="visibility-settings">
    <Checkbox :checked="!hidden" :disabled="!!busy" :label="String($t('desktop.visibility.visible'))" data-testid="visible" @update:checked="setVisible" />
    <div class="m-0 text-sm text-muted">
      {{ $t("desktop.visibility.hint") }}
      <InfoTip :about="String($t('desktop.visibility.visible'))" :text="String($t('desktop.visibility.tip'))" />
    </div>
    <div v-if="hidden" class="flex flex-wrap items-center gap-3">
      <template v-if="vis?.visible && until">
        <span class="text-sm" aria-live="polite" data-testid="visible-until">{{ $t("desktop.visibility.until", { time: until }) }}</span>
        <Button variant="secondary" size="sm" :loading="busy === 'hide'" :disabled="!!busy" data-testid="hide-again" @click="showFor(0)">{{ $t("desktop.visibility.hideAgain") }}</Button>
      </template>
      <Button v-else variant="secondary" size="sm" :loading="busy === 'show'" :disabled="!!busy" data-testid="show-for" @click="showFor(10)">{{ $t("desktop.visibility.showFor") }}</Button>
    </div>
  </div>
</template>
