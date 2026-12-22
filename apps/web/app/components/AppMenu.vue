<script setup lang="ts">
// The menu on every page: the changelog, help, the documentation, and this build's version.
import { Menu } from "@crystal-neuo/vue";

const { $t } = useI18n();
const changelogOpen = ref(false);
const changelog = useChangelog();
const version = useBuildVersion();
const items = computed(() => [
  { label: String($t("menu.changelog")), onSelect: () => (changelogOpen.value = true) },
  { label: String($t("menu.appearance")), onSelect: () => navigateTo("/settings") },
  { label: String($t("menu.help")), onSelect: () => navigateTo("/help") },
  { label: String($t("menu.docs")), onSelect: () => (location.href = "/docs/") },
  // The version once it's known, not "Version " while it loads.
  ...(version.value ? [{ separator: true as const }, { type: "heading" as const, label: String($t("menu.version", { version: version.value })) }] : []),
]);
</script>

<template>
  <div>
    <Menu :label="String($t('menu.open'))" :items="items" trigger-variant="ghost" data-testid="app-menu" />
    <ChangelogModal v-model:open="changelogOpen" :changelog="changelog" mode="full" />
  </div>
</template>
