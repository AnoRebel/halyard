<script setup lang="ts">
// The two measuring toggles: latency while listing, and a speed test too.
import { Checkbox } from "@crystal-neuo/vue";
import InfoTip from "@halyard/ui/app/components/InfoTip.vue";
import { useMeasureSettings } from "../composables/useMeasureSettings";

const { latency, speed } = useMeasureSettings();
</script>

<template>
  <div class="flex flex-col gap-3" data-testid="measure-settings">
    <Checkbox :checked="latency" :label="String($t('desktop.devices.autoLatency'))" data-testid="auto-latency" @update:checked="(on: boolean) => (latency = on)" />
    <Checkbox :checked="speed" :label="String($t('desktop.devices.autoSpeed'))" data-testid="auto-speed" @update:checked="(on: boolean) => (speed = on)" />
    <div class="m-0 text-sm text-muted">
      {{ $t("desktop.devices.settingsHint") }}
      <InfoTip :about="String($t('desktop.settings.measure'))" :text="String($t('desktop.devices.settingsTip'))" />
    </div>
  </div>
</template>
