<script setup lang="ts">
// Every page sits in an error boundary, so a failing page offers a retry and
// a report instead of a blank window; failures outside components show as a
// dismissible notice. Reports open in the system browser.
import { openURL } from "./utils/platform";
import { reportKey } from "@halyard/ui/app/composables/useReport";
import { Service as About } from "#bindings/about";

const version = ref("");
onMounted(async () => (version.value = await About.Version().catch(() => "")));
provide(reportKey, { app: "desktop", version, open: openURL });
const route = useRoute();
const { $t } = useI18n();
</script>

<template>
  <ErrorBoundary :where="String($t('errors.page'))" :page="String(route.name ?? '')" :reset="route.fullPath"><NuxtPage /></ErrorBoundary>
  <ErrorBoundary :where="String($t('errors.dialog'))" corner><FolderAccess /></ErrorBoundary>
  <BackgroundErrors />
</template>
