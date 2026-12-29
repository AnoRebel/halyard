<script setup lang="ts">
// Every page sits in an error boundary, so a failing page offers a retry and
// a report instead of a blank screen; failures outside components show as a
// dismissible notice. Reports know this app and its version.
import { reportKey } from "@halyard/ui/app/composables/useReport";

const version = useBuildVersion();
provide(reportKey, { app: "web", version, open: (url: string) => window.open(url, "_blank", "noopener") });
const route = useRoute();
const { $t } = useI18n();
</script>

<template>
  <ErrorBoundary :where="String($t('errors.page'))" :page="String(route.name ?? '')" :reset="route.fullPath"><NuxtPage /></ErrorBoundary>
  <ErrorBoundary :where="String($t('update.available'))" corner><UpdatePrompt /></ErrorBoundary>
  <BackgroundErrors />
</template>
