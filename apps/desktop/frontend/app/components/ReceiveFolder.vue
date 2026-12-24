<script setup lang="ts">
// The folder received transfers go to, with Change (the system's folder
// dialog; on Android it is always Download/Halyard). Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { onMounted } from "vue";
import { useI18n } from "#imports";
import ErrorMessage from "@halyard/ui/app/components/ErrorMessage.vue";
import { Button } from "@crystal-neuo/vue";
import { Folder } from "@lucide/vue";
import { useReceiveSettings } from "../composables/useReceiveSettings";
import { onAndroid } from "../utils/platform";
import { useBusy } from "@halyard/ui/app/composables/useBusy";

defineProps<{ reset?: boolean }>();
const { $t } = useI18n();
const { dest, error, load, choose, useDefault } = useReceiveSettings();
const { busy, run } = useBusy(); // the folder dialog or the save in progress
onMounted(load);
</script>

<template>
  <div class="flex flex-col gap-1">
    <div class="flex items-center gap-2 text-sm">
      <Folder :size="16" :stroke-width="1.75" class="shrink-0 text-muted" aria-hidden="true" />
      <span class="shrink-0 whitespace-nowrap text-muted">{{ $t("desktop.receive.savingTo") }}</span>
      <span class="min-w-0 truncate font-mono text-xs" :title="dest" data-testid="receive-dest" dir="rtl"><bdi>{{ dest }}</bdi></span>
      <Button v-if="!onAndroid()" class="ml-auto shrink-0" variant="ghost" size="sm" :loading="busy === 'change'" :disabled="!!busy" data-testid="receive-change" @click="run('change', choose)">{{ $t("desktop.receive.change") }}</Button>
      <Button v-if="reset && !onAndroid()" class="shrink-0" variant="ghost" size="sm" :loading="busy === 'default'" :disabled="!!busy" data-testid="receive-default" @click="run('default', useDefault)">{{ $t("desktop.receive.useDefault") }}</Button>
    </div>
    <ErrorMessage v-if="error" :error="error" />
  </div>
</template>
