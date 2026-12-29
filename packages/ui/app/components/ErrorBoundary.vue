<script setup lang="ts">
// An error boundary: if anything inside fails (rendering, setup, a watcher,
// an event handler), only this part is replaced by a notice; the rest of the
// app keeps working. Try again mounts it afresh.
// With corner, for the header, dialogs and the like: what still works stays
// where it is, and the notice shows in the corner (BackgroundErrors).
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { onErrorCaptured, ref, shallowRef, watch, type FunctionalComponent } from "vue";
import { useI18n } from "#imports";
import { Button } from "@crystal-neuo/vue";
import { RotateCcw } from "@lucide/vue";
import { backgroundError } from "../utils/background-error";
import ErrorNotice from "./ErrorNotice.vue";

// where: goes into the problem report, so never a device's or a file's name.
const props = defineProps<{ where: string; page?: string; reset?: string; corner?: boolean }>(); // reset: a new value (the route's full path) clears a failure
const { $t } = useI18n();
const error = shallowRef<unknown>(null);
const run = ref(0); // a new key mounts the content afresh

// A component doesn't capture its own render's errors, and a slot renders as
// part of the component that places it: this one makes the content a child, so
// a failing expression written straight into the slot is caught here too.
const Content: FunctionalComponent = (_, { slots }) => slots.default?.();

onErrorCaptured((e, _instance, info) => {
  console.error(`[${props.where}] ${info}:`, e);
  const failure = e ?? new Error("unknown error");
  if (props.corner) backgroundError.value ??= failure;
  else error.value = failure;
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
  <div v-else :key="run" class="contents"><Content><slot /></Content></div>
</template>
