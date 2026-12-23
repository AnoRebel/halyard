<script setup lang="ts">
// The app's error page: shown when a page can't load at all. Reload, go to
// the start page, or report it.
// Imports are explicit (not Nuxt auto-imports) so Vitest can mount it.
import { useI18n } from "#imports";
import { Button } from "@crystal-neuo/vue";
import ErrorNotice from "./ErrorNotice.vue";

defineProps<{ error: unknown }>();
defineEmits<{ home: [] }>();
const { $t } = useI18n();
const reload = () => location.reload();
</script>

<template>
  <main class="mx-auto flex min-h-dvh max-w-xl flex-col justify-center gap-6 p-6" data-testid="fatal-error">
    <ErrorNotice :error="error" :where="String($t('errors.page'))" :title="String($t('errors.fatalTitle'))" :text="String($t('errors.fatalText'))">
      <Button variant="primary" size="sm" data-testid="error-reload" @click="reload">{{ $t("errors.reload") }}</Button>
      <Button variant="ghost" size="sm" data-testid="error-home" @click="$emit('home')">{{ $t("errors.home") }}</Button>
    </ErrorNotice>
  </main>
</template>
