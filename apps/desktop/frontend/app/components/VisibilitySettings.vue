<script setup lang="ts">
// Settings → Visibility: whether devices that aren't paired see this one
// (the local-network announcement and identity probes), and showing a hidden
// device for ten minutes, e.g. to pair. The tray offers the same; each tells
// the other (Shell.VisibilityChanged, the halyard:visibility event).
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { useTimeoutFn } from "@vueuse/core";
import { useI18n } from "#imports";
import { Button, Checkbox } from "@crystal-neuo/vue";
import { Events } from "@wailsio/runtime";
import { Service as Core } from "#bindings/core";
import { Shell } from "#bindings/shell";
import type { Visibility } from "../../bindings/github.com/AnoRebel/halyard/core/pkg/engine/models";
import { useReceiveSettings } from "../composables/useReceiveSettings";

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
const until = computed(() =>
  vis.value?.until ? new Date(vis.value.until).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }) : "",
);
async function changed() {
  await refresh();
  hideAgain.stop();
  const ms = vis.value?.until ? new Date(vis.value.until).getTime() - Date.now() : 0;
  if (ms > 0) {
    wait.value = ms + 1000;
    hideAgain.start();
  }
  Shell.VisibilityChanged().catch(() => {});
}
async function setVisible(on: boolean) {
  await setHidden(!on);
  if (on) await Core.ShowFor(0).catch(() => {}); // nothing left to time out
  await changed();
}
async function showFor(minutes: number) {
  await Core.ShowFor(minutes).catch(() => {});
  await changed();
}
</script>

<template>
  <div class="flex flex-col gap-3" data-testid="visibility-settings">
    <Checkbox :checked="!hidden" :label="String($t('desktop.visibility.visible'))" data-testid="visible" @update:checked="setVisible" />
    <p class="m-0 text-sm text-muted">{{ $t("desktop.visibility.hint") }}</p>
    <div v-if="hidden" class="flex flex-wrap items-center gap-3">
      <template v-if="vis?.visible && until">
        <span class="text-sm" aria-live="polite" data-testid="visible-until">{{ $t("desktop.visibility.until", { time: until }) }}</span>
        <Button variant="secondary" size="sm" data-testid="hide-again" @click="showFor(0)">{{ $t("desktop.visibility.hideAgain") }}</Button>
      </template>
      <Button v-else variant="secondary" size="sm" data-testid="show-for" @click="showFor(10)">{{ $t("desktop.visibility.showFor") }}</Button>
    </div>
  </div>
</template>
