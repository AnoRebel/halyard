<script setup lang="ts">
// Failures outside any component (a timer, a promise nobody awaited), and
// those of a part without room for a notice (ErrorBoundary's corner), don't
// break the page; they show here, once, with a report, until dismissed.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { useI18n } from "#imports";
import { useEventListener } from "@vueuse/core";
import { Button } from "@crystal-neuo/vue";
import { backgroundError as error } from "../utils/background-error";
import ErrorNotice from "./ErrorNotice.vue";

const { $t } = useI18n();
useEventListener(window, "error", (e: ErrorEvent) => {
  // Not a failure: the browser puts resize notices off to the next frame and
  // says so as an error ("loop completed with…", older "loop limit exceeded").
  if (e.message.startsWith("ResizeObserver loop")) return;
  error.value ??= e.error ?? new Error(e.message);
});
useEventListener(window, "unhandledrejection", (e: PromiseRejectionEvent) => (error.value ??= e.reason));
</script>

<template>
  <div v-if="error" class="fixed right-4 bottom-4 z-50 w-[min(28rem,calc(100vw-2rem))] shadow-lg" data-testid="background-error">
    <ErrorNotice :focus="false" :error="error" :where="String($t('errors.background'))" :title="String($t('errors.unexpected'))" :text="String($t('errors.backgroundText'))">
      <Button variant="primary" size="sm" data-testid="error-dismiss" @click="error = null">{{ $t("errors.dismiss") }}</Button>
    </ErrorNotice>
  </div>
</template>
