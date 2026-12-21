<script setup lang="ts">
// The folder received transfers go to, with Change (the system's folder
// dialog). Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { onMounted } from "vue";
import { useI18n } from "#imports";
import { Button } from "@crystal-neuo/vue";
import { Folder } from "@lucide/vue";
import { useReceiveSettings } from "../composables/useReceiveSettings";

defineProps<{ reset?: boolean }>();
const { $t } = useI18n();
const { dest, error, load, choose, useDefault } = useReceiveSettings();
onMounted(load);
</script>

<template>
  <div class="flex flex-col gap-1">
    <div class="flex items-center gap-2 text-sm">
      <Folder :size="16" :stroke-width="1.75" class="shrink-0 text-muted" aria-hidden="true" />
      <span class="shrink-0 whitespace-nowrap text-muted">{{ $t("desktop.receive.savingTo") }}</span>
      <span class="min-w-0 truncate font-mono text-xs" :title="dest" data-testid="receive-dest" dir="rtl"><bdi>{{ dest }}</bdi></span>
      <Button class="ml-auto shrink-0" variant="ghost" size="sm" data-testid="receive-change" @click="choose">{{ $t("desktop.receive.change") }}</Button>
      <Button v-if="reset" class="shrink-0" variant="ghost" size="sm" data-testid="receive-default" @click="useDefault">{{ $t("desktop.receive.useDefault") }}</Button>
    </div>
    <p v-if="error" class="m-0 text-sm text-danger" role="alert">{{ error }}</p>
  </div>
</template>
