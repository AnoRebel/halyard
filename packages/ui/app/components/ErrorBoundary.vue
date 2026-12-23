<script setup lang="ts">
// An error boundary: if anything inside fails (rendering, setup, a watcher,
// an event handler), only this part is replaced by a notice; the rest of the
// app keeps working. Try again mounts it afresh.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { onErrorCaptured, ref, shallowRef, watch } from "vue";
import { useI18n } from "#imports";
import { Button } from "@crystal-neuo/vue";
import { RotateCcw } from "@lucide/vue";
import ErrorNotice from "./ErrorNotice.vue";

const props = defineProps<{ where: string; page?: string; reset?: string }>(); // reset: a new value (the route's full path) clears a failure
const { $t } = useI18n();
const error = shallowRef<unknown>(null);
const run = ref(0); // a new key mounts the content afresh

onErrorCaptured((e, _instance, info) => {
  console.error(`[${props.where}] ${info}:`, e);
  error.value = e ?? new Error("unknown error");
  return false; // handled here: it doesn't reach the app
});

function retry() {
  error.value = null;
  run.value++;
}
// Going to another page leaves the old page's failure behind.
watch(
  () => [props.page, props.reset],
  () => error.value && retry(),
);
</script>

<template>
  <ErrorNotice v-if="error" :error="error" :where="where" :page="page" :title="String($t('errors.title', { where }))" :text="String($t('errors.text'))" data-testid="error-boundary">
    <Button variant="primary" size="sm" data-testid="error-retry" @click="retry"><RotateCcw :size="14" :stroke-width="1.75" aria-hidden="true" />{{ $t("errors.retry") }}</Button>
  </ErrorNotice>
  <div v-else :key="run" class="contents"><slot /></div>
</template>
