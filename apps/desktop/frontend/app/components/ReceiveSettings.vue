<script setup lang="ts">
// Settings → Receiving: the folder, and whether paired devices ask first.
import { Checkbox } from "@crystal-neuo/vue";
import ReceiveFolder from "./ReceiveFolder.vue";
import { useReceiveSettings } from "../composables/useReceiveSettings";

const { askPaired, setAskPaired } = useReceiveSettings();
</script>

<template>
  <div class="flex flex-col gap-3" data-testid="receive-settings">
    <ReceiveFolder reset />
    <Checkbox :checked="askPaired" :label="String($t('desktop.receive.askPaired'))" data-testid="ask-paired" @update:checked="setAskPaired" />
    <p class="m-0 text-sm text-muted">{{ $t("desktop.receive.settingsHint") }}</p>
  </div>
</template>
